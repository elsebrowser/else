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
    func interrupt()
    func terminate()
    func close()
}

extension Process: EngineProcess {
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

final class EngineConnection: EngineProcess, @unchecked Sendable {
    private let connection = NSXPCConnection(serviceName: "com.elsebrowser.Else.EngineService")
    private let launcher = NSXPCConnection(serviceName: "com.elsebrowser.Else.WorkerService")
    private let lock = NSLock()
    private var stopped = false
    private var invalidated = false
    private(set) var processIdentifier: Int32 = 0
    var isRunning: Bool { lock.withLock { !stopped } }

    init() throws {
        guard PeerSigning.configure(launcher, expecting: PeerSigning.workers),
              PeerSigning.configure(connection, expecting: PeerSigning.engine) else {
            throw EngineDisconnected(signingFailure: true)
        }
        launcher.remoteObjectInterface = NSXPCInterface(with: WorkerLauncher.self)
        launcher.resume()
        connection.remoteObjectInterface = NSXPCInterface(with: EngineLauncher.self)
        connection.interruptionHandler = { [weak self] in self?.disconnected() }
        connection.invalidationHandler = { [weak self] in self?.disconnected() }
        connection.resume()
    }

    private func disconnected() {
        lock.withLock { stopped = true }
    }

    // Only the engine writer queue waits for startup. The page protocol and
    // large binary transfers continue directly over the existing pipes.
    func start() throws -> (FileHandle, FileHandle) {
        let deadline = DispatchTime.now() + .seconds(10)
        let started = LaunchReply<(Int32, FileHandle, FileHandle)>()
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
        proxy.start(workers: channel) { id, input, output, failure in
            #if SMOKE_TEST
            if let failure { FileHandle.standardError.write(Data("Go launch failed: \(failure)\n".utf8)) }
            else { FileHandle.standardError.write(Data("Go helper started (pid \(id))\n".utf8)) }
            #endif
            guard id > 0, let input, let output else { return started.finish(nil) }
            started.finish((id, input, output))
        }
        let (id, input, output) = try started.wait(until: deadline)
        processIdentifier = id
        remote.waitForExit { [weak self] in self?.disconnected() }
        return (input, output)
    }

    private var remote: EngineLauncher {
        connection.remoteObjectProxyWithErrorHandler { [weak self] _ in self?.disconnected() } as! EngineLauncher
    }

    func interrupt() { remote.interrupt() }

    func terminate() {
        disconnected()
        remote.terminate {}
    }

    func close() {
        // Invalidation also terminates the supervisor in EngineService.
        guard lock.withLock({
            if invalidated { return false }
            invalidated = true
            stopped = true
            return true
        }) else { return }
        launcher.invalidate()
        connection.invalidate()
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
