import Foundation

struct Tab {
    let pid: Int32
    let input, output, control, workers: FileHandle

    func request(_ json: String) throws {
        try input.write(contentsOf: Data((json + "\n").utf8))
    }

    func ping() throws {
        try request(#"{"type":"sessionCookies","requestID":12}"#)
        var data = output.availableData
        while !data.isEmpty && !data.suffix(2).elementsEqual(Data("[]".utf8)) {
            let next = output.availableData
            if next.isEmpty { break }
            data.append(next)
        }
        guard String(decoding: data, as: UTF8.self).contains("sessionCookies") else {
            throw POSIXError(.EPIPE)
        }
    }
}

// Leave renderer launches pending on the test worker sockets.
func open(_ launcher: Launcher) throws -> Tab {
    var pair: [Int32] = [-1, -1]
    guard socketpair(AF_UNIX, SOCK_STREAM, 0, &pair) == 0 else { throw POSIXError(.EMFILE) }
    let workers = FileHandle(fileDescriptor: pair[0], closeOnDealloc: true)
    let peer = FileHandle(fileDescriptor: pair[1], closeOnDealloc: true)
    var result: Tab?
    launcher.start(workers: peer) { pid, input, output, control, error in
        if let input, let output, let control {
            result = Tab(pid: pid, input: input, output: output, control: control, workers: workers)
        } else {
            print(error ?? "failed")
        }
    }
    guard let result else { throw POSIXError(.EIO) }
    return result
}

func check() throws {
    signal(SIGPIPE, SIG_IGN)
    alarm(15)
    let launcher = Launcher()
    defer { launcher.shutdown() }
    let a = try open(launcher)
    let b = try open(launcher)
    guard a.pid > 0, a.pid == b.pid else { throw POSIXError(.ESRCH) }
    try a.ping()
    try b.ping()
    try a.control.close()
    guard a.output.availableData.isEmpty else { throw POSIXError(.EIO) }
    try b.ping()
    let c = try open(launcher)
    precondition(c.pid == b.pid)
    let exit = DispatchSemaphore(value: 0)
    launcher.waitForExit(b.pid) { exit.signal() }
    for tab in [b, c] {
        try tab.request(
            #"{"type":"layout","url":"else:welcome","width":480,"viewport":300,"scale":1,"requestID":1}"#)
        guard tab.workers.availableData == Data([1]) else { throw POSIXError(.EIO) }
    }
    guard kill(b.pid, SIGKILL) == 0, exit.wait(timeout: .now() + 4) == .success,
        b.output.availableData.isEmpty, c.output.availableData.isEmpty
    else { throw POSIXError(.EIO) }
    let d = try open(launcher)
    let e = try open(launcher)
    guard d.pid != b.pid, e.pid == d.pid else { throw POSIXError(.ESRCH) }
    try d.ping()
    try e.ping()
    launcher.shutdown()
    guard d.output.availableData.isEmpty, e.output.availableData.isEmpty else {
        throw POSIXError(.EIO)
    }
    print(
        "PASS shared PID, independent close, supervisor death with two pending layouts, one replacement, clean shutdown"
    )
}
do { try check() } catch {
    print("Error", error)
    exit(1)
}
