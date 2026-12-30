import Foundation

// One private connection per tab. The service chooses the executable and
// creates both pipes. The optional worker channel carries only launch requests and replies.
@objc(ElseEngineLauncher) public protocol EngineLauncher {
    func start(workers: FileHandle?, reply: @escaping (Int32, FileHandle?, FileHandle?, String?) -> Void)
    func interrupt()
    func terminate(reply: @escaping () -> Void)
    func waitForExit(reply: @escaping () -> Void)
    #if SMOKE_TEST
    func checkIsolation(_ downloads: String, storage: String, reply: @escaping (Bool) -> Void)
    #endif
}
