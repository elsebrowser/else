import Foundation

struct Feed: Codable, Equatable, Sendable {
    struct Article: Codable, Equatable, Sendable {
        let id, title, link, text: String
        let date: Int64
    }
    var title: String
    var items: [Article]
}

struct Subscription: Codable, Equatable {
    let address: String
    var feed: Feed
    var read = Set<String>()

    mutating func merge(_ update: Feed) {
        let ids = Set(update.items.map(\.id))
        let older = feed.items.filter { !ids.contains($0.id) }
        feed = update
        feed.items.append(contentsOf: older.prefix(max(0, 100 - update.items.count)))
        read.formIntersection(feed.items.map(\.id))
    }
}

@MainActor
final class FeedStore {
    private let file: URL
    private(set) var subscriptions: [Subscription] = []
    private(set) var readError: Error?

    init(directory: URL) {
        file = directory.appendingPathComponent("Feeds.json")
        do {
            subscriptions = try JSONDecoder().decode([Subscription].self, from: Data(contentsOf: file))
        } catch CocoaError.fileReadNoSuchFile {
        } catch { readError = error }
    }

    func contains(_ address: String) -> Bool { subscriptions.contains { $0.address == address } }

    func change(_ edit: (inout [Subscription]) -> Void) throws {
        if let readError { throw readError }
        var next = subscriptions
        edit(&next)
        guard next != subscriptions else { return }
        try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        try JSONEncoder().encode(next).write(to: file, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
        subscriptions = next
    }

    func importOPML(_ data: Data) throws {
        let outlines = Outlines()
        let parser = XMLParser(data: data)
        parser.delegate = outlines
        parser.externalEntityResolvingPolicy = .never
        guard parser.parse(), outlines.isOPML else { throw CocoaError(.fileReadCorruptFile) }
        try change { list in
            var seen = Set(list.map(\.address))
            for sub in outlines.entries where seen.insert(sub.address).inserted { list.append(sub) }
        }
    }

    func opml() -> Data {
        let root = XMLElement(name: "opml")
        root.setAttributesWith(["version": "2.0"])
        let body = XMLElement(name: "body")
        root.addChild(body)
        for sub in subscriptions {
            let node = XMLElement(name: "outline")
            node.setAttributesWith(["type": "rss", "text": sub.feed.title, "xmlUrl": sub.address])
            body.addChild(node)
        }
        return XMLDocument(rootElement: root).xmlData(options: .nodePrettyPrint)
    }
}

private final class Outlines: NSObject, XMLParserDelegate {
    var isOPML = false
    var entries: [Subscription] = []

    func parser(_ parser: XMLParser, didStartElement name: String, namespaceURI: String?,
                qualifiedName: String?, attributes attrs: [String: String]) {
        if name == "opml" { isOPML = true }
        guard name == "outline", let address = attrs["xmlUrl"], SavedPages.webPage(address),
              URL(string: address)?.scheme == "https" else { return }
        let title = pageTitle(attrs["title"] ?? attrs["text"] ?? "")
        entries.append(Subscription(address: address, feed: Feed(title: title.isEmpty ? address : title, items: [])))
    }
}
