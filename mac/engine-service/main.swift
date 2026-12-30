import Foundation
#if SWIFT_PACKAGE
import ElseShared
#endif

final class Launcher: NSObject, EngineLauncher, @unchecked Sendable {
    // Resolve the engine inside the service’s own sandboxed bundle.
    private let helpers = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers", isDirectory: true)
    private let child = Process()
    private let lock = NSLock()
    private var closed = false
    private var onExit: (() -> Void)?

    func start(workers: FileHandle?, reply: @escaping (Int32, FileHandle?, FileHandle?, String?) -> Void) {
        lock.lock()
        defer { lock.unlock() }
        guard !closed, child.executableURL == nil else { return reply(0, nil, nil, "Launcher already used") }
        child.executableURL = helpers.appendingPathComponent("else-engine")
        // Keep temporary data inside the service container.
        child.environment = ["PATH": "/usr/bin:/bin", "TMPDIR": FileManager.default.temporaryDirectory.path]
        if let caches = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first {
            child.environment?["ELSE_SCRIPT_CACHE"] = caches.appendingPathComponent("Scripts-v1").path
            child.environment?["ELSE_FONT_CACHE"] = caches.appendingPathComponent("Fonts-v1").path
        }
        child.currentDirectoryURL = URL(fileURLWithPath: "/", isDirectory: true)
        let commands = Pipe(), events = Pipe()
        child.standardInput = commands.fileHandleForReading
        child.standardOutput = events.fileHandleForWriting
        guard let workers else { return reply(0, nil, nil, "Missing worker channel") }
        child.standardError = workers
        defer { try? workers.close() }
        child.terminationHandler = { [weak self] _ in self?.finished() }
        do {
            try child.run()
            // Release the service copies so a helper exit delivers EOF to Swift.
            try? commands.fileHandleForReading.close()
            try? events.fileHandleForWriting.close()
            reply(child.processIdentifier, commands.fileHandleForWriting, events.fileHandleForReading, nil)
        } catch {
            reply(0, nil, nil, String(describing: error))
        }
    }

    // An outstanding reply keeps the XPC transaction alive while the tab is idle.
    func waitForExit(reply: @escaping () -> Void) {
        lock.withLock {
            if child.isRunning && onExit == nil { onExit = reply } else { reply() }
        }
    }

    private func finished() {
        lock.withLock {
            onExit?()
            onExit = nil
        }
    }

    func interrupt() {
        lock.withLock { if child.isRunning { child.interrupt() } }
    }

    func terminate(reply: @escaping () -> Void) {
        lock.withLock {
            guard !closed else { return }
            closed = true
            guard child.isRunning else { return }
            child.terminate()
            // The termination handler owns completion. Bound the grace
            // period even when the UI has already invalidated its connection.
            DispatchQueue.global().asyncAfter(deadline: .now() + .seconds(2)) { [child] in
                if child.isRunning { kill(child.processIdentifier, SIGKILL) }
            }
        }
        reply()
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

final class Listener: NSObject, NSXPCListenerDelegate {
    func listener(_ listener: NSXPCListener, shouldAcceptNewConnection connection: NSXPCConnection) -> Bool {
        guard PeerSigning.configure(connection, expecting: PeerSigning.app) else { return false }
        let launcher = Launcher()
        connection.exportedInterface = NSXPCInterface(with: EngineLauncher.self)
        connection.exportedObject = launcher
        connection.invalidationHandler = { launcher.terminate {} }
        connection.interruptionHandler = { launcher.terminate {} }
        connection.resume()
        return true
    }
}

let delegate = Listener()
let listener = NSXPCListener.service()
listener.delegate = delegate
listener.resume()
