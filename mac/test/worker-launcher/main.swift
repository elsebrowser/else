import Foundation

// This executable doubles as the disposable media helper. Only the test
// bundle contains it. A byte round trip proves the worker is still alive.
if CommandLine.arguments.count == 2 {
    precondition(["--images", "--movie"].contains(CommandLine.arguments[1]))
    var byte: UInt8 = 0
    while read(STDIN_FILENO, &byte, 1) == 1 {
        if write(STDOUT_FILENO, &byte, 1) != 1 { exit(1) }
    }
    exit(0)
}

func readable(_ file: FileHandle) {
    var event = pollfd(fd: file.fileDescriptor, events: Int16(POLLIN), revents: 0)
    precondition(poll(&event, 1, 3000) == 1, "Timed out waiting for worker or channel closure")
}

struct Child {
    let input, output, lease: FileHandle

    func echo(_ value: UInt8) throws {
        try input.write(contentsOf: Data([value]))
        readable(output)
        let reply = try output.read(upToCount: 1)
        precondition(reply == Data([value]))
    }

    // For lease and disconnect checks stdin stays open until after EOF.
    func expectExit() throws {
        readable(output)
        let reply = try output.read(upToCount: 1)
        precondition(reply == nil)
    }
}

final class Tab {
    let workers = Workers()
    let socket: FileHandle

    init() {
        var opened: FileHandle?
        workers.open { opened = $0 }
        socket = opened!
        workers.open { precondition($0 == nil, "Duplicate open") }
    }

    deinit { workers.close() }

    func request(_ kind: UInt8, reject: Bool = false) throws -> Child? {
        try socket.write(contentsOf: Data([kind]))
        readable(socket)
        var fds = [Int32](repeating: -1, count: 3)
        let result = receive_worker(socket.fileDescriptor, &fds)
        precondition(result == (reject ? 0 : 1), "Unexpected launch result for mode \(kind)")
        if reject { return nil }
        let handles = fds.map { FileHandle(fileDescriptor: $0, closeOnDealloc: true) }
        return Child(input: handles[0], output: handles[1], lease: handles[2])
    }
}

func checkSandboxPaths() throws {
    // App Translocation mounts downloaded apps below /private/var/folders.
    // Use its existing parent so the test needs no mounted app or Gatekeeper prompts.
    for parameter in ["RENDERER", "HELPER"] {
        for prefix in ["/var/folders", "/private/var/folders"] {
            let args = try Workers.sandboxArguments(executable: URL(fileURLWithPath: prefix),
                                                    parameter: parameter, profile: "(deny default)")
            precondition(args == ["-D", parameter + "=/private/var/folders", "-p", "(deny default)", "/private/var/folders"])
        }
    }
    let missing = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/absent")
    do {
        _ = try Workers.sandboxArguments(executable: missing, parameter: "RENDERER", profile: "(deny default)")
        preconditionFailure("Missing worker must fail before launch")
    } catch let error as NSError {
        precondition(error.domain == NSPOSIXErrorDomain && error.code == ENOENT)
    }
}

func checkRejections() throws {
    // Without a signing team the actual listener must fail closed. The
    // signed peer tests separately check a wrong role on the same team.
    let listener = NSXPCListener.anonymous()
    let peer = NSXPCConnection(listenerEndpoint: listener.endpoint)
    defer { peer.invalidate(); listener.invalidate() }
    precondition(!Listener().listener(listener, shouldAcceptNewConnection: peer))
    // This bundle deliberately lacks both profiles and the media helper.
    for mode: UInt8 in [0, 6, 255, 1, 4, 5, 2] {
        let tab = Tab()
        _ = try tab.request(mode, reject: true)
    }
}

func checkLifetime() throws {
    let a = Tab(), b = Tab()
    let other = try b.request(3)!
    try other.echo(91)
    // Keep an unrelated pipe open across spawn. A leaked writer in the
    // new child would keep the read end open until that child exited.
    let sentinel = Pipe()
    let first = try a.request(2)!
    try sentinel.fileHandleForWriting.close()
    readable(sentinel.fileHandleForReading)
    let leaked = try sentinel.fileHandleForReading.read(upToCount: 1)
    precondition(leaked == nil)
    try first.echo(11)
    try first.lease.close()
    let replacement = try a.request(3)!
    try first.expectExit()
    try replacement.echo(22)
    try other.echo(92)
    // A worker that exits on its own can leave an outstanding lease.
    try replacement.input.close()
    try replacement.expectExit()
    let next = try a.request(2)!
    try replacement.lease.close()
    try next.echo(23)
    let sibling = try a.request(3)!
    try sibling.echo(24)
    // Simulate a supervisor exiting with multiple live workers.
    try a.socket.close()
    try next.expectExit()
    try sibling.expectExit()
    try other.echo(93)
    b.workers.close()
    try other.expectExit()
}

func checkLimit() throws {
    let a = Tab(), b = Tab()
    let children = try (1...8).map { value in
        let child = try a.request(2)!
        try child.echo(UInt8(value))
        return child
    }
    let peer = try b.request(2)!
    try peer.echo(31)
    _ = try a.request(2, reject: true)
    for child in children { try child.expectExit() }
    try peer.echo(32)
}

signal(SIGPIPE, SIG_IGN)
try checkSandboxPaths()
try checkRejections()
let bundle = Bundle.main
let helper = bundle.bundleURL.appendingPathComponent("Contents/Helpers/else-media")
try FileManager.default.copyItem(at: bundle.executableURL!, to: helper)
try checkLifetime()
try checkLimit()
print("PASS physical sandbox paths, launcher rejection, per-tab limit, replacement, lease and disconnect cleanup")
