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
