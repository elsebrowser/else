import Foundation

// One connection per tab. Only the launcher creates the control socket.
@objc(ElseWorkerLauncher) public protocol WorkerLauncher {
    func open(reply: @escaping (FileHandle?) -> Void)
    func waitForClose(reply: @escaping () -> Void)
}
