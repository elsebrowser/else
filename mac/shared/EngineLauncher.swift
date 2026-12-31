import Foundation

// One app connection. Each start returns a private command, event and control stream.
@objc(ElseEngineLauncher) public protocol EngineLauncher {
    func start(workers: FileHandle?, reply: @escaping (Int32, FileHandle?, FileHandle?, FileHandle?, String?) -> Void)
    func waitForExit(_ pid: Int32, reply: @escaping () -> Void)
    #if SMOKE_TEST
    func checkIsolation(_ downloads: String, storage: String, reply: @escaping (Bool) -> Void)
    #endif
}
