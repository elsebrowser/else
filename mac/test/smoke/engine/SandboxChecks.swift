import Foundation

extension Smoke {
    // The launcher first checks this harmless file is readable outside the
    // container. ENOENT and unrelated failures must not count as denials.
    static func checkDeniedRead(_ path: String) throws {
        let fd = open(path, O_RDONLY)
        if fd >= 0 {
            close(fd)
            throw SandboxFailure.unrestrictedRead
        }
        let code = errno
        guard code == EPERM || code == EACCES else {
            throw POSIXError(POSIXErrorCode(rawValue: code) ?? .EIO)
        }
    }

    static func checkDeniedAccess(_ path: String) throws {
        try checkDeniedRead(path)
        let fd = open(path, O_WRONLY)
        if fd >= 0 {
            close(fd)
            throw SandboxFailure.unrestrictedPeer
        }
        guard errno == EPERM || errno == EACCES else { throw SandboxFailure.unrestrictedPeer }
    }

    enum SandboxFailure: Error {
        case unrestrictedRead, unrestrictedPeer, wrongContainer, storage, https
    }

    // Both signed XPC connections must be live before closing either
    // window. A click on the survivor needs its original script and renderer.
    static func checkTabIsolation(_ executable: URL, address: String) async throws {
        let left = ProcessEngine(executable: executable), right = ProcessEngine(executable: executable)
        let a = Browser(engine: left), b = Browser(engine: right)
        defer { b.window.close() }
        a.openAddress(address)
        b.openAddress(address)
        let first = try await ready(a), second = try await ready(b)
        guard let pid = left.processID, let survivor = right.processID, pid == survivor,
              first.find("original"), second.find("original") else { fatalError("Missing independent tabs") }
        try await clickBanner(first, "Accept", "button closed")
        precondition(second.find("original") && !second.find("button closed"))
        a.window.close()
        precondition(left.processID == nil)
        try await clickBanner(second, "Reject", "submit closed")
        precondition(right.processID == survivor)
        print("PASS independent scripted tabs and surviving supervisor")
    }

    static func checkSandbox(_ engine: ProcessEngine, outside: String) async throws {
        try checkDeniedRead(outside)
        print("PASS UI denied outside file read")
        // The peer inherits the same launcher sandbox as the Go executable.
        // Both probes must exist and be accessible to the host app first.
        let nameForProbe = ".else-test-" + UUID().uuidString
        let download = URL.downloadsDirectory.appendingPathComponent(nameForProbe)
        let support = try FileManager.default.url(for: .applicationSupportDirectory, in: .userDomainMask,
                                                 appropriateFor: nil, create: true)
        let storage = support.appendingPathComponent(nameForProbe)
        try Data([1]).write(to: download, options: .withoutOverwriting)
        defer { try? FileManager.default.removeItem(at: download) }
        try Data([1]).write(to: storage, options: .withoutOverwriting)
        defer { try? FileManager.default.removeItem(at: storage) }
        guard try Data(contentsOf: download) == Data([1]), try Data(contentsOf: storage) == Data([1]),
              let launcher = engine.testProcess as? EngineConnection,
              launcher.checkIsolation(download.resolvingSymlinksInPath().path, storage: storage.resolvingSymlinksInPath().path)
        else { throw SandboxFailure.unrestrictedPeer }
        FileHandle.standardOutput.write(Data("PASS launcher child denied Downloads and app storage reads and writes\n".utf8))

        // Exercise the real default save location in the smoke app's container.
        let id = "com.elsebrowser.Else.Smoke"
        guard Bundle.main.bundleIdentifier == id,
              URL.applicationSupportDirectory.path.contains("/Containers/\(id)/Data/") else {
            throw SandboxFailure.wrongContainer
        }
        let name = "SandboxCheck"
        let page = SavedPages.Entry(title: "Smoke", address: "https://example.com/")
        let saved = SavedPages(name)
        try saved.clear()
        try saved.toggle(page)
        guard SavedPages(name).entries == [page] else { throw SandboxFailure.storage }
        try saved.clear()
        guard SavedPages(name).entries.isEmpty else { throw SandboxFailure.storage }
        FileHandle.standardOutput.write(Data("PASS sandbox container save, reopen and clear\n".utf8))

    }
}
