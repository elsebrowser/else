import AppKit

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

extension Application: NSMenuDelegate {
    var currentBrowser: Browser? { browsers.first { $0.window === NSApp.keyWindow } }

    func menuNeedsUpdate(_ menu: NSMenu) {
        menu.removeAllItems()
        if menu.title == "Privacy" {
            menu.addItem(withTitle: "Clear Browsing Data…", action: #selector(clearBrowsingData), keyEquivalent: "").target = self
            menu.addItem(.separator())
            let toggle = menu.addItem(withTitle: "Allow Cookies", action: #selector(toggleCookies), keyEquivalent: "")
            toggle.target = self
            toggle.state = allowCookies ? .on : .off
            menu.addItem(withTitle: "Clear HTTP Cache", action: #selector(clearCache), keyEquivalent: "").target = self
            menu.addItem(withTitle: "Clear Cookies", action: #selector(clearCookies), keyEquivalent: "").target = self
            return
        }
        if menu.title == "History" {
            addSessionItems(to: menu)
            menu.addItem(withTitle: "Show History", action: #selector(showHistory), keyEquivalent: "").target = self
            let remember = menu.addItem(withTitle: "Remember History", action: #selector(toggleHistory), keyEquivalent: "")
            remember.target = self
            remember.state = rememberHistory ? .on : .off
            let clear = menu.addItem(withTitle: "Clear History…", action: #selector(clearHistory), keyEquivalent: "")
            clear.target = self
            clear.isEnabled = !history.entries.isEmpty
            appendPages(history, to: menu)
            return
        }
        let browser = currentBrowser
        let toggle = menu.addItem(withTitle: browser?.favouriteAction ?? "Add to Favourites",
                                  action: #selector(toggleBookmark), keyEquivalent: "d")
        toggle.target = self
        toggle.isEnabled = browser?.canFavourite == true
        let show = menu.addItem(withTitle: "Show Favourites", action: #selector(showFavourites), keyEquivalent: "")
        show.target = self
        show.isEnabled = browser != nil
        menu.addItem(withTitle: "Show RSS Feeds", action: #selector(showRSS), keyEquivalent: "").target = self
        appendPages(bookmarks, to: menu)
    }

    var disableDomainBlocking: Bool {
        get { defaults.bool(forKey: "DisableDomainBlocking") }
        set { defaults.set(newValue, forKey: "DisableDomainBlocking") }
    }

    var disableCrossSiteBlocking: Bool {
        get { defaults.bool(forKey: "DisableCrossSiteBlocking") }
        set { defaults.set(newValue, forKey: "DisableCrossSiteBlocking") }
    }

    var allowCookies: Bool { !defaults.bool(forKey: "DisableCookies") }

    @objc func toggleCookies(_ sender: Any) {
        defaults.set(allowCookies, forKey: "DisableCookies")
        if !allowCookies { clearCookies(sender) } else { refreshSettings() }
    }

    @objc func clearCache(_ sender: Any) {
        clearData("clearCache", label: "HTTP cache")
    }

    @objc func clearCookies(_ sender: Any) {
        clearData("clearCookies", label: "Cookies")
    }

    @objc func clearBrowsingData(_ sender: Any) {
        defer { refreshSettings() }
        let alert = NSAlert()
        alert.messageText = "Clear browsing data in all tabs?"
        alert.informativeText = "This clears website settings, the saved session, crash recovery data, history, Back and Forward lists, saved and in-memory cookies, HTTP cache and JavaScript cache totals. Open windows, favourites and saved feeds will stay."
        alert.addButton(withTitle: "Cancel")
        alert.addButton(withTitle: "Clear Browsing Data")
        guard alert.runModal() == .alertSecondButtonReturn else { return }
        clearDomainSettings()
        do { try sessions.forget() } catch { NSAlert(error: error).runModal() }
        do { try history.clear(); refreshHistory() } catch { NSAlert(error: error).runModal() }
        clearData("clearData", label: "Browsing data")
    }

    func clearData(_ command: String, label: String) {
        if command == "clearData" { libraryTotals.clear() }
        if command != "clearCookies" {
            feedEngine?.close()
            feedEngine = nil
        }
        if command == "clearData" || command == "clearCookies" {
            do { try cookieStore.clear() }
            catch { NSAlert(error: error).runModal() }
        }
        if command != "clearCache" {
            for browser in browsers { browser.cookieList?.clear() }
            refreshSettings()
        }
        // Clearing disk fonts also needs a supervisor when all tabs are suspended.
        let active = browsers.filter { $0.engine.processID != nil }
        if active.isEmpty && command != "clearCookies" {
            let engine = makeEngine()
            Task {
                defer { engine.close() }
                do { _ = try await engine.load(Request(type: command, url: "", width: 0, scale: 1)) }
                catch { NSAlert(error: error).runModal() }
            }
        }
        for browser in active {
            Task {
                do {
                    _ = try await browser.engine.load(Request(type: command, url: "", width: 0, scale: 1))
                    if command == "clearData" {
                        browser.button("Back")?.isEnabled = false
                        browser.button("Forward")?.isEnabled = false
                        browser.panel?.pageChanged()
                    }
                    browser.status.stringValue = "\(label) cleared"
                } catch { browser.status.stringValue = error.localizedDescription }
            }
        }
    }

    var rememberHistory: Bool { !defaults.bool(forKey: "DisableHistory") }

    @objc func toggleHistory(_ sender: Any) {
        defer { refreshSettings() }
        defaults.set(rememberHistory, forKey: "DisableHistory")
    }

    @objc private func showHistory(_ sender: Any) { currentBrowser?.openAddress("else:history") }

    func refreshHistory() {
        for tab in browsers where tab.displayedURL == "else:history" { tab.refreshLibrary() }
    }

    @objc func clearHistory(_ sender: Any) {
        defer { refreshSettings() }
        let alert = NSAlert()
        alert.messageText = "Clear saved browsing history?"
        alert.informativeText = "Favourites and the Back and Forward lists of open tabs will stay available."
        alert.addButton(withTitle: "Clear History")
        alert.addButton(withTitle: "Cancel")
        guard alert.runModal() == .alertFirstButtonReturn else { return }
        do { try history.clear(); refreshHistory() }
        catch { currentBrowser?.status.stringValue = "Couldn’t clear history · \(error.localizedDescription)" }
    }

    private func appendPages(_ pages: SavedPages, to menu: NSMenu) {
        menu.addItem(.separator())
        if pages.readError != nil {
            menu.addItem(withTitle: "Couldn’t read \(menu.title)", action: nil, keyEquivalent: "").isEnabled = false
        }
        for page in pages.entries where SavedPages.webPage(page.address) {
            let title = page.title.isEmpty ? page.address : page.title
            let item = menu.addItem(withTitle: String(title.prefix(90)), action: #selector(openSaved), keyEquivalent: "")
            item.target = self
            item.representedObject = page.address
            item.toolTip = page.address
        }
    }

    @objc private func openSaved(_ item: NSMenuItem) {
        if let address = item.representedObject as? String { currentBrowser?.openAddress(address) }
    }

    @objc private func showRSS(_ sender: Any) { currentBrowser?.openAddress("else:rss") }

    @objc private func showFavourites(_ sender: Any) { currentBrowser?.showFavourites() }

    @objc private func toggleBookmark(_ sender: Any) { currentBrowser?.toggleFavourite() }

    func toggleFavourite(in browser: Browser) {
        guard browser.canFavourite else { return }
        let address = browser.displayedURL
        if !browser.isSaved, let url = URL(string: address),
            browser.formNavigation || url.query != nil || url.fragment != nil {
            let alert = NSAlert()
            alert.messageText = "Save this full address?"
            alert.informativeText = browser.document.feed != nil ? "This feed address may contain access tokens. Else saves it on this Mac and checks it automatically only if you enable scheduled refresh." : "The address or page title may contain personal information or access tokens. Favourites are saved on this Mac."
            alert.addButton(withTitle: "Cancel")
            alert.addButton(withTitle: browser.favouriteAction)
            guard alert.runModal() == .alertSecondButtonReturn else { return }
        }
        guard browser.canFavourite, browser.displayedURL == address else { return }
        if let feed = browser.document.feed {
            changeSubscription(address, feed: feed, in: browser)
            return
        }
        changeFavourite(.init(title: browser.window.title, address: address), in: browser)
    }

    func changeFavourite(_ entry: SavedPages.Entry, in browser: Browser) {
        do {
            try bookmarks.toggle(entry)
            for tab in browsers {
                tab.updateFavourite()
                if tab.displayedURL == "else:favourites" { tab.refreshLibrary() }
            }
            if browser.displayedURL != "else:favourites" {
                browser.showResult(bookmarks.contains(entry.address) ? "Added to Favourites" : "Removed from Favourites",
                                   pageTitle(entry.title), temporary: true)
            }
        } catch { browser.showResult("Couldn’t save favourites", error.localizedDescription) }
    }
}
