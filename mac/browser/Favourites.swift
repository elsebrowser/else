import AppKit

extension Browser {
    var canFavourite: Bool {
        displayed == generation && SavedPages.webPage(displayedURL)
    }

    var isSaved: Bool {
        document.feed != nil ? owner?.feeds.store.contains(displayedURL) == true : owner?.bookmarks.contains(displayedURL) == true
    }

    var favouriteAction: String {
        if document.feed != nil { return isSaved ? "Unsubscribe from Feed" : "Subscribe to Feed" }
        return isSaved ? "Remove from Favourites" : "Add to Favourites"
    }

    func updateFavourite() {
        let star = controls.bar.star
        let saved = isSaved
        let action = favouriteAction
        star.image = NSImage(systemSymbolName: saved ? "star.fill" : "star", accessibilityDescription: action)
        star.setAccessibilityLabel(action)
        star.toolTip = action + " (⌘D)"
        star.isEnabled = canFavourite
    }

    @objc func toggleFavourite() { owner?.toggleFavourite(in: self) }

    func showFavourites() { openAddress("else:favourites") }

    private static let pageSize = 20

    func libraryPage(history: Bool) -> Request.LibraryPage? {
        guard let saved = history ? owner?.history : owner?.bookmarks else { return nil }
        let matches = saved.entries.filter {
            SavedPages.webPage($0.address) && (elsePages.libraryQuery.isEmpty ||
                $0.title.localizedStandardContains(elsePages.libraryQuery) ||
                $0.address.localizedStandardContains(elsePages.libraryQuery))
        }
        let size = Self.pageSize
        elsePages.libraryOffset = min(elsePages.libraryOffset, max(0, matches.count - 1) / size * size)
        let end = min(elsePages.libraryOffset + size, matches.count)
        return .init(query: elsePages.libraryQuery, previous: elsePages.libraryOffset > 0, next: end < matches.count,
                     failed: saved.readError != nil, rows: Array(matches[elsePages.libraryOffset..<end]))
    }

    func refreshLibrary() {
        guard displayed == generation, displayedURL == "else:favourites" || displayedURL == "else:history",
              elsePages.displayedLibrary != libraryPage(history: displayedURL == "else:history") else { return }
        navigate("reload", restore: sessionTab)
    }

    func libraryAction(_ name: String, query: String) {
        guard displayed == generation, displayedURL == "else:favourites" || displayedURL == "else:history",
              let page = elsePages.displayedLibrary, let owner else { return }
        switch name {
        case "query", "search", "clear":
            elsePages.libraryQuery = name == "clear" ? "" : query.trimmingCharacters(in: .whitespacesAndNewlines)
            elsePages.libraryOffset = 0
        case "previous" where page.previous: elsePages.libraryOffset -= Self.pageSize
        case "next" where page.next: elsePages.libraryOffset += Self.pageSize
        default:
            // Resolve against the displayed snapshot even if another tab has edited the list.
            guard name.hasPrefix("remove-"), let index = Int(name.dropFirst(7)),
                  page.rows.indices.contains(index) else { return }
            let entry = page.rows[index]
            if displayedURL == "else:history" {
                do {
                    try owner.history.remove(entry.address)
                    owner.refreshHistory()
                    owner.refreshSettings()
                } catch { showResult("Couldn’t remove history entry", error.localizedDescription) }
            } else if owner.bookmarks.contains(entry.address) {
                owner.changeFavourite(entry, in: self)
            }
            return
        }
        navigate("reload")
    }
}

extension Application {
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
