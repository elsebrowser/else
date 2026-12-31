import Foundation
import Darwin

func isHelpPage(_ address: String) -> Bool {
    switch address {
    case "about:help", "about:help/tabs", "about:help/reading", "about:help/library", "about:help/feeds",
         "about:help/privacy", "about:help/cookies", "about:help/commands", "about:help/shortcuts": true
    default: false
    }
}

// Pages built into the engine, which need no network, cookies or history.
func isBundledPage(_ address: String) -> Bool {
    switch address {
    case "about:welcome", "about:else", "about:commands", "about:settings", "about:favourites", "about:rss", "about:history": true
    default: isHelpPage(address)
    }
}

struct SessionTab: Codable, Equatable, Sendable {
    static let zoomLevels = [50, 67, 75, 80, 90, 100, 110, 125, 150, 175, 200, 250, 300, 400]
    var address: String?
    var zoom = 100
    var offset: CGFloat = 0
    var extent: CGFloat = 0

    func position(in newExtent: CGFloat) -> CGFloat {
        let limit = max(0, newExtent)
        // A changed layout can move the same paragraph far down the page.
        let target = extent > 0 && extent != limit ? (offset / extent) * limit : offset
        return min(limit, max(0, target))
    }

    static func eligible(_ address: String) -> Bool {
        if isBundledPage(address) { return true }
        guard address.utf8.count <= 8192, SavedPages.webPage(address),
            let url = URL(string: address, encodingInvalidCharacters: false), url.scheme == "https",
            let host = url.host?.lowercased(), !host.isEmpty else { return false }
        let name = host.trimmingCharacters(in: CharacterSet(charactersIn: "."))
        guard name != "localhost", !name.hasSuffix(".localhost"), !name.hasSuffix(".local"),
            !name.hasSuffix(".home.arpa"), !name.contains("%") else { return false }
        // Match the helper's local address exclusions, including mapped IPv4.
        var ip = in_addr()
        if inet_aton(name, &ip) == 1 { return publicIPv4(UInt32(bigEndian: ip.s_addr)) }
        if name.contains(":") {
            var v6 = in6_addr()
            guard inet_pton(AF_INET6, name.trimmingCharacters(in: CharacterSet(charactersIn: "[]")), &v6) == 1 else { return false }
            let b = withUnsafeBytes(of: v6) { Array($0) }
            if b.prefix(10).allSatisfy({ $0 == 0 }) && b[10] == 255 && b[11] == 255 {
                return publicIPv4(b.suffix(4).reduce(UInt32(0)) { $0 << 8 | UInt32($1) })
            }
            return b[0] & 0xe0 == 0x20
        }
        return name.contains(".")
    }

    private static func publicIPv4(_ ip: UInt32) -> Bool {
        let a = ip >> 24, b = (ip >> 16) & 255
        return a > 0 && a < 224 && a != 10 && a != 127 &&
            !(a == 100 && (64...127).contains(b)) && !(a == 169 && b == 254) &&
            !(a == 172 && (16...31).contains(b)) && !(a == 192 && b == 168)
    }
}

struct SessionWindow: Codable, Equatable, Sendable {
    var frame: CGRect
    var selected: Int
    var tabs: [SessionTab]

    func fitted(to screens: [CGRect]) -> CGRect {
        guard !screens.isEmpty else { return frame }
        func area(_ screen: CGRect) -> CGFloat {
            let r = screen.intersection(frame)
            return r.isNull ? 0 : r.width * r.height
        }
        let screen = screens.max { area($0) < area($1) }!
        let w = min(screen.width, max(480, frame.width))
        let h = min(screen.height, max(300, frame.height))
        return CGRect(x: max(screen.minX, min(frame.minX, screen.maxX - w)),
                      y: max(screen.minY, min(frame.minY, screen.maxY - h)), width: w, height: h)
    }
}

struct SessionSnapshot: Codable, Equatable, Sendable {
    enum State: String, Codable { case clean, running, restoring }
    var version = 1
    var state: State = .running
    var active: Int
    var windows: [SessionWindow]
    var count: Int { windows.reduce(0) { $0 + $1.tabs.count } }
    var summary: String {
        "\(windows.count) window\(windows.count == 1 ? "" : "s"), \(count) tab\(count == 1 ? "" : "s")"
    }

    func validate() throws {
        guard version == 1, windows.indices.contains(active), windows.count <= 50, count <= 1_000
        else { throw CocoaError(.fileReadCorruptFile) }
        for window in windows {
            let f = window.frame
            guard window.tabs.indices.contains(window.selected), f.size.width > 0, f.size.height > 0,
                [f.origin.x, f.origin.y, f.width, f.height].allSatisfy({ abs($0) <= 1_000_000 })
            else { throw CocoaError(.fileReadCorruptFile) }
            for tab in window.tabs {
                guard SessionTab.zoomLevels.contains(tab.zoom), (0...1_073_741_824).contains(tab.extent),
                    (0...tab.extent).contains(tab.offset), tab.address.map(SessionTab.eligible) ?? true
                else { throw CocoaError(.fileReadCorruptFile) }
            }
        }
    }
}

// All file mutations run on the same queue. Clearing and quitting wait for
// earlier writes so a stale snapshot cannot reappear after either operation.
@MainActor
final class SessionStore {
    private struct File: Sendable {
        let directory: URL
        var url: URL { directory.appendingPathComponent("Session.json") }
        // Allow 1,000 long addresses plus JSON escaping and window metadata.
        let limit = 16 << 20

        func read() throws -> SessionSnapshot? {
            let fd = open(url.path, O_RDONLY | O_NOFOLLOW | O_NONBLOCK)
            guard fd >= 0 else {
                if errno == ENOENT { return nil }
                throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO)
            }
            let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
            defer { try? handle.close() }
            var info = stat()
            guard fstat(fd, &info) == 0, info.st_mode & S_IFMT == S_IFREG else {
                throw CocoaError(.fileReadCorruptFile)
            }
            let data = try handle.read(upToCount: limit + 1) ?? Data()
            guard data.count <= limit else { throw CocoaError(.fileReadTooLarge) }
            let saved = try JSONDecoder().decode(SessionSnapshot.self, from: data)
            try saved.validate()
            return saved
        }

        func save(_ snapshot: SessionSnapshot) throws {
            try snapshot.validate()
            let data = try JSONEncoder().encode(snapshot)
            guard data.count <= limit else { throw CocoaError(.fileWriteOutOfSpace) }
            let fs = FileManager.default
            try fs.createDirectory(at: directory, withIntermediateDirectories: true,
                                   attributes: [.posixPermissions: 0o700])
            try fs.setAttributes([.posixPermissions: 0o700], ofItemAtPath: directory.path)
            try data.write(to: url, options: .atomic)
            try fs.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
        }

        func clear() throws {
            if unlink(url.path) != 0 && errno != ENOENT {
                throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO)
            }
        }
    }

    private let file: File
    private let queue = DispatchQueue(label: "Else.SessionStore", qos: .utility)
    private(set) var previous: SessionSnapshot?
    private(set) var readError: Error?
    private(set) var hasFile = false
    private var revision = 0
    var onError: ((Error) -> Void)?

    init(directory: URL = URL.applicationSupportDirectory.appendingPathComponent("Else/Sessions")) {
        file = File(directory: directory)
        do { previous = try file.read() }
        catch { readError = error }
        hasFile = previous != nil || readError != nil
    }

    func write(_ snapshot: SessionSnapshot, wait: Bool = false) throws {
        if let readError { throw readError }
        revision += 1
        if wait {
            try queue.sync { try file.save(snapshot) }
        } else {
            queue.async { [file, revision, weak self] in
                do { try file.save(snapshot) }
                catch {
                    Task { @MainActor in
                        guard let self, self.revision == revision else { return }
                        self.onError?(error)
                    }
                }
            }
        }
        hasFile = true
    }

    func clear() throws {
        revision += 1
        try queue.sync { try file.clear() }
        previous = nil
        readError = nil
        hasFile = false
    }
}
