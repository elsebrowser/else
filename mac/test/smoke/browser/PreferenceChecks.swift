import AppKit
import CryptoKit

@MainActor
private final class PreferencePeer: Engine {
    nonisolated var processID: pid_t? { getpid() }
    nonisolated func stopLoading() {}
    nonisolated func close() {}
    var queries = 0
    var items: [CookieInfo]

    init(_ items: [CookieInfo]) { self.items = items }

    func load(_ request: Request, progress: LoadProgress?) async throws -> Page {
        if request.type == "clearCookies" {
            items.removeAll()
            return .sessionCookies([])
        }
        precondition(request.type == "sessionCookies")
        queries += 1
        if let item = request.removeCookie { items.removeAll { $0 == item } }
        return .sessionCookies(items)
    }
}

extension Smoke {
    static func checkPreferences(_ executable: URL) async throws {
        let id = UUID().uuidString
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(id)
        let defaults = UserDefaults(suiteName: id)!
        defer { defaults.removePersistentDomain(forName: id) }
        let key = SymmetricKey(size: .bits256)
        let store = CookieStore(directory: dir, keyProvider: { _ in key })
        let expiry = Int64(Date().timeIntervalSince1970 * 1000) + 86400000
        let saved = StoredCookie(origin: "https://saved.invalid", name: "login", domain: "", path: "/",
                                 value: "private", quoted: false, secure: true, httpOnly: true,
                                 strict: true, expires: expiry)
        let initial = store.snapshot(since: nil)
        store.apply([saved], epoch: initial.epoch)
        let memory = CookieInfo(origin: "https://memory.invalid", name: "temporary",
                                domain: "", path: "/account", httpOnly: true, strict: false)
        let peer = PreferencePeer([memory])
        var first = true
        let settingsApp = Application(directory: dir, defaults: defaults, cookieStore: store) {
            if first { first = false; return peer }
            return ProcessEngine(executable: executable)
        }
        let delta = LibraryStats(downloaded: 4, revalidated: 2, verified: 3, reused: 8, blocked: 1, savedBytes: 4096)
        settingsApp.libraryTotals.add(delta)
        settingsApp.libraryTotals.add(delta)
        let total = LibraryStats(downloaded: 8, revalidated: 4, verified: 6, reused: 16, blocked: 2, savedBytes: 8192)
        precondition(LibraryTotals(defaults).snapshot == total)
        let browser = settingsApp.makeBrowser()
        precondition(browser.pageSettings?.libraryStats == total)
        settingsApp.libraryTotals.clear()
        precondition(LibraryTotals(defaults).snapshot == LibraryStats())
        defer { browser.window.close() }
        func waitFor(_ condition: () -> Bool) async throws {
            let deadline = SuspendingClock.now + .seconds(3)
            while !condition() && SuspendingClock.now < deadline { try await Task.sleep(for: .milliseconds(10)) }
            precondition(condition())
        }
        settingsApp.showPreferences(self)
        let tab = settingsApp.browsers.last!
        defer { tab.window.close() }
        func control(_ index: Int) async throws -> NSButton {
            let view = try await ready(tab)
            precondition(tab.displayedURL == "about:settings")
            return view.forms.views[index] as! NSButton
        }
        let restore = try await control(1)
        precondition(!restore.isEnabled)
        let history = try await control(3)
        precondition(history.state == .on)
        let generation = tab.generation
        history.performClick(nil)
        precondition(tab.generation == generation)
        precondition(!settingsApp.rememberHistory)
        let off = try await control(3)
        precondition(off.state == .off)
        settingsApp.toggleHistory(self)
        let on = try await control(3)
        precondition(on.state == .on)
        try settingsApp.sessions.setEnabled(true)
        settingsApp.refreshSettings()
        let enabled = try await control(1)
        precondition(enabled.isEnabled)
        enabled.performClick(nil)
        precondition(settingsApp.sessions.automatic)
        let blocking = try await control(8)
        precondition(blocking.state == .on)
        blocking.performClick(nil)
        precondition(defaults.bool(forKey: "DisableDomainBlocking"))
        let disabled = try await control(8)
        precondition(disabled.state == .off)
        disabled.performClick(nil)
        precondition(!settingsApp.disableDomainBlocking)
        _ = try await ready(tab)
        let fonts = try await control(13)
        precondition(fonts.state == .off)
        fonts.performClick(nil)
        precondition(defaults.bool(forKey: "TrustedFontsOnly"))
        tab.reload(self)
        let trusted = try await control(13)
        precondition(trusted.state == .on)
        trusted.performClick(nil)
        precondition(!settingsApp.trustedFontsOnly)
        let crossSite = try await control(14)
        precondition(crossSite.state == .on)
        crossSite.performClick(nil)
        precondition(defaults.bool(forKey: "DisableCrossSiteBlocking"))
        tab.reload(self)
        let unrestricted = try await control(14)
        precondition(unrestricted.state == .off)
        unrestricted.performClick(nil)
        precondition(!settingsApp.disableCrossSiteBlocking)
        let settingsView = try await ready(tab)
        let agent = settingsView.forms.views[15] as! NSTextField
        let apply = try await control(16)
        let trace = try await control(18)
        precondition(agent.stringValue.isEmpty && trace.state == .off)
        agent.stringValue = "  Example/1.0  "
        apply.performClick(nil)
        precondition(defaults.string(forKey: "UserAgentOverride") == "Example/1.0")
        for bad in ["Invalid☃", String(repeating: "a", count: 1025)] {
            agent.stringValue = bad
            apply.performClick(nil)
            precondition(settingsApp.userAgentOverride == "Example/1.0")
        }
        func editor(_ page: PageView, _ index: Int) -> NSTextView {
            (page.forms.views[index] as! NSScrollView).documentView as! NSTextView
        }
        let deny = editor(settingsView, 9)
        let hosts = editor(settingsView, 10)
        let applyRules = try await control(11)
        precondition(hosts.string.contains("ct.captcha-delivery.com") && deny.string.contains("facebook.com/tr"))
        hosts.string = "Verify.Example.org\nverify.example.org"
        deny.string = "Tracker.Example.org/*/Test.js"
        applyRules.performClick(nil)
        precondition(settingsApp.challengeHosts == ["verify.example.org"])
        precondition(settingsApp.denyRules == ["tracker.example.org/*/Test.js"])
        hosts.string = "*.example.org"
        deny.string = ""
        applyRules.performClick(nil)
        precondition(settingsApp.challengeHosts == ["verify.example.org"] && settingsApp.denyRules != [])
        hosts.string = ""
        applyRules.performClick(nil)
        precondition(settingsApp.challengeHosts == [] && settingsApp.denyRules == [])
        trace.performClick(nil)
        precondition(defaults.bool(forKey: "TraceAPIs"))
        tab.reload(self)
        let reloaded = try await ready(tab)
        precondition((reloaded.forms.views[15] as! NSTextField).stringValue == "Example/1.0")
        let tracing = try await control(18)
        precondition(tracing.state == .on)
        tracing.performClick(nil)
        let resetAgent = try await control(17)
        resetAgent.performClick(nil)
        precondition(settingsApp.userAgentOverride == nil && !settingsApp.traceAPIs)
        precondition(peer.queries == 0)
        precondition(editor(reloaded, 9).string.isEmpty && editor(reloaded, 10).string.isEmpty)
        let resetRules = try await control(12)
        resetRules.performClick(nil)
        let restored = try await ready(tab)
        precondition(settingsApp.challengeHosts == nil && settingsApp.denyRules == nil)
        precondition(editor(restored, 10).string.contains("ct.captcha-delivery.com"))
        precondition(editor(restored, 9).string.contains("facebook.com/tr"))
        let global = editor(restored, 23)
        precondition(global.string.isEmpty)
        let links = try await control(22)
        links.performClick(nil)
        precondition(global.string.contains("underline !important"))
        let saveGlobal = try await control(24)
        saveGlobal.performClick(nil)
        precondition(settingsApp.webStyles[""] == global.string)
        let siteTab = try await control(20)
        siteTab.performClick(nil)
        let siteView = try await ready(tab)
        let example = try await control(23)
        example.performClick(nil)
        let siteCSS = editor(siteView, 24).string
        precondition(siteCSS.contains("#tads"))
        let address = siteView.forms.views[22] as! NSTextField
        precondition(address.stringValue == "www.google.com/search")
        address.stringValue = "https://WWW.Google.com/search?q=example#section"
        let saveSite = try await control(25)
        saveSite.performClick(nil)
        let stored = try await ready(tab)
        precondition(settingsApp.webStyles["www.google.com/search"] == siteCSS)
        precondition(editor(stored, 27).string == siteCSS)
        let removeSite = try await control(29)
        removeSite.performClick(nil)
        let empty = try await ready(tab)
        precondition(editor(empty, 24).string.isEmpty)
        let markdown = try await control(21)
        precondition(settingsApp.webStyles == ["": global.string])
        markdown.performClick(nil)
        let markdownView = try await ready(tab)
        let stylesheet = editor(markdownView, 22)
        let originalCSS = stylesheet.string
        precondition(originalCSS.contains("max-width: 720px"))
        stylesheet.string = "body { font-size: 23px }"
        let saveCSS = try await control(23)
        saveCSS.performClick(nil)
        let savedCSS = stylesheet.string
        precondition(defaults.string(forKey: "ReaderCSS") == savedCSS)
        stylesheet.string = String(repeating: "x", count: 1 << 20)
        saveCSS.performClick(nil)
        precondition(settingsApp.readerCSS == savedCSS)
        tab.reload(self)
        let savedView = try await ready(tab)
        precondition(editor(savedView, 22).string == savedCSS)
        let resetCSS = try await control(24)
        resetCSS.performClick(nil)
        let defaultView = try await ready(tab)
        precondition(settingsApp.readerCSS == nil && editor(defaultView, 22).string == originalCSS)
        precondition(settingsApp.webStyles == ["": global.string])
        let manage = try await control(5)
        manage.performClick(nil)
        try await waitFor { tab.displayedSettings?.cookies?.rows.count == 2 }
        let view = try await ready(tab)
        precondition(tab.displayedSettings?.cookies?.rows.first?.site == "memory.invalid")
        precondition(peer.queries == 1)
        let search = view.forms.views[3] as! NSTextField
        search.stringValue = "LOGIN"
        (view.forms.views[4] as! NSButton).performClick(nil)
        let removeSaved = try await control(7)
        precondition(tab.displayedSettings?.cookies?.rows.map(\.name) == ["login"] && peer.queries == 1)
        removeSaved.performClick(nil)
        try await waitFor { tab.displayedSettings?.cookies?.rows.isEmpty == true }
        precondition(store.snapshot(since: nil).records == [] && peer.items == [memory])
        let reset = try await control(5)
        reset.performClick(nil)
        let removeSession = try await control(7)
        removeSession.performClick(nil)
        try await waitFor { peer.items.isEmpty && tab.displayedSettings?.cookies?.rows.isEmpty == true }
        store.apply([saved], epoch: initial.epoch)
        peer.items = (0..<20).map { n in
            CookieInfo(origin: memory.origin, name: "temporary-\(n)", domain: "", path: "/account",
                       httpOnly: true, strict: false)
        }
        let refresh = try await control(6)
        refresh.performClick(nil)
        try await waitFor { tab.displayedSettings?.cookies?.rows.count == 20 }
        let next = try await control(8)
        precondition(next.isEnabled)
        let queries = peer.queries
        next.performClick(nil)
        let previous = try await control(7)
        precondition(previous.isEnabled && tab.displayedSettings?.cookies?.rows.count == 1)
        precondition(peer.queries == queries)
        let allow = try await control(1)
        allow.performClick(nil)
        try await waitFor { peer.items.isEmpty && tab.displayedSettings?.cookies?.allowed == false }
        precondition(!settingsApp.allowCookies && store.snapshot(since: nil).records == [])
        settingsApp.toggleCookies(self)
        let back = try await control(0)
        back.performClick(nil)
        _ = try await ready(tab)
        precondition(tab.cookieList == nil && tab.displayedSettings?.cookies == nil)
        browser.submitAddress("!cookies")
        let cookiesTab = settingsApp.browsers.last!
        defer { cookiesTab.window.close() }
        try await ready(cookiesTab)
        precondition(cookiesTab !== tab && cookiesTab.displayedURL == "about:settings")
        precondition(cookiesTab.displayedSettings?.cookies != nil)
        tab.openAddress("about:welcome")
        _ = try await ready(tab)
        tab.applySetting("rememberHistory", button: off)
        precondition(settingsApp.rememberHistory && settingsApp.history.entries.isEmpty)

        let helper = ProcessEngine(executable: executable)
        defer { helper.close() }
        let query = Request(type: "sessionCookies", url: "", width: 0, scale: 1)
        _ = try await helper.load(query)
        precondition(helper.processID == nil)
        _ = try await helper.load(Request(native: true, cookies: true, initial: true,
            generation: 1, type: "layout", url: "about:welcome", width: 540, scale: 1))
        guard case .sessionCookies(let entries) = try await helper.load(query) else { fatalError() }
        precondition(entries.isEmpty)
    }
}
