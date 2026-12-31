import AppKit
import UserNotifications

extension Smoke {
    static func checkLibrary() throws {
        try checkBugReports()
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        let saved = SavedPages("Bookmarks", directory: dir)
        let page = SavedPages.Entry(title: "Café", address: "https://example.invalid/one#two")
        try saved.toggle(page)
        let reopened = SavedPages("Bookmarks", directory: dir)
        precondition(reopened.entries == [page])
        let file = dir.appendingPathComponent("Bookmarks.json")
        let attributes = try FileManager.default.attributesOfItem(atPath: file.path)
        precondition(attributes[.posixPermissions] as? Int == 0o600)
        try reopened.toggle(page)
        try reopened.toggle(.init(title:"Local",address:"else:welcome"))
        precondition(SavedPages("Bookmarks", directory: dir).entries.isEmpty)
        let history = SavedPages("History", directory: dir)
        let first = SavedPages.Entry(title: "One", address: "https://example.invalid/one")
        let second = SavedPages.Entry(title: "Two", address: "https://example.invalid/two")
        try history.record(first)
        try history.record(second)
        try history.record(first)
        for url in ["https://example.invalid/?id=1#private", "https://example.invalid/#token",
                    "https://user:pass@example.invalid/", "else:welcome", "file:///local"] {
            try history.record(.init(title: "Private", address: url))
        }
        let recent = SavedPages("History", directory: dir)
        precondition(recent.entries == [first, second])
        try recent.clear()
        precondition(SavedPages("History", directory: dir).entries.isEmpty)
        try Data("broken".utf8).write(to: file)
        do {
            try SavedPages("Bookmarks", directory: dir).toggle(page)
            fatalError("Overwrote an unreadable library")
        } catch is DecodingError {}
    }
}

private struct LateFeedEngine: Engine {
    let processID: pid_t? = nil
    let beforeReply: @MainActor @Sendable () throws -> Void
    func stopLoading() {}
    func close() {}
    func load(_ request: Request, progress: LoadProgress?) async throws -> Page {
        precondition(request.cookies == false && request.disableJavaScript == true && request.type == "rss")
        try await beforeReply()
        return .feed(Feed(title: "Late reply", items: []))
    }
}

private struct SuggestionEngine: Engine {
    let processID: pid_t? = nil
    func stopLoading() {}
    func close() {}
    func load(_ request: Request, progress: LoadProgress?) async throws -> Page { .text(request.url) }
}

extension Smoke {
    static func checkReminders() throws {
        let now = Date(timeIntervalSince1970: 2_000_000_000)
        let address = "https://example.invalid/article?private"
        for (input, delay) in [("10m", 600), ("2H", 7200), ("1d", 86400)] {
            let reminder = PageReminder(input + " Read this", address: address, isPrivate: true, now: now)!
            precondition(reminder.date == now.addingTimeInterval(Double(delay)))
            let request = reminder.request()
            let trigger = request.trigger as! UNCalendarNotificationTrigger
            precondition(!trigger.repeats && trigger.nextTriggerDate() == reminder.date)
            precondition(request.content.title == "Read this" && !request.content.body.contains("example"))
            precondition(request.content.userInfo["address"] as? String == address)
            precondition(request.content.userInfo["private"] as? Bool == true)
        }
        for input in ["", "0m", "-1h", "3", "5x", "999999999999999999d"] {
            precondition(PageReminder(input, address: address, isPrivate: false) == nil)
        }
        precondition(PageReminder("1h", address: "else:settings", isPrivate: false) == nil)
        let browser = Browser(engine: SuggestionEngine())
        defer { browser.window.close() }
        browser.displayedURL = address
        browser.displayed = browser.generation
        browser.submitAddress("!remind 1h")
        precondition(browser.commandPanel?.heading.stringValue == "Save this page reminder?")
        browser.commandPanel?.dismiss()
    }

    static func checkFeedRefresh() async throws {
        let id = UUID().uuidString
        let defaults = UserDefaults(suiteName: id)!
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(id)
        defer {
            defaults.removePersistentDomain(forName: id)
            try? FileManager.default.removeItem(at: directory)
        }
        let reader = FeedReader(directory: directory, defaults: defaults) { SuggestionEngine() }
        let url = "https://example.invalid/feed"
        let item = Feed.Article(id: "1", title: "Saved", link: "", text: "Available offline", date: 1)
        try reader.store.change { $0.append(Subscription(address: url, feed: Feed(title: "News", items: [item]))) }
        precondition(reader.schedule == .manual && reader.nextRefresh == nil)
        reader.refreshIfDue()
        precondition(reader.engine == nil)
        reader.refresh()
        precondition(reader.refreshing)
        // The fixture engine supplies no feed, as on a failed offline check.
        await reader.task?.value
        precondition(reader.failures.contains(url) && reader.store.subscriptions.first?.feed.items.first?.text == item.text)
        let last = defaults.object(forKey: "LastFeedRefresh") as! Date
        for (choice, seconds) in [(FeedRefresh.hourly, 3600.0), (.daily, 86400), (.weekly, 604800)] {
            reader.schedule = choice
            let reopened = FeedReader(directory: directory, defaults: defaults) { SuggestionEngine() }
            precondition(reopened.nextRefresh == last.addingTimeInterval(seconds))
            reopened.refreshIfDue()
            precondition(reopened.engine == nil)
        }
        defaults.set(Date.distantPast, forKey: "LastFeedRefresh")
        reader.refreshIfDue()
        precondition(reader.refreshing && reader.automatic)
        reader.schedule = .manual
        precondition(!reader.automatic && reader.nextRefresh == nil)
        precondition(!reader.refreshing)
        // Simulate a reply that arrives despite stopLoading or close.
        for action in ["manual", "close", "remove"] {
            let feed = Feed(title: "Original", items: [item])
            let folder = directory.appendingPathComponent(action)
            var target: FeedReader!
            let engine = LateFeedEngine {
                switch action {
                case "manual": target.schedule = .manual
                case "close": target.close()
                default: try target.toggle(url, feed: nil)
                }
            }
            target = FeedReader(directory: folder, defaults: defaults) { engine }
            try target.toggle(url, feed: feed)
            target.schedule = .daily
            target.refresh(automatic: true)
            await target.task?.value
            precondition(!target.refreshing && target.failures.isEmpty)
            if action == "remove" {
                precondition(target.store.subscriptions.isEmpty && target.engine == nil)
            } else {
                precondition(target.store.subscriptions.first?.feed == feed)
            }
            target = nil
        }
    }

    static func checkFeeds() throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: directory) }
        let app = Application(directory: directory) { SuggestionEngine() }
        let browser = app.makeBrowser()
        defer { browser.window.close() }
        let url = "https://example.invalid/feed"
        let article = Feed.Article(id: "a", title: "First", link: "https://example.invalid/a", text: "Body", date: 123)
        let feed = Feed(title: "News & notes", items: [article])
        browser.displayedURL = url
        browser.currentURL = url
        browser.document = DisplayedDocument(feedURL: url)
        browser.displayed = browser.generation
        precondition(browser.favouriteAction == "Add to Favourites")
        browser.document = DisplayedDocument(feed: feed)
        browser.updateFavourite()
        let star = browser.controls.bar.star
        precondition(star.toolTip == "Subscribe to Feed (⌘D)")
        star.performClick(nil)
        precondition(star.toolTip == "Unsubscribe from Feed (⌘D)" && app.bookmarks.entries.isEmpty)
        precondition(FeedStore(directory: directory).subscriptions.first?.feed == feed)
        browser.submitAddress("!rss")
        precondition(browser.currentURL == "else:rss")
        browser.displayedURL = browser.currentURL
        browser.document.feed = nil
        browser.elsePages.displayedRSS = browser.rssPage()
        browser.displayed = browser.generation
        let other = app.makeBrowser()
        defer { other.window.close() }
        other.currentURL = "else:rss"
        other.elsePages.rssUnread = true
        var request = Request(type: "back", url: url, width: 600, scale: 1)
        other.elsePages.prepare(&request, in: other, traversal: true)
        precondition(request.rss?.rows.count == 1 && request.history != nil && request.settings != nil)
        browser.chooseElseOption(url, name: "feeds", index: 1)
        precondition(browser.elsePages.rssSelection == nil)
        browser.rssAction("read-0")
        // Another tab marked the row read before this traversal committed.
        other.displayedURL = other.currentURL
        other.elsePages.present(other.displayedURL, request: request)
        other.displayed = other.generation
        precondition(other.rssPage()?.rows.isEmpty == true && browser.rssPage()?.rows.count == 1)
        other.elsePages.refresh(in: other)
        precondition(other.displayed != other.generation)
        other.chooseElseOption("else:rss", name: "feeds", index: 1)
        precondition(other.elsePages.rssSelection == nil)
        other.elsePages.present(url, request: request)
        precondition(other.elsePages.displayedRSS == nil)
        let reopened = FeedStore(directory: directory)
        precondition(reopened.subscriptions.first?.read == ["a"])
        let newer = Feed.Article(id: "b", title: "Second", link: "", text: "More", date: 456)
        try reopened.change { $0[0].merge(Feed(title: feed.title, items: [newer, article])) }
        var offset = 0
        let unread = RSSPage.make(store: reopened, failures: [], refreshing: false, selection: nil, unread: true, offset: &offset)
        precondition(unread.rows.map(\.id) == ["b"])
        let imported = FeedStore(directory: directory.appendingPathComponent("imported"))
        try imported.importOPML(reopened.opml())
        try imported.importOPML(reopened.opml())
        precondition(imported.subscriptions.count == 1 && imported.subscriptions[0].feed.title == feed.title)
        precondition(imported.contains(url) && imported.subscriptions[0].feed.items.isEmpty)
        browser.displayedURL = url
        browser.document.feed = feed
        browser.displayed = browser.generation
        browser.toggleFavourite()
        precondition(app.feeds.store.subscriptions.isEmpty && app.bookmarks.entries.isEmpty)
        browser.document.feedURL = url
        browser.unload()
        precondition(browser.document.feed == nil && browser.document.feedURL == nil)
        let reader = app.makeBrowser()
        defer { reader.window.close() }
        reader.displayedURL = "else:rss"
        reader.displayed = reader.generation
        reader.elsePages.rssSelection = url
        reader.elsePages.rssUnread = true
        reader.elsePages.displayedRSS = reader.rssPage()
        reader.unload()
        precondition(reader.elsePages.displayedRSS == nil && reader.elsePages.rssSelection == url && reader.elsePages.rssUnread)
    }

    static func checkFavourites() throws {
        try checkFeeds()
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        let app = Application(directory: directory) { SuggestionEngine() }
        let browser = app.makeBrowser()
        let other = app.makeBrowser()
        defer { browser.window.close(); other.window.close() }
        let address = "https://example.invalid/article"
        browser.submitAddress("!favourites")
        precondition(browser.currentURL == "else:favourites" && browser.commandPanel == nil)
        precondition(browser.libraryPage(history: false)?.rows.isEmpty == true)
        let star = browser.controls.bar.star
        precondition(!star.isEnabled)
        for tab in [browser, other] {
            tab.window.contentView?.layoutSubtreeIfNeeded()
            tab.displayedURL = address
            tab.currentURL = address
            tab.window.title = "Café"
            tab.displayed = tab.generation
        }
        precondition(star.isEnabled && star.toolTip == "Add to Favourites (⌘D)")
        star.performClick(nil)
        precondition(browser.commandPanel?.heading.stringValue == "Added to Favourites")
        let saved = SavedPages.Entry(title: "Café", address: address)
        precondition(SavedPages("Bookmarks", directory: directory).entries == [saved])
        precondition(other.controls.bar.star.toolTip == "Remove from Favourites (⌘D)")
        browser.generation += 1
        precondition(!star.isEnabled)
        browser.generation = browser.displayed
        precondition(star.isEnabled)
        let second = SavedPages.Entry(title: "Guide", address: "https://docs.invalid/")
        try app.bookmarks.toggle(second)
        browser.submitAddress("!favourites")
        func presentFavourites() {
            browser.displayedURL = "else:favourites"
            browser.elsePages.displayedLibrary = browser.libraryPage(history: false)
            browser.displayed = browser.generation
        }
        presentFavourites()
        precondition(browser.elsePages.displayedLibrary?.rows == [second, saved] && !star.isEnabled)
        browser.libraryAction("search", query: "CAFE")
        presentFavourites()
        precondition(browser.elsePages.displayedLibrary?.rows == [saved])
        browser.libraryAction("remove-0", query: "")
        precondition(other.controls.bar.star.toolTip == "Add to Favourites (⌘D)")
        precondition(SavedPages("Bookmarks", directory: directory).entries == [second])
        presentFavourites()
        precondition(browser.elsePages.displayedLibrary?.rows.isEmpty == true)
        other.toggleFavourite()
        precondition(browser.displayed != browser.generation)
        presentFavourites()
        precondition(browser.elsePages.displayedLibrary?.rows == [saved])
        browser.libraryAction("query", query: "docs.invalid")
        presentFavourites()
        precondition(browser.elsePages.displayedLibrary?.rows == [second])
        browser.follow(second.address)
        precondition(browser.currentURL == second.address && browser.action == "load")
        browser.libraryAction("remove-0", query: "")
        precondition(app.bookmarks.contains(second.address))
        try app.history.record(second)
        browser.submitAddress("!history")
        precondition(browser.currentURL == "else:history")
        browser.displayedURL = browser.currentURL
        browser.displayed = browser.generation
        browser.elsePages.displayedLibrary = browser.libraryPage(history: true)
        precondition(browser.elsePages.displayedLibrary?.rows == [second])
        browser.libraryAction("remove-0", query: "")
        precondition(app.history.entries.isEmpty && app.bookmarks.contains(second.address))
    }

    static func checkAddressSuggestions() throws {
        let id = UUID().uuidString
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(id)
        let defaults = UserDefaults(suiteName: id)!
        defer { defaults.removePersistentDomain(forName: id) }
        let history = SavedPages("History", directory: dir)
        let first = SavedPages.Entry(title: "First", address: "https://www.example.invalid/first")
        let second = SavedPages.Entry(title: "Second", address: "https://example.invalid/second")
        let path = SavedPages.Entry(title: "Guide", address: "https://docs.invalid/example")
        let title = SavedPages.Entry(title: "An Example Café", address: "https://docs.invalid/home")
        let article = SavedPages.Entry(title: "Article", address: "https://journals.plos.org/ploscompbiol/article?id=10.1371/journal.pcbi.1003833")
        let other = SavedPages.Entry(title: "Other", address: "https://journals.plos.org/ploscompbiol/article?id=2")
        for entry in [first, second, path, title, other, article] { try history.record(entry) }
        let app = Application(directory: dir, defaults: defaults) { SuggestionEngine() }
        precondition(app.history.matches(" EXAMPLE ") == [second, first, path, title])
        precondition(app.history.matches("cafe") == [title])
        precondition(app.history.matches("plos") == [article, other])
        precondition(SessionTab.eligible(article.address))
        precondition(app.history.matches(" ").isEmpty)
        let ephemeral = app.makeBrowser(isPrivate: true)
        defer { ephemeral.window.close() }
        precondition(ephemeral.isPrivate && app.sessions.capture() == nil)
        let privateURL = "https://private.invalid/article"
        var request = Request(type: "load", url: privateURL, width: 800, scale: 1)
        request.initial = true
        ephemeral.displayedURL = privateURL
        ephemeral.displayed = ephemeral.generation
        let before = app.history.entries
        ephemeral.present(.success(.text("Private article")), for: request)
        precondition(app.history.entries == before && app.sessions.capture() == nil)
        if ephemeral.address.window == nil {
            ephemeral.window.contentView!.addSubview(ephemeral.address)
        }
        ephemeral.focus(self)
        let privateEditor = ephemeral.address.currentEditor() as! NSTextView
        privateEditor.string = "exam"
        ephemeral.controlTextDidChange(Notification(name: NSControl.textDidChangeNotification))
        precondition(ephemeral.suggestions.superview == nil)
        privateEditor.string = "!cou"
        ephemeral.controlTextDidChange(Notification(name: NSControl.textDidChangeNotification))
        precondition(ephemeral.suggestions.contentView?.subviews.count == 1)
        privateEditor.doCommand(by: #selector(NSResponder.insertNewline(_:)))
        precondition((ephemeral.commandPanel?.body as? NSTextField)?.stringValue.hasPrefix("1 paragraph · 2 words · 14 letters") == true && app.history.entries == before)

        let browser = app.makeBrowser()
        precondition(!browser.isPrivate && browser.window.tabbingIdentifier != ephemeral.window.tabbingIdentifier)
        precondition(app.sessions.capture()?.windows.count == 1)
        defer { browser.window.close() }
        browser.window.contentView?.layoutSubtreeIfNeeded()
        // AppKit can defer attaching the toolbar in a hidden test window.
        if browser.address.window == nil {
            browser.window.contentView!.addSubview(browser.controls.bar)
            browser.controls.bar.frame = NSRect(x: 90, y: 540, width: 460, height: 26)
            browser.controls.bar.layoutSubtreeIfNeeded()
        }
        precondition(browser.window.makeFirstResponder(browser.address))
        browser.focus(self)
        let editor = browser.address.currentEditor() as! NSTextView
        func type(_ s: String) {
            editor.insertText(s, replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
        }
        type("plos")
        editor.doCommand(by: #selector(NSResponder.insertTab(_:)))
        precondition(editor.string == article.address)
        type("exam")
        let list = browser.suggestions
        precondition(list.superview != nil && list.contentView?.subviews.count == 4)
        precondition(!browser.loading && browser.currentURL == "else:welcome")
        editor.doCommand(by: #selector(NSResponder.moveDown(_:)))
        editor.doCommand(by: #selector(NSResponder.moveDown(_:)))
        editor.doCommand(by: #selector(NSResponder.insertTab(_:)))
        precondition(editor.string == first.address && list.superview == nil)
        type("docs")
        editor.doCommand(by: #selector(NSResponder.cancelOperation(_:)))
        precondition(editor.string == "docs" && list.superview == nil)
        app.toggleHistory(self)
        type("exam")
        precondition(list.superview == nil)
        type("!")
        let names = list.contentView!.subviews.compactMap { ($0 as? NSButton)?.title }
        precondition(names.first == "!help" && names.count == BrowserCommand.allCases.count)
        precondition(Array(names.dropFirst()) == names.dropFirst().sorted())
        editor.doCommand(by: #selector(NSResponder.moveDown(_:)))
        editor.doCommand(by: #selector(NSResponder.moveDown(_:)))
        editor.doCommand(by: #selector(NSResponder.insertTab(_:)))
        precondition(editor.string == "!cert" && list.superview == nil && !browser.loading)
        type("!se")
        editor.doCommand(by: #selector(NSResponder.insertTab(_:)))
        precondition(editor.string == "!settings")
        type("  !LI")
        editor.doCommand(by: #selector(NSResponder.insertTab(_:)))
        precondition(editor.string == "!links")
        type("!links example")
        precondition(list.superview == nil)
        type("!missing")
        precondition(list.superview == nil)
        type("!co")
        editor.doCommand(by: #selector(NSResponder.cancelOperation(_:)))
        precondition(list.superview == nil && editor.string == "!co")
        type("!cou")
        (list.contentView!.subviews.first as! NSButton).performClick(nil)
        precondition(browser.commandPanel?.heading.stringValue == "No page to count" && list.superview == nil)
        precondition(!browser.loading && browser.currentURL == "else:welcome")
        browser.focus(self)
        app.toggleHistory(self)
        type("docs")
        precondition(list.superview != nil)
        type("unmatched")
        precondition(list.superview == nil)
        type("exam")
        editor.doCommand(by: #selector(NSResponder.moveDown(_:)))
        editor.doCommand(by: #selector(NSResponder.insertNewline(_:)))
        precondition(browser.currentURL == second.address && list.superview == nil)
        browser.focus(self)
        browser.address.currentEditor()?.string = "docs"
        browser.controlTextDidChange(Notification(name: NSControl.textDidChangeNotification))
        let row = list.contentView!.subviews.first as! NSButton
        row.performClick(nil)
        precondition(browser.currentURL == title.address && list.superview == nil)
    }
}
