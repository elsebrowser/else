import Foundation

let delegate = Listener()
let listener = NSXPCListener.service()
listener.delegate = delegate
listener.resume()
