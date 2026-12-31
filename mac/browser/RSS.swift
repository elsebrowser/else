import AppKit

extension Application {
    func feedsChanged() {
        for tab in browsers {
            tab.updateFavourite()
            tab.refreshRSS()
        }
        if feeds.subscriptions.isEmpty {
            feedEngine?.close()
            feedEngine = nil
        }
    }

    func changeSubscription(_ address: String, feed: Feed?, in browser: Browser) {
        do {
            try feeds.change { list in
                if let index = list.firstIndex(where: { $0.address == address }) {
                    list.remove(at: index)
                } else if let feed {
                    list.insert(Subscription(address: address, feed: feed), at: 0)
                }
            }
            feeds.failures.remove(address)
            feedsChanged()
            if feed != nil {
                browser.showResult(feeds.contains(address) ? "Subscribed to feed" : "Unsubscribed from feed",
                                   "Type !rss to read your feeds.", temporary: true)
            }
        } catch { browser.showResult("Couldn’t save feeds", error.localizedDescription) }
    }

    func refreshFeedsIfDue() {
        if Date() >= nextFeedRefresh { refreshFeeds() }
    }

    // A separate, cookie-free engine keeps HTTP validators between checks.
    // Use follow so imported addresses go through the public link checks.
    func refreshFeeds() {
        guard !feeds.refreshing, !feeds.subscriptions.isEmpty else { return }
        nextFeedRefresh = Date().addingTimeInterval(1800)
        feeds.refreshing = true
        let engine = feedEngine ?? makeEngine()
        feedEngine = engine
        let addresses = feeds.subscriptions.map(\.address)
        feedsChanged()
        Task {
            defer {
                feeds.refreshing = false
                feedsChanged()
            }
            var updates: [String: Feed] = [:]
            for address in addresses where feeds.contains(address) {
                let request = Request(native: true, cookies: false, userAgent: userAgentOverride, denyRules: denyRules,
                                      disableJavaScript: true, type: "rss", url: address, width: 0, scale: 1)
                if case .feed(let feed) = try? await engine.load(request) {
                    updates[address] = feed
                    feeds.failures.remove(address)
                } else {
                    feeds.failures.insert(address)
                }
            }
            do {
                try feeds.change { list in
                    for i in list.indices {
                        if let feed = updates[list[i].address] { list[i].merge(feed) }
                    }
                }
            } catch { currentBrowser?.showResult("Couldn’t update feeds", error.localizedDescription) }
        }
    }
}

extension Browser {
    func refreshRSS() {
        guard displayed == generation, displayedURL == "about:rss", displayedRSS != rssPage() else { return }
        navigate("reload", restore: sessionTab)
    }

    func rssPage() -> RSSPage? {
        owner?.feeds.page(selection: rssSelection, unread: rssUnread, offset: &rssOffset)
    }

    func chooseFeed(_ index: Int) {
        guard displayed == generation, displayedURL == "about:rss", let state = displayedRSS,
              (0...state.addresses.count).contains(index) else { return }
        rssSelection = index == 0 ? nil : state.addresses[index - 1]
        rssOffset = 0
        navigate("reload")
    }

    func rssAction(_ name: String) {
        guard displayed == generation, displayedURL == "about:rss", let state = displayedRSS, let owner else { return }
        do {
            switch name {
            case "filter": rssUnread.toggle()
            case "previous" where state.previous: rssOffset = max(0, rssOffset - FeedStore.size)
            case "next" where state.next: rssOffset += FeedStore.size
            case "refresh":
                owner.refreshFeeds()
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
                try owner.feeds.importOPML(Data(contentsOf: url))
                owner.refreshFeeds()
                owner.feedsChanged()
                return
            case "export":
                let file = Download(id: 0, suggestion: "Else Feeds.opml")
                file.append(owner.feeds.opml())
                showResult("Exported subscriptions to Downloads", try file.finish().lastPathComponent)
                return
            default:
                guard name.hasPrefix("read-"), let index = Int(name.dropFirst(5)),
                      state.rows.indices.contains(index) else { return }
                let row = state.rows[index]
                try owner.feeds.change { list in
                    guard let i = list.firstIndex(where: { $0.address == row.address }) else { return }
                    if row.read { list[i].read.remove(row.id) }
                    else { list[i].read.insert(row.id) }
                }
                owner.feedsChanged()
                return
            }
            if name != "previous" && name != "next" { rssOffset = 0 }
            navigate("reload")
        } catch { showResult("Couldn’t update feeds", error.localizedDescription) }
    }
}
