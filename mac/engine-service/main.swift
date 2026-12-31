import Foundation
#if SWIFT_PACKAGE
import ElseShared
#endif

final class Listener: NSObject, NSXPCListenerDelegate {
    func listener(_ listener: NSXPCListener, shouldAcceptNewConnection connection: NSXPCConnection) -> Bool {
        guard PeerSigning.configure(connection, expecting: PeerSigning.app) else { return false }
        let launcher = Launcher()
        connection.exportedInterface = NSXPCInterface(with: EngineLauncher.self)
        connection.exportedObject = launcher
        connection.invalidationHandler = { launcher.shutdown() }
        connection.interruptionHandler = { launcher.shutdown() }
        connection.resume()
        return true
    }
}

let delegate = Listener()
let listener = NSXPCListener.service()
listener.delegate = delegate
listener.resume()
