import AppKit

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

    static let size = 10

    @MainActor
    static func make(store: FeedStore, failures: Set<String>, refreshing: Bool,
                     selection: String?, unread: Bool, offset: inout Int) -> RSSPage {
        let subscriptions = store.subscriptions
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
            next: offset + rows.count < articles.count, failed: store.readError != nil, refreshing: refreshing, rows: rows)
    }
}

extension Application {
    func feedsChanged() {
        for tab in browsers {
            tab.updateFavourite()
            tab.refreshRSS()
        }
    }

    func changeSubscription(_ address: String, feed: Feed?, in browser: Browser) {
        do {
            try feeds.toggle(address, feed: feed)
            if feed != nil {
                browser.showResult(feeds.store.contains(address) ? "Subscribed to feed" : "Unsubscribed from feed",
                                   "Type !rss to read your feeds.", temporary: true)
            }
        } catch { browser.showResult("Couldn’t save feeds", error.localizedDescription) }
    }
}

extension Browser {
    func refreshRSS() {
        guard displayed == generation, displayedURL == "else:rss", elsePages.displayedRSS != rssPage() else { return }
        navigate("reload", restore: sessionTab)
    }

    func rssPage() -> RSSPage? {
        guard let reader = owner?.feeds else { return nil }
        return RSSPage.make(store: reader.store, failures: reader.failures, refreshing: reader.refreshing,
                            selection: elsePages.rssSelection, unread: elsePages.rssUnread, offset: &elsePages.rssOffset)
    }

    func chooseFeed(_ index: Int) {
        guard displayed == generation, displayedURL == "else:rss", let state = elsePages.displayedRSS,
              (0...state.addresses.count).contains(index) else { return }
        elsePages.rssSelection = index == 0 ? nil : state.addresses[index - 1]
        elsePages.rssOffset = 0
        navigate("reload")
    }

    func rssAction(_ name: String) {
        guard displayed == generation, displayedURL == "else:rss", let state = elsePages.displayedRSS, let owner else { return }
        do {
            switch name {
            case "filter": elsePages.rssUnread.toggle()
            case "previous" where state.previous: elsePages.rssOffset = max(0, elsePages.rssOffset - RSSPage.size)
            case "next" where state.next: elsePages.rssOffset += RSSPage.size
            case "refresh":
                owner.feeds.refresh()
                return
            case "open":
                if let address = state.selection { follow(address) }
                return
            case "remove":
                if let address = state.selection { owner.changeSubscription(address, feed: nil, in: self) }
                return
            case "import":
                let panel = NSOpenPanel()
                panel.title = "Import RSS subscriptions"
                guard panel.runModal() == .OK, let url = panel.url else { return }
                try owner.feeds.store.importOPML(Data(contentsOf: url))
                owner.feeds.refreshIfDue()
                owner.feedsChanged()
                return
            case "export":
                let file = Download(id: 0, suggestion: "Else Feeds.opml")
                file.append(owner.feeds.store.opml())
                showResult("Exported subscriptions to Downloads", try file.finish().lastPathComponent)
                return
            default:
                guard name.hasPrefix("read-"), let index = Int(name.dropFirst(5)),
                      state.rows.indices.contains(index) else { return }
                let row = state.rows[index]
                try owner.feeds.store.change { list in
                    guard let i = list.firstIndex(where: { $0.address == row.address }) else { return }
                    if row.read { list[i].read.remove(row.id) }
                    else { list[i].read.insert(row.id) }
                }
                owner.feedsChanged()
                return
            }
            if name != "previous" && name != "next" { elsePages.rssOffset = 0 }
            navigate("reload")
        } catch { showResult("Couldn’t update feeds", error.localizedDescription) }
    }
}
