import AppKit

extension Smoke {
    static func checkSessionStore() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        let store = SessionStore(directory: dir)
        precondition(store.previous == nil && store.readError == nil)
        let file = dir.appendingPathComponent("Session.json")
        let url = "https://example.invalid/article"
        for bad in ["file:///tmp", "about:blank", "https://user:pass@example.invalid/",
                    "https://127.1", "https://localhost.",
                    "http://127.0.0.1/", "https://192.168.1.10", "https://[::1]", "https://[::ffff:127.0.0.1]",
                    "https://[fe80::1]", "https://router.local", "https://intranet", "https://100.64.0.9"] {
            precondition(!SessionTab.eligible(bad), bad)
        }
        precondition(SessionTab.eligible("https://[2606:4700:4700::1111]/"))
        precondition(SessionTab.eligible("https://1.1.1.1/"))
        precondition(SessionTab.eligible("else:about"))
        let tab = SessionTab(address: url, zoom: 125, offset: 640, extent: 1280)
        precondition(tab.position(in: 1280) == 640 && tab.position(in: 300) == 150 && tab.position(in: -8) == 0)
        let window = SessionWindow(frame: CGRect(x: 3000, y: -400, width: 1500, height: 750),
                                   selected: 1, tabs: [tab, tab, SessionTab()])
        let screen = CGRect(x: 0, y: 20, width: 1200, height: 800)
        precondition(screen.contains(window.fitted(to: [screen])))
        let snapshot = SessionSnapshot(state: .clean, active: 1, windows: [window, window])
        for name in "welcome about commands settings favourites rss history help help/tabs help/reading help/library help/feeds help/privacy help/cookies help/commands help/shortcuts".components(separatedBy: " ") {
            let address = "else:" + name
            let old = name == "about" ? "about:else" : "about:" + name
            precondition(addressDestination(old) == address && isBundledPage(address))
        }
        for bad in "else:unknown else:help/unknown else:settings?x else://settings about:blank".components(separatedBy: " ") {
            precondition(!isBundledPage(bad) && !SessionTab.eligible(bad))
        }
        var large = snapshot
        let longTab = SessionTab(address: url + "?q=" + String(repeating: "a", count: 1_200) + "#result")
        large.windows[0].tabs = Array(repeating: longTab, count: 997)
        try store.write(large, wait: true)
        precondition(SessionStore(directory: dir).previous == large)
        var legacy = snapshot
        legacy.windows[0].tabs[0].address = "about:else"
        try JSONEncoder().encode(legacy).write(to: file)
        precondition(SessionStore(directory: dir).previous?.windows[0].tabs[0].address == "else:about")
        try store.write(snapshot, wait: true)
        let saved = try Data(contentsOf: file)
        precondition(SessionStore(directory: dir).previous == snapshot)
        for (item, permission) in [(dir, 0o700), (file, 0o600)] {
            let attrs = try FileManager.default.attributesOfItem(atPath: item.path)
            precondition(attrs[.posixPermissions] as? Int == permission)
        }
        for change in 0..<6 {
            var bad = snapshot
            switch change {
            case 0: bad.active = -1
            case 1: bad.windows[0].selected = 3
            case 2: bad.windows[0].tabs[0].zoom = 0
            case 3: bad.windows[0].tabs[0].address = "https://localhost/private"
            case 4: bad.windows[0].tabs = Array(repeating: tab, count: 998)
            default: bad.windows[0].frame.size.width = -30
            }
            do { try store.write(bad, wait: true); fatalError("Invalid session saved") }
            catch is CocoaError {}
        }
        // A partial temporary write must leave the last published snapshot intact.
        try saved.prefix(14).write(to: dir.appendingPathComponent("partial"))
        precondition(SessionStore(directory: dir).previous == snapshot)
        var newer = snapshot
        newer.version += 1
        for bad in [Data(saved.prefix(20)), try JSONEncoder().encode(newer), Data(count: (16 << 20) + 1)] {
            try bad.write(to: file)
            let unreadable = SessionStore(directory: dir)
            precondition(unreadable.previous == nil && unreadable.readError != nil)
            do { try unreadable.write(snapshot, wait: true); fatalError("Overwrote unreadable session") }
            catch {}
            let unchanged = try Data(contentsOf: file)
            precondition(unchanged == bad)
            try unreadable.clear()
        }
        try store.write(snapshot)
        try store.clear()
        precondition(!SessionStore(directory: dir).hasFile)
    }
}

// Keep loopback access entirely in the test peer. The session file and app
// only see an eligible HTTPS address. Use real layout and paint replies.
@MainActor
private final class SessionPeer: Engine {
    let helper: ProcessEngine
    let origin: String
    nonisolated var processID: pid_t? { helper.processID }
    nonisolated func stopLoading() { helper.stopLoading() }
    nonisolated func close() { helper.close() }

    init(_ executable: URL, origin: String) {
        self.origin = origin
        helper = ProcessEngine(executable: executable)
    }

    func load(_ request: Request, progress: LoadProgress?) async throws -> Page {
        guard request.type == "layout" else { return try await helper.load(request, progress: progress) }
        if request.url == origin + "/submit" {
            guard case .layout(var frame, let layout) = try await helper.load(request, progress: progress) else { fatalError() }
            frame.url = "https://example.invalid/submit"
            return .layout(frame, layout)
        }
        if request.url.hasSuffix("/failed") { throw URLError(.notConnectedToInternet) }
        if request.url.hasSuffix("/slow") {
            try await Task.sleep(for: .milliseconds(100))
            throw URLError(.timedOut)
        }
        guard request.url != "else:welcome" else { return try await helper.load(request, progress: progress) }
        precondition(request.url == "https://example.invalid/article" && request.action == "follow")
        var local = request
        local.action = "load"
        local.url = origin + "/article"
        guard case .layout(var frame, let layout) = try await helper.load(local, progress: progress) else { fatalError() }
        frame.url = request.url
        return .layout(frame, layout)
    }
}

extension Smoke {
    static func checkSessionRestore(_ executable: URL, origin: String) async throws {
        let id = UUID().uuidString
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(id)
        let defaults = UserDefaults(suiteName: id)!
        defer { defaults.removePersistentDomain(forName: id) }
        func application() -> Application {
            Application(directory: dir, defaults: defaults) { SessionPeer(executable, origin: origin) }
        }
        func read() -> SessionSnapshot? { SessionStore(directory: dir.appendingPathComponent("Sessions")).previous }
        let tab = SessionTab(address: "https://example.invalid/article", zoom: 125, offset: 500, extent: 2000)
        let frame = CGRect(x: 40, y: 80, width: 640, height: 480)
        let snapshot = SessionSnapshot(state: .clean, active: 1, windows: [
            SessionWindow(frame: frame, selected: 1, tabs: [tab, tab, SessionTab()]),
            SessionWindow(frame: frame, selected: 0, tabs: [tab, tab]),
        ])
        let seed = application()
        precondition(!seed.sessions.enabled && !seed.sessions.automatic)
        seed[domain: "example.invalid"].zoom = 125
        try seed.sessions.setEnabled(true)
        try seed.sessions.store.write(snapshot, wait: true)
        let app = application()
        let menu = NSMenu(title: "History")
        app.menuNeedsUpdate(menu)
        precondition(menu.items.first?.title.contains("2 windows, 5 tabs") == true)
        precondition(!app.sessions.launch() && app.browsers.isEmpty)
        precondition(app.sessions.reopen(present: false))
        precondition(read()?.state == .restoring && application().sessions.previous?.windows == snapshot.windows)
        precondition(app.browsers.count == 5)
        let tabs = app.browsers
        defer { for tab in tabs { tab.window.close() } }
        let a = try await ready(tabs[1])
        _ = try await ready(tabs[3])
        for i in [0, 2, 4] { precondition(tabs[i].engine.processID == nil && tabs[i].deferredTab != nil) }
        precondition(tabs[1].zoom == 1.25)
        // Selecting a different tab can present a window even on a Mac with no display.
        // The second group keeps its first tab selected and stays offscreen.
        precondition(tabs[3].window.frame.size == frame.size && tabs[3].zoom == 1.25)
        precondition(tabs[3].sizeLabel.stringValue == "640 × 480")
        let expected = (a.bounds.height - a.visibleRect.height) / 4
        precondition(abs(a.visibleRect.minY - expected) < 2, "Bad reading position \(a.visibleRect) vs \(expected)")
        let restored = app.sessions.capture()!
        precondition(restored.active == 1 && restored.windows.map(\.selected) == [1, 0], "\(restored)")
        precondition(restored.windows.map { $0.tabs.count } == [3, 2])
        (a.forms.views[2] as! NSSecureTextField).stringValue = "test-password"
        tabs[3].zoomIn(self)
        try await ready(tabs[3])
        try await ready(tabs[1])
        precondition(tabs[1].displayedZoom == 1.5 && tabs[4].deferredTab?.zoom == 150)
        a.scroll(CGPoint(x: 0, y: 950))
        try await ready(tabs[1])
        try await Task.sleep(for: .milliseconds(600))
        let recovery = read()!
        precondition(recovery.windows[1].frame.size == frame.size && recovery.windows[1].tabs[0].zoom == 150)
        precondition(recovery.state == .running && abs(recovery.windows[0].tabs[1].offset - 950) < 2)
        let json = String(decoding: try JSONEncoder().encode(recovery), as: UTF8.self)
        for secret in ["test-password", "Private title", "127.0.0.1", "password", "cookie"] {
            precondition(!json.contains(secret))
        }
        // Use the helper’s actual loopback action behind the test peer’s HTTPS address.
        let data = Submission(form: 1, fields: [.init(name: "q", value: "sensitive")])
        tabs[1].sendForm(data, to: origin + "/submit")
        try await ready(tabs[1])
        precondition(tabs[1].displayedZoom == 1.5)
        precondition(tabs[1].formNavigation && tabs[1].sessionTab == SessionTab())
        tabs[2].window.tabGroup?.selectedWindow = tabs[2].window
        try await ready(tabs[2])
        precondition(tabs[2].displayedURL == "else:welcome" && tabs[2].address.stringValue == "else:welcome")
        tabs[4].window.tabGroup?.selectedWindow = tabs[4].window
        try await ready(tabs[4])
        precondition(tabs[0].engine.processID == nil)
        let last = tabs[4].sessionTab
        tabs[4].openAddress("https://example.invalid/slow")
        try await Task.sleep(for: .milliseconds(20))
        precondition(tabs[4].loading && tabs[4].sessionTab == last)
        tabs[4].openAddress("https://example.invalid/failed")
        try await Task.sleep(for: .milliseconds(200))
        precondition(tabs[4].displayed == -1 && tabs[4].sessionTab == last)
        app.sessions.finish()
        var updated = tab
        updated.zoom = 150
        precondition(read()?.state == .clean && read()?.windows[0].tabs[0] == updated)
        precondition(read()?.windows.map(\.selected) == [2, 1])
        let stored = try Data(contentsOf: dir.appendingPathComponent("Sessions/Session.json"))
        let text = String(decoding: stored, as: UTF8.self)
        precondition(!text.contains("sensitive") && !text.contains("submit") && !text.contains("test-password"))
        let fresh = application()
        let welcome = fresh.makeBrowser()
        welcome.submit(self)
        try await ready(welcome)
        fresh.sessions.finish()
        precondition(read()?.count == snapshot.count)
        welcome.window.close()
        fresh.sessions.setAutomatic(true)
        let automatic = application()
        precondition(automatic.sessions.launch(present: false))
        let restoredTabs = automatic.browsers
        try await ready(restoredTabs[4])
        precondition(restoredTabs[3].zoom == 1.5 && restoredTabs[4].zoom == 1.5)
        precondition(restoredTabs[1].sessionTab.address == nil && restoredTabs[1].engine.processID == nil)
        try await ready(restoredTabs[2])
        precondition(restoredTabs[2].displayedURL == "else:welcome" && restoredTabs[2].displayedZoom == 1)
        automatic.sessions.finish()
        for tab in restoredTabs { tab.window.close() }
        let cleared = application()
        let open = cleared.makeBrowser()
        try cleared.sessions.forget()
        open.submit(self)
        try await ready(open)
        cleared.sessions.finish()
        precondition(read() == nil && open.displayed == open.generation)
        try cleared.sessions.setEnabled(false)
        open.window.close()
        precondition(!application().sessions.enabled)
    }
}
