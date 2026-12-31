import AppKit

// Exercise the browser's navigation and zoom controls without contacting a site.
private struct ZoomPeer: Engine {
    let processID: pid_t? = nil
    func stopLoading() {}
    func close() {}

    func load(_ request: Request, progress: LoadProgress?) async throws -> Page {
        let json = """
        {"type":"rgba","width":1,"height":1,"documentHeight":1,"target":0,"top":0,
         "formats":["HTML"],"back":true,"forward":true,"url":"","title":"Page"}
        """
        var frame = try JSONDecoder().decode(Frame.self, from: Data(json.utf8))
        frame.url = request.type == "back" ? "https://example.invalid/back" : request.url
        return .rgba(Data(count: 4), frame)
    }
}

extension Smoke {
    static func checkDomainSettings() async throws {
        let id = UUID().uuidString
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(id)
        let defaults = UserDefaults(suiteName: id)!
        defer { defaults.removePersistentDomain(forName: id) }
        defaults.set(true, forKey: "DisableHistory")
        func application() -> Application {
            Application(directory: directory, defaults: UserDefaults(suiteName: id)!)
        }
        func makeTab(_ app: Application, isPrivate: Bool = false) -> Browser {
            let tab = Browser(engine: ZoomPeer(), isPrivate: isPrivate, tiled: false)
            tab.owner = app
            app.browsers.append(tab)
            return tab
        }
        let app = application()
        precondition(!app.sessions.enabled && !app.rememberHistory)
        let tab = makeTab(app)
        defer { tab.window.close() }
        tab.openAddress("https://EXAMPLE.invalid.:8443/find?q=private#result")
        try await ready(tab)
        let generation = tab.generation
        app.webStyles = ["example.invalid/find": "p { color: red }"]
        tab.submitAddress("!css")
        let editor = tab.commandPanel!.body as! SiteStylePanel
        precondition(editor.text.string.isEmpty && tab.window.firstResponder === editor.text)
        let css = "a { display: none !important }"
        editor.text.insertText(css, replacementRange: NSRange(location: 0, length: 0))
        let deadline = SuspendingClock.now + .seconds(3)
        while app.webStyles["example.invalid"] != css && SuspendingClock.now < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }
        try await ready(tab)
        precondition(tab.generation == generation && tab.latest?.updateStyles == true)
        precondition(tab.latest?.webStyles?["example.invalid"] == css && tab.latest?.pixelsOnly == false)
        tab.submitAddress("!css")
        let reopenedEditor = tab.commandPanel!.body as! SiteStylePanel
        precondition(reopenedEditor.text.string == css)
        reopenedEditor.text.selectAll(nil)
        reopenedEditor.text.deleteBackward(nil)
        tab.commandPanel!.dismiss()
        try await ready(tab)
        precondition(app.webStyles == ["example.invalid/find": "p { color: red }"])
        tab.zoom(by: 2)
        try await ready(tab)
        precondition(tab.sessionTab.address == tab.displayedURL && tab.displayedZoom == 1.25)
        let saved = defaults.dictionary(forKey: "DomainSettings") as? [String: [String: Int]]
        precondition(saved == ["example.invalid": ["zoom": 125]])

        let reopened = application()
        let other = makeTab(reopened)
        let personal = makeTab(reopened, isPrivate: true)
        defer { other.window.close() }
        other.openAddress("example.invalid/news")
        try await ready(other)
        precondition(other.displayedZoom == 1.25)
        personal.openAddress("https://example.invalid/news")
        try await ready(personal)
        precondition(personal.zoom == 1)
        personal.zoomOut(self)
        try await ready(personal)
        precondition(personal.zoom == 0.9 && reopened[domain: "example.invalid"].zoom == 125)

        personal.follow("https://elsewhere.invalid/")
        try await ready(personal)
        precondition(personal.displayedZoom == 1)
        personal.follow("https://example.invalid/")
        try await ready(personal)
        precondition(personal.displayedZoom == 0.9)

        other.address.stringValue = "a search"
        other.submit(self)
        try await ready(other)
        precondition(other.displayedZoom == 1)
        // Supersede a zoomed navigation before its first frame arrives.
        other.openAddress("example.invalid/news")
        precondition(other.zoom == 1.25)
        other.address.stringValue = "another search"
        other.submit(self)
        try await ready(other)
        precondition(other.displayedZoom == 1)
        other.openAddress("example.invalid/news")
        try await ready(other)
        precondition(other.displayedZoom == 1.25)
        other.follow("https://docs.example.invalid/page")
        try await ready(other)
        precondition(other.displayedZoom == 1)
        other.zoomOut(self)
        try await ready(other)
        other.back(self)
        try await ready(other)
        precondition(other.displayedZoom == 1.25 && other.displayedURL == "https://example.invalid/back")
        other.zoomButton.performClick(nil)
        try await ready(other)
        precondition(other.displayedZoom == 1 && personal.zoom == 0.9)
        precondition(defaults.dictionary(forKey: "DomainSettings")?["example.invalid"] == nil)
        precondition(reopened[domain: "docs.example.invalid"].zoom == 90)

        other.prepareSessionTab(SessionTab(address: "https://example.invalid/", zoom: 125))
        precondition(other.zoom == 1 && other.deferredTab?.zoom == 100)

        let secondPrivate = makeTab(reopened, isPrivate: true)
        secondPrivate.openAddress("example.invalid")
        try await ready(secondPrivate)
        precondition(secondPrivate.displayedZoom == 0.9)
        secondPrivate.window.close()
        personal.window.close()
        precondition(reopened.privateZoom.isEmpty)

        // An unrelated setting must survive both a zoom change and a reset.
        defaults.set(["example.invalid": ["other": "keep"]], forKey: "DomainSettings")
        reopened[domain: "example.invalid"].zoom = 125
        reopened[domain: "example.invalid"].zoom = 100
        let kept = defaults.dictionary(forKey: "DomainSettings")?["example.invalid"] as? [String: String]
        precondition(kept == ["other": "keep"])
        reopened.clearDomainSettings()
        precondition(defaults.object(forKey: "DomainSettings") == nil)
        precondition(DomainSettings.domain(for: "else:welcome") == nil)
        precondition(DomainSettings.domain(for: "file:///tmp/page") == nil)
    }
}
