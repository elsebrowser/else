import Foundation

// Only these fixed event names and relative timings can enter a standard report.
struct ActivityEvent: Codable, Equatable {
    enum Kind: String, Codable {
        case click, clickSkipped, clickReplaced, clickTimeout, menuChoice, controlClick, controlTimeout
        case linkDragged, linkCancelled, frame, frameFailed, slowNavigation, slowRender
    }
    let event: Kind
    let elapsedMs: Int
    let durationMs: Int?
    let waitMs: Int?
}

@MainActor
final class ActivityLog {
    static let limit = 200
    static let fileLimit = 1_000_000
    private(set) var events: [ActivityEvent] = []
    private(set) var lines: [String] = []
    private var start: TimeInterval?
    private let file: URL?
    private let isPrivate: Bool
    private var console = (page: -1, text: "")
    var isKept: Bool { file != nil }

    init(file: URL?, isPrivate: Bool = false) {
        self.isPrivate = isPrivate
        self.file = isPrivate ? nil : file
    }

    static let local = Bundle.main.object(forInfoDictionaryKey: "ElseActivityLog") as? Bool == true
        ? logDirectory.appendingPathComponent("activity.log") : nil
    private static let logDirectory = BugReport.developerDirectory
        ?? URL.applicationSupportDirectory.appendingPathComponent("Else/BugReports")

    func reset() {
        events.removeAll()
        lines.removeAll()
        start = nil
        console = (-1, "")
    }

    func add(_ kind: ActivityEvent.Kind, _ text: @autoclosure () -> String, durationMs: Int? = nil, waitMs: Int? = nil) {
        guard !isPrivate else { return }
        let now = ProcessInfo.processInfo.systemUptime
        let origin = start ?? now
        start = origin
        let elapsed = Int((now - origin) * 1000)
        events.append(ActivityEvent(event: kind, elapsedMs: elapsed, durationMs: durationMs, waitMs: waitMs))
        let line = "+\(elapsed) ms  " + text().prefix(500).replacing("\n", with: " ")
        lines.append(line)
        if lines.count > Self.limit {
            events.removeFirst()
            lines.removeFirst()
        }
        write(line + "\n")
    }

    // Adds what is new in the Console of a page to the file. Bug reports have
    // the Console by itself, so it is kept out of the lines for those.
    func add(console text: String, page: Int) {
        guard isKept else { return }
        let known = console.page == page && text.hasPrefix(console.text) ? console.text : ""
        console = (page, text)
        if text.utf8.count > known.utf8.count { write(String(text.dropFirst(known.count))) }
    }

    // Local only. These entries and files are never part of a bug report.
    private static var nextSlot = 0
    static let responseSlots = 32

    func add(response: LocalResponse, for row: Exchange) {
        guard let file else { return }
        let sent = row.cookiesSent ?? 0, received = row.cookiesReceived ?? 0, accepted = row.cookiesAccepted ?? 0
        let transport = response.`protocol`.isEmpty ? "" : " " + response.`protocol`
        let status = row.scriptRevalidated == true ? 304 : row.status
        let address = row.url.prefix { $0 != "?" && $0 != "#" }
        var line = String(format: "+%.2f ms  ", row.start / 1e6)
        line += "[\(response.kind)] \(response.method) \(address.prefix(500))\(transport) \(status) \(response.media.prefix(80)) \(row.bytes) bytes"
        if let cache = response.cache { line += " cache=\(cache)" }
        line += "\n    cookies sent=\(sent) received=\(received) accepted=\(accepted) rejected=\(received - accepted)"
        if let reason = row.cookieRejection { line += " (\(reason))" }
        if let summary = response.summary { line += "\n    " + summary }
        if let body = response.body, !body.isEmpty {
            let directory = file.deletingLastPathComponent().appendingPathComponent("responses")
            let name = String(format: "response-%02d.txt", Self.nextSlot)
            Self.nextSlot = (Self.nextSlot + 1) % Self.responseSlots
            do {
                try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true,
                                                        attributes: [.posixPermissions: 0o700])
                let target = directory.appendingPathComponent(name)
                // Only the supervisor's redacted source reaches this writer.
                let data = Data((line + "\n\n").utf8) + Data(body.utf8.prefix(128 << 10))
                try data.write(to: target, options: .atomic)
                try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: target.path)
                line += "\n    redacted source: responses/" + name
            } catch {
                line += "\n    unable to save redacted source"
            }
        }
        write(line + "\n")
    }

    private func write(_ text: String) {
        guard let file else { return }
        let files = FileManager.default
        try? files.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let size = (try? files.attributesOfItem(atPath: file.path)[.size] as? Int) ?? 0
        // It starts again once it is full.
        let fd = open(file.path, O_WRONLY | O_CREAT | O_APPEND | (size < Self.fileLimit ? 0 : O_TRUNC), 0o600)
        guard fd >= 0 else { return }
        let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        try? handle.write(contentsOf: Data(text.utf8))
    }
}

extension Browser {
    // While API tracing is on, the file has what pages say in the Console too.
    func logConsole() {
        guard activity.isKept else { return }
        Task { [weak self] in
            while true {
                try? await Task.sleep(for: .seconds(1))
                guard let self, !motion.closed else { return }
                guard owner?.traceAPIs == true, !loading, displayed == generation else { continue }
                let page = generation
                if case .source(let console)? = try? await engine.load(Request(generation: page, type: "console", url: "", width: 0, scale: 1)) {
                    guard generation == page else { continue }
                    activity.add(console: console.text, page: page)
                }
            }
        }
    }
}
