import Foundation
#if SWIFT_PACKAGE
import ElseShared
#endif

struct EngineDisconnected: LocalizedError {
    var signingFailure = false

    var errorDescription: String? {
        if signingFailure {
            return "Else couldn’t verify the code signature of the app or a browser service. Reinstall Else or rebuild it with MAC_IDENTITY set to your Apple Development identity."
        }
        return "Lost connection to the browser engine. Press ⌘R to restart it."
    }

    static func startup(_ error: Error) -> Self {
        let error = error as NSError
        guard #available(macOS 13, *), error.domain == NSCocoaErrorDomain,
              error.code == NSXPCConnectionCodeSigningRequirementFailure else { return Self() }
        return Self(signingFailure: true)
    }
}

protocol EngineProcess: AnyObject, Sendable {
    var processIdentifier: Int32 { get }
    var isRunning: Bool { get }
    func interrupt(through id: Int64)
    func terminate()
    func close()
}

extension Process: EngineProcess {
    func interrupt(through id: Int64) { interrupt() }
    func close() {
        if isRunning { terminate() }
        waitUntilExit()
    }
}

// Only the writer waits. A missing reply or a broken connection must
// release it, so a later navigation can start a fresh service.
private final class LaunchReply<Value: Sendable>: @unchecked Sendable {
    private let lock = NSLock()
    private let done = DispatchSemaphore(value: 0)
    private var result: Result<Value, EngineDisconnected>?

    func finish(_ value: Value?) {
        lock.withLock { result = value.map(Result.success) ?? .failure(EngineDisconnected()) }
        done.signal()
    }

    func fail(_ error: Error) {
        lock.withLock { result = .failure(.startup(error)) }
        done.signal()
    }

    func wait(until deadline: DispatchTime) throws -> Value {
        guard done.wait(timeout: deadline) == .success,
              let reply = lock.withLock({ result }) else { throw EngineDisconnected() }
        return try reply.get()
    }
}

extension Notification.Name {
    static let supervisorExited = Notification.Name("ElseSupervisorExited")
}

// All windows use the same verified XPC connection. Only opens and lifetime
// notifications cross it. A stale invalidation cannot retire a replacement.
private final class SupervisorConnection: @unchecked Sendable {
    static let shared = SupervisorConnection()
    private let lock = NSLock()
    private var current: NSXPCConnection?
    // An old launch reply may arrive while a replacement is already live.
    private var watching: Set<Int32> = []

    private func ended(_ pid: Int32) {
        DispatchQueue.main.async {
            NotificationCenter.default.post(name: .supervisorExited, object: pid)
        }
    }

    func acquire() throws -> NSXPCConnection {
        try lock.withLock {
            if let current { return current }
            let connection = NSXPCConnection(serviceName: "com.elsebrowser.Else.EngineService")
            guard PeerSigning.configure(connection, expecting: PeerSigning.engine) else {
                throw EngineDisconnected(signingFailure: true)
            }
            connection.remoteObjectInterface = NSXPCInterface(with: EngineLauncher.self)
            connection.invalidationHandler = { [weak connection] in
                self.lock.withLock {
                    if self.current === connection {
                        for pid in self.watching { self.ended(pid) }
                        self.current = nil
                        self.watching.removeAll()
                    }
                }
            }
            connection.interruptionHandler = { [weak connection] in connection?.invalidate() }
            current = connection
            connection.resume()
            return connection
        }
    }

    func watch(_ connection: NSXPCConnection, pid: Int32) {
        lock.withLock {
            guard current === connection, watching.insert(pid).inserted else { return }
            let proxy = connection.remoteObjectProxyWithErrorHandler { _ in } as! EngineLauncher
            proxy.waitForExit(pid) { [weak connection] in
                self.lock.withLock {
                    if self.current === connection, self.watching.remove(pid) != nil {
                        self.ended(pid)
                    }
                }
            }
        }
    }
}

final class EngineConnection: EngineProcess, @unchecked Sendable {
    private let connection: NSXPCConnection
    private var control: FileHandle?
    private let launcher = NSXPCConnection(serviceName: "com.elsebrowser.Else.WorkerService")
    private let lock = NSLock()
    private var stopped = false
    private var invalidated = false
    private(set) var processIdentifier: Int32 = 0
    var isRunning: Bool { lock.withLock { !stopped } }

    init() throws {
        connection = try SupervisorConnection.shared.acquire()
        guard PeerSigning.configure(launcher, expecting: PeerSigning.workers) else {
            throw EngineDisconnected(signingFailure: true)
        }
        launcher.remoteObjectInterface = NSXPCInterface(with: WorkerLauncher.self)
        launcher.resume()
    }

    private func disconnected() {
        lock.withLock { stopped = true }
    }

    // Only the engine writer queue waits for startup. The page protocol and
    // large binary transfers continue directly over the existing pipes.
    func start() throws -> (FileHandle, FileHandle) {
        let deadline = DispatchTime.now() + .seconds(10)
        let started = LaunchReply<(Int32, FileHandle, FileHandle, FileHandle)>()
        defer { if processIdentifier == 0 { close() } }
        let proxy = connection.remoteObjectProxyWithErrorHandler { error in
            started.fail(error)
            #if SMOKE_TEST
            FileHandle.standardError.write(Data("XPC start failed: \(error)\n".utf8))
            #endif
        } as! EngineLauncher
        let opened = LaunchReply<FileHandle>()
        let workers = launcher.remoteObjectProxyWithErrorHandler { error in
            opened.fail(error)
            NSLog("Worker service unavailable: %@", error.localizedDescription)
        } as! WorkerLauncher
        workers.open { opened.finish($0) }
        let channel = try opened.wait(until: deadline)
        defer { try? channel.close() }
        let lifetime = launcher.remoteObjectProxyWithErrorHandler { _ in } as! WorkerLauncher
        lifetime.waitForClose {}
        proxy.start(workers: channel) { id, input, output, control, failure in
            #if SMOKE_TEST
            if let failure { FileHandle.standardError.write(Data("Go launch failed: \(failure)\n".utf8)) }
            else { FileHandle.standardError.write(Data("Go helper started (pid \(id))\n".utf8)) }
            #endif
            guard id > 0, let input, let output, let control else { return started.finish(nil) }
            started.finish((id, input, output, control))
        }
        let (id, input, output, control) = try started.wait(until: deadline)
        processIdentifier = id
        self.control = control
        _ = fcntl(control.fileDescriptor, F_SETNOSIGPIPE, 1)
        control.readabilityHandler = { [weak self] handle in
            handle.readabilityHandler = nil
            self?.disconnected()
        }
        SupervisorConnection.shared.watch(connection, pid: id)
        return (input, output)
    }

    func interrupt(through id: Int64) { sendControl(id) }

    // Reserved on the control channel so pressure can bypass blocked writes.
    func trimSharedLayouts() { sendControl(-1) }

    private func sendControl(_ id: Int64) {
        lock.withLock {
            guard !stopped, let control else { return }
            var value = id.bigEndian
            if send(control.fileDescriptor, &value, 8, MSG_DONTWAIT) != 8 {
                shutdown(control.fileDescriptor, SHUT_RDWR)
            }
        }
    }

    func terminate() { close() }

    func close() {
        lock.withLock {
            guard !invalidated else { return }
            invalidated = true
            stopped = true
            control?.readabilityHandler = nil
            try? control?.close()
            control = nil
            launcher.invalidate()
        }
    }

    #if SMOKE_TEST
    func checkIsolation(_ downloads: String, storage: String) -> Bool {
        var denied = false
        let proxy = connection.synchronousRemoteObjectProxyWithErrorHandler { _ in } as! EngineLauncher
        proxy.checkIsolation(downloads, storage: storage) { denied = $0 }
        return denied
    }
    #endif
}
