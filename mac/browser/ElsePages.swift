import AppKit

func isHelpPage(_ address: String) -> Bool {
    switch address {
    case "else:help", "else:help/tabs", "else:help/reading", "else:help/library", "else:help/feeds",
         "else:help/privacy", "else:help/cookies", "else:help/commands", "else:help/shortcuts": true
    default: false
    }
}

// Pages built into the engine, which need no network, cookies or history.
func isBundledPage(_ address: String) -> Bool {
    switch address {
    case "else:welcome", "else:about", "else:commands", "else:settings", "else:favourites", "else:rss", "else:history": true
    default: isHelpPage(address)
    }
}

// Only typed addresses and saved sessions accept the original spelling.
func canonicalAddress(_ address: String) -> String {
    guard address.hasPrefix("about:") else { return address }
    if address == "about:else" { return "else:about" }
    let candidate = "else:" + address.dropFirst(6)
    return candidate != "else:about" && isBundledPage(candidate) ? candidate : address
}

@MainActor
final class ElsePages {
    var rssSelection: String?
    var rssUnread = false
    var rssOffset = 0
    var libraryQuery = ""
    var libraryOffset = 0
    var settingsSection = "general"

    // Keep the rendered rows stable while other tabs edit the underlying data.
    var displayedRSS: RSSPage?
    var displayedLibrary: Request.LibraryPage?
    var displayedSettings: Request.Settings?

    func prepare(_ request: inout Request, in tab: Browser, traversal: Bool) {
        let url = tab.currentURL
        if traversal || url == "else:rss" { request.rss = tab.rssPage() }
        if traversal || url == "else:history" { request.history = tab.libraryPage(history: true) }
        if traversal || url == "else:favourites" { request.favourites = tab.libraryPage(history: false) }
        if traversal || url == "else:settings" { request.settings = tab.pageSettings }
        if traversal || url != "else:settings" { request.readerCSS = tab.owner?.readerCSS }
        if traversal || !isBundledPage(url) { request.webStyles = tab.owner?.webStyles }
    }

    func unload() {
        displayedRSS = nil
        displayedLibrary = nil
        displayedSettings = nil
    }

    func present(_ url: String, request: Request) {
        unload()
        switch url {
        case "else:rss": displayedRSS = request.rss
        case "else:favourites": displayedLibrary = request.favourites
        case "else:history": displayedLibrary = request.history
        case "else:settings": displayedSettings = request.settings
        default: break
        }
    }

    func refresh(in tab: Browser) {
        if displayedSettings != nil { tab.refreshSettings() }
        if displayedLibrary != nil { tab.refreshLibrary() }
        if displayedRSS != nil { tab.refreshRSS() }
    }

    static func isStyleEditor(_ origin: URL?, _ field: FormControl) -> Bool {
        origin?.absoluteString == "else:settings" && field.name == "styleCSS"
    }
}

extension Browser {
    func chooseElseOption(_ url: String, name: String, index: Int) {
        guard displayed == generation, displayedURL == url else { return }
        switch (url, name) {
        case ("else:settings", "feedRefresh"): chooseFeedRefresh(index)
        case ("else:rss", "feeds"): chooseFeed(index)
        default: break
        }
    }

    func activateElseControl(_ url: String, field f: FormControl, sender: NSControl, forms: FormViews) {
        guard displayedURL == url, displayed == generation else { return }
        switch url {
        case "else:rss":
            if f.kind == "button" { rssAction(f.name) }
        case "else:favourites", "else:history":
            guard let input = forms.view(named: "query") as? NSTextField else { return }
            libraryAction(f.name, query: input.stringValue)
        case "else:settings":
            activateSetting(f, sender: sender, forms: forms)
        default:
            if isHelpPage(url), f.kind == "button", isHelpPage(f.name), url != f.name {
                openAddress(f.name)
            }
        }
    }
}
