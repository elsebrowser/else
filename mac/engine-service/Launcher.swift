import Foundation
#if SWIFT_PACKAGE
import ElseShared
import WorkerIPC
#endif

final class Launcher: NSObject, EngineLauncher, @unchecked Sendable {
    // Resolve the engine inside the service’s own sandboxed bundle.
    private let helpers = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers", isDirectory: true)
    private let lock = NSLock()
    private var child: Process?
    private var channel: FileHandle?
    private var closed = false
    private var onExit: (() -> Void)?

    private func socketPair() throws -> (FileHandle, FileHandle) {
        var pair: [Int32] = [-1, -1]
        guard socketpair(AF_UNIX, SOCK_STREAM, 0, &pair) == 0 else { throw POSIXError(.EMFILE) }
        let local = FileHandle(fileDescriptor: pair[0], closeOnDealloc: true)
        let remote = FileHandle(fileDescriptor: pair[1], closeOnDealloc: true)
        guard fcntl(pair[0], F_SETNOSIGPIPE, 1) == 0 else { throw POSIXError(.EIO) }
        return (local, remote)
    }

    private func launch() throws {
        let child = Process()
        child.arguments = ["--tabs"]
        child.executableURL = helpers.appendingPathComponent("else-engine")
        // Keep temporary data inside the service container.
        child.environment = ["PATH": "/usr/bin:/bin", "TMPDIR": FileManager.default.temporaryDirectory.path]
        if let caches = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first {
            child.environment?["ELSE_SCRIPT_CACHE"] = caches.appendingPathComponent("Scripts-v1").path
            child.environment?["ELSE_FONT_CACHE"] = caches.appendingPathComponent("Fonts-v1").path
        }
        child.currentDirectoryURL = URL(fileURLWithPath: "/", isDirectory: true)
        let (host, engine) = try socketPair()
        defer { try? engine.close() }
        child.standardInput = engine
        child.standardOutput = FileHandle.nullDevice
        child.standardError = FileHandle.nullDevice
        child.terminationHandler = { [weak self] process in
            guard let self else { return }
            self.lock.withLock {
                if self.child === process { self.reset() }
            }
        }
        try child.run()
        self.child = child
        channel = host
    }

    private func reset() {
        // EOF asks Go to close all tabs. Bound teardown if the child hangs.
        try? channel?.close()
        if let child, child.isRunning {
            DispatchQueue.global().asyncAfter(deadline: .now() + .seconds(2)) {
                if child.isRunning { kill(child.processIdentifier, SIGKILL) }
            }
        }
        channel = nil
        child = nil
        onExit?()
        onExit = nil
    }

    func start(workers: FileHandle?, reply: @escaping (Int32, FileHandle?, FileHandle?, FileHandle?, String?) -> Void) {
        guard let workers else { return reply(0, nil, nil, nil, "Missing worker channel") }
        defer { try? workers.close() }
        lock.lock()
        defer { lock.unlock() }
        guard !closed else { return reply(0, nil, nil, nil, "Launcher closed") }
        do {
            if child?.isRunning != true {
                reset()
                try launch()
            }
            let commands = Pipe(), events = Pipe()
            let (control, interrupts) = try socketPair()
            defer {
                try? commands.fileHandleForReading.close()
                try? events.fileHandleForWriting.close()
                try? interrupts.close()
            }
            guard let channel, let child,
                  send_worker(channel.fileDescriptor, commands.fileHandleForReading.fileDescriptor,
                              events.fileHandleForWriting.fileDescriptor, workers.fileDescriptor,
                              interrupts.fileDescriptor) != 0 else { throw POSIXError(.EPIPE) }
            // Keep our copies alive until the supervisor has received the
            // descriptors, including during cold start and crash recovery.
            var pollFD = pollfd(fd: channel.fileDescriptor, events: Int16(POLLIN), revents: 0)
            var version: UInt8 = 0
            guard poll(&pollFD, 1, 5000) > 0,
                  recv(channel.fileDescriptor, &version, 1, 0) == 1, version == 1 else {
                reset()
                throw POSIXError(.EPIPE)
            }
            reply(child.processIdentifier, commands.fileHandleForWriting, events.fileHandleForReading, control, nil)
        } catch {
            reply(0, nil, nil, nil, String(describing: error))
        }
    }

    // Keep the XPC transaction alive while the supervisor is idle.
    func waitForExit(_ pid: Int32, reply: @escaping () -> Void) {
        lock.withLock {
            if child?.processIdentifier == pid && onExit == nil { onExit = reply } else { reply() }
        }
    }

    func shutdown() {
        lock.withLock {
            closed = true
            reset()
        }
    }

    #if SMOKE_TEST
    func checkIsolation(_ downloads: String, storage: String, reply: @escaping (Bool) -> Void) {
        let peer = Process()
        peer.executableURL = helpers.appendingPathComponent("pipe-peer")
        peer.arguments = ["--denied-read", downloads, storage]
        peer.currentDirectoryURL = URL(fileURLWithPath: "/")
        do {
            try peer.run()
            peer.waitUntilExit()
            reply(peer.terminationReason == .exit && peer.terminationStatus == 0)
        } catch { reply(false) }
    }
    #endif
}
