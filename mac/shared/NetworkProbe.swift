#if SMOKE_TEST
import Darwin

// Permission denial is required. A closed port or other transport failure
// does not establish that App Sandbox blocked a connection.
func outboundDenied() -> Bool {
    let fd = socket(AF_INET, SOCK_STREAM, 0)
    if fd == -1 { return errno == EPERM || errno == EACCES }
    defer { close(fd) }
    var target = sockaddr_in()
    target.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
    target.sin_family = sa_family_t(AF_INET)
    target.sin_port = UInt16(1).bigEndian
    target.sin_addr.s_addr = INADDR_LOOPBACK.bigEndian
    return withUnsafePointer(to: &target) {
        $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
            connect(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) == -1 &&
                (errno == EPERM || errno == EACCES)
        }
    }
}
#endif
