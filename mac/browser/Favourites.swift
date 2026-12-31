import AppKit

extension Browser {
    var canFavourite: Bool {
        displayed == generation && SavedPages.webPage(displayedURL)
    }

    var isSaved: Bool {
        feed != nil ? owner?.feeds.contains(displayedURL) == true : owner?.bookmarks.contains(displayedURL) == true
    }

    var favouriteAction: String {
        if feed != nil { return isSaved ? "Unsubscribe from Feed" : "Subscribe to Feed" }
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

    func showFavourites() { openAddress("about:favourites") }

    private static let pageSize = 20

    func libraryPage(history: Bool) -> Request.LibraryPage? {
        guard let saved = history ? owner?.history : owner?.bookmarks else { return nil }
        let matches = saved.entries.filter {
            SavedPages.webPage($0.address) && (libraryQuery.isEmpty ||
                $0.title.localizedStandardContains(libraryQuery) ||
                $0.address.localizedStandardContains(libraryQuery))
        }
        let size = Self.pageSize
        libraryOffset = min(libraryOffset, max(0, matches.count - 1) / size * size)
        let end = min(libraryOffset + size, matches.count)
        return .init(query: libraryQuery, previous: libraryOffset > 0, next: end < matches.count,
                     failed: saved.readError != nil, rows: Array(matches[libraryOffset..<end]))
    }

    func refreshLibrary() {
        guard displayed == generation, displayedURL == "about:favourites" || displayedURL == "about:history",
              displayedLibrary != libraryPage(history: displayedURL == "about:history") else { return }
        navigate("reload", restore: sessionTab)
    }

    func libraryAction(_ name: String, query: String) {
        guard displayed == generation, displayedURL == "about:favourites" || displayedURL == "about:history",
              let page = displayedLibrary, let owner else { return }
        switch name {
        case "query", "search", "clear":
            libraryQuery = name == "clear" ? "" : query.trimmingCharacters(in: .whitespacesAndNewlines)
            libraryOffset = 0
        case "previous" where page.previous: libraryOffset -= Self.pageSize
        case "next" where page.next: libraryOffset += Self.pageSize
        default:
            // Resolve against the displayed snapshot even if another tab has edited the list.
            guard name.hasPrefix("remove-"), let index = Int(name.dropFirst(7)),
                  page.rows.indices.contains(index) else { return }
            let entry = page.rows[index]
            if displayedURL == "about:history" {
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
