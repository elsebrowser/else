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

struct RSSPage: Encodable, Equatable, Sendable {
    struct Row: Encodable, Equatable {
        let address, id, source, title, link, text, date: String
        let read: Bool
        enum CodingKeys: CodingKey { case source, title, link, text, date, read }
    }
    let addresses, feeds: [String]
    let selection: String?
    let selected: String
    let selectedIndex: Int
    let unread, previous, next, failed, refreshing: Bool
    let rows: [Row]
    enum CodingKeys: CodingKey { case feeds, selected, selectedIndex, unread, previous, next, failed, refreshing, rows }
}

@MainActor
final class FeedStore {
    private let file: URL
    private(set) var subscriptions: [Subscription] = []
    private var readError: Error?
    var refreshing = false
    var failures = Set<String>()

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

    static let size = 10

    func page(selection: String?, unread: Bool, offset: inout Int) -> RSSPage {
        let index = subscriptions.firstIndex { $0.address == selection }
        let selected = index.map { subscriptions[$0] }
        var articles: [(Subscription, Feed.Article)] = []
        for sub in subscriptions where selected == nil || sub.address == selection {
            for item in sub.feed.items where !unread || !sub.read.contains(item.id) {
                articles.append((sub, item))
            }
        }
        articles.sort { $0.1.date > $1.1.date }
        offset = min(offset, max(0, articles.count - 1) / Self.size * Self.size)
        let rows = articles.dropFirst(offset).prefix(Self.size).map { sub, item in
            let date = Date(timeIntervalSince1970: Double(item.date))
            return RSSPage.Row(address: sub.address, id: item.id, source: sub.feed.title, title: item.title,
                link: item.link, text: item.text, date: item.date == 0 ? "" : date.formatted(),
                read: sub.read.contains(item.id))
        }
        return RSSPage(addresses: subscriptions.map(\.address),
            feeds: subscriptions.map { $0.feed.title + (failures.contains($0.address) ? " (update failed)" : "") },
            selection: selected?.address, selected: selected?.feed.title ?? "", selectedIndex: index ?? -1,
            unread: unread, previous: offset > 0,
            next: offset + rows.count < articles.count, failed: readError != nil, refreshing: refreshing, rows: rows)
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
