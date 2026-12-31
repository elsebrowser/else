import Foundation

// One library per application, shared by all windows and tabs.
@MainActor
final class SavedPages {
    struct Entry: Codable, Equatable {
        let title, address: String
    }

    private let file: URL
    private(set) var entries: [Entry] = []
    private(set) var readError: Error?

    init(_ name: String, directory: URL = URL.applicationSupportDirectory.appendingPathComponent("Else")) {
        file = directory.appendingPathComponent(name + ".json")
        do {
            entries = try JSONDecoder().decode([Entry].self, from: Data(contentsOf: file))
        } catch CocoaError.fileReadNoSuchFile {
        } catch { readError = error }
    }

    nonisolated static func webPage(_ address: String) -> Bool {
        guard let url = URL(string: address), let host = url.host, !host.isEmpty,
            url.user == nil, url.password == nil else { return false }
        return url.scheme == "https" || (url.scheme == "http" && ["localhost","127.0.0.1","[::1]"].contains(host))
    }

    func contains(_ address: String) -> Bool { entries.contains { $0.address == address } }

    func toggle(_ page: Entry) throws {
        guard Self.webPage(page.address) else { return }
        var next = entries
        if let i = next.firstIndex(where: { $0.address == page.address }) {
            next.remove(at: i)
        } else {
            next.insert(page, at: 0)
        }
        try save(next)
    }

    nonisolated static func historyAddress(_ address: String) -> Bool {
        guard webPage(address), let url = URL(string: address) else { return false }
        return url.fragment == nil
    }

    func record(_ page: Entry) throws {
        guard Self.historyAddress(page.address) else { return }
        guard entries.first != page else { return }
        var next = entries.filter { $0.address != page.address }
        next.insert(page, at: 0)
        try save(Array(next.prefix(250)))
    }

    func remove(_ address: String) throws { try save(entries.filter { $0.address != address }) }

    func clear() throws { try save([]) }

    private func save(_ next: [Entry]) throws {
        // Don't overwrite a library that we failed to read.
        if let readError { throw readError }
        let fs = FileManager.default
        try fs.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true,
                               attributes: [.posixPermissions: 0o700])
        try JSONEncoder().encode(next).write(to: file, options: .atomic)
        try fs.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
        entries = next
    }
}
