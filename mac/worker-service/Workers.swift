import Foundation
#if SWIFT_PACKAGE
import ElseShared
import WorkerIPC
#endif

// The service is outside App Sandbox so it can apply the renderer profile
// and launch the independently sandboxed decoder. No caller-supplied paths,
// arguments, environment, file descriptors or document bytes are accepted.
final class Workers: NSObject, WorkerLauncher, @unchecked Sendable {
    private let lock = NSLock()
    private var channel: FileHandle?
    private var closed = false
    private var onClose: (() -> Void)?
    private var children: [UUID: Process] = [:]

    func open(reply: @escaping (FileHandle?) -> Void) {
        var pair: [Int32] = [-1, -1]
        guard socketpair(AF_UNIX, SOCK_STREAM, 0, &pair) == 0 else { return reply(nil) }
        let server = FileHandle(fileDescriptor: pair[0], closeOnDealloc: true)
        let client = FileHandle(fileDescriptor: pair[1], closeOnDealloc: true)
        var enabled: Int32 = 1
        guard setsockopt(pair[0], SOL_SOCKET, SO_NOSIGPIPE, &enabled, socklen_t(MemoryLayout.size(ofValue: enabled))) == 0
        else { return reply(nil) }
        lock.lock()
        guard !closed, channel == nil else { lock.unlock(); return reply(nil) }
        channel = server
        lock.unlock()
        reply(client)
        server.readabilityHandler = { [weak self] socket in
            guard let self else { return }
            var kind: UInt8 = 0
            guard read(socket.fileDescriptor, &kind, 1) == 1 else { return self.close() }
            do { try self.launch(kind, socket: socket.fileDescriptor) }
            catch {
                NSLog("Worker launch failed: %@", String(describing: error))
                self.close()
            }
        }
    }

    func waitForClose(reply: @escaping () -> Void) {
        lock.withLock {
            if closed || onClose != nil { reply() } else { onClose = reply }
        }
    }

    func close() {
        lock.withLock {
            guard !closed else { return }
            closed = true
            if let channel {
                channel.readabilityHandler = nil
                shutdown(channel.fileDescriptor, SHUT_RDWR)
            }
            for child in children.values where child.isRunning { kill(child.processIdentifier, SIGKILL) }
            onClose?()
            onClose = nil
        }
    }

    // Foundation shortens /private/var to /var, even after resolving symlinks.
    // Once sandboxed, exec cannot read that symlink on a translocated launch.
    static func sandboxArguments(executable: URL, parameter: String, profile: String) throws -> [String] {
        guard let resolved = realpath(executable.path, nil) else {
            throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno))
        }
        defer { free(resolved) }
        let path = String(cString: resolved)
        return ["-D", parameter + "=" + path, "-p", profile, path]
    }

    private func launch(_ kind: UInt8, socket: Int32) throws {
        let bundle = Bundle.main
        let helpers = bundle.bundleURL.appendingPathComponent("Contents/Helpers", isDirectory: true)
        let child = Process()
        // Read the signed resource here so sandbox-exec need not reopen a
        // profile by path inside a downloaded or relocated app bundle.
        func sandbox(_ helper: String, _ parameter: String, _ policy: String, _ args: [String]) throws {
            guard let url = bundle.url(forResource: policy, withExtension: "sb") else {
                throw CocoaError(.fileNoSuchFile)
            }
            let profile = try String(contentsOf: url, encoding: .utf8)
            child.executableURL = URL(fileURLWithPath: "/usr/bin/sandbox-exec")
            child.arguments = try Self.sandboxArguments(executable: helpers.appendingPathComponent(helper),
                                                        parameter: parameter, profile: profile) + args
        }
        switch kind {
        case 1:
            try sandbox("else-renderer", "RENDERER", "renderer", ["-renderer"])
        case 2, 3:
            child.executableURL = helpers.appendingPathComponent("else-media")
            child.arguments = [kind == 2 ? "--images" : "--movie"]
        case 4, 5:
            try sandbox("else-js", "HELPER", "worker", kind == 5 ? ["--supervised", "--modules"] : ["--supervised"])
        default: throw CocoaError(.fileReadCorruptFile)
        }
        child.environment = [:]
        child.currentDirectoryURL = URL(fileURLWithPath: "/")
        let input = Pipe(), output = Pipe(), lease = Pipe()
        child.standardInput = input
        child.standardOutput = output
        let errors = kind == 1 ? Pipe() : nil
        child.standardError = errors ?? FileHandle.nullDevice
        let id = UUID()
        // A lease belongs to one worker, even across rapid crash/restart cycles.
        let reader = lease.fileHandleForReading
        reader.readabilityHandler = { [weak self] handle in
            handle.readabilityHandler = nil
            guard let self else { return }
            self.lock.withLock {
                if let process = self.children[id], process.isRunning { kill(process.processIdentifier, SIGKILL) }
            }
        }
        child.terminationHandler = { [weak self] _ in
            reader.readabilityHandler = nil
            self?.lock.withLock { self?.children[id] = nil }
        }
        try lock.withLock {
            // Current and provisional documents, a persistent image worker
            // and a short-lived decoder. Allow overlap during teardown.
            guard !closed, children.count < 8 else { throw CocoaError(.executableLoad) }
            try child.run()
            children[id] = child
        }
        // Pass stderr straight to the sandboxed supervisor, even on startup failure.
        try? errors?.fileHandleForWriting.close()
        defer { try? errors?.fileHandleForReading.close() }
        guard send_worker(socket, input.fileHandleForWriting.fileDescriptor,
                          output.fileHandleForReading.fileDescriptor, lease.fileHandleForWriting.fileDescriptor,
                          errors?.fileHandleForReading.fileDescriptor ?? -1) == 1
        else { throw CocoaError(.fileWriteUnknown) }
        try input.fileHandleForWriting.close()
        try output.fileHandleForReading.close()
        try lease.fileHandleForWriting.close()
    }
}

final class Listener: NSObject, NSXPCListenerDelegate {
    func listener(_ listener: NSXPCListener, shouldAcceptNewConnection connection: NSXPCConnection) -> Bool {
        guard PeerSigning.configure(connection, expecting: PeerSigning.app) else { return false }
        let workers = Workers()
        connection.exportedInterface = NSXPCInterface(with: WorkerLauncher.self)
        connection.exportedObject = workers
        connection.invalidationHandler = { workers.close() }
        connection.interruptionHandler = { workers.close() }
        connection.resume()
        return true
    }
}
