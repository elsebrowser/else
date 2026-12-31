import AppKit

// Paint columns serially so a stalled second tile exposes any partial swap.
@MainActor
private final class NavigationPeer: Engine {
    let processID: pid_t? = nil
    nonisolated func stopLoading() {}
    nonisolated func close() {}
    var pause = false
    var pauseLayout = false
    var sendProgress: LoadProgress?
    var delayed: CheckedContinuation<Void, Never>?
    var target = 0
    var formats: [String]?
    var lastNavigation: Request?
    var redirect: String?
    var fail = false

    func load(_ request: Request, progress: LoadProgress?) async throws -> Page {
        func frame(_ fields: String) throws -> Frame {
            let json = """
            {"url":"","title":"","back":false,"forward":false,"documentHeight":2048,
             "top":0,"target":\(target),"scale":\(request.scale),\(fields)}
            """
            return try JSONDecoder().decode(Frame.self, from: Data(json.utf8))
        }
        if request.type == "imagePixels" {
            precondition(request.pointer?.page == Run.Point(X: 10, Y: 10))
            precondition(request.layoutID == Int64(request.generation))
            return .rgba(Data([255, 0, 0, 255, 0, 0, 0, 0]), try frame("""
                "type":"imagePixels","width":2,"height":1,"bytes":8
                """))
        }
        if let tile = request.tile {
            if pause && tile.column == 1 {
                pause = false
                await withCheckedContinuation { delayed = $0 }
            }
            func box(_ rect: Run.Box) -> String {
                """
                {"Min":{"X":\(rect.Min.X),"Y":\(rect.Min.Y)},"Max":{"X":\(rect.Max.X),"Y":\(rect.Max.Y)}}
                """
            }
            let w = tile.pixels.Max.X - tile.pixels.Min.X
            let h = tile.pixels.Max.Y - tile.pixels.Min.Y
            let pixels = Data(repeating: 255, count: w * h * 4)
            return .rgba(pixels, try frame("""
                "type":"tile","layoutID":\(tile.layoutID),"width":\(w),"height":\(h),"bytes":\(pixels.count),
                "tile":{"column":\(tile.column),"row":\(tile.row),"tileSize":512,"opaque":true,
                "css":\(box(tile.css)),"pixels":\(box(tile.pixels))}
                """))
        }
        guard request.type == "layout" else { throw StaleLayout() }
        if request.initial { lastNavigation = request }
        if pauseLayout {
            pauseLayout = false
            sendProgress = progress
            await withCheckedContinuation { delayed = $0 }
        }
        if fail { throw CocoaError(.fileReadCorruptFile) }
        var header = try frame("""
            "type":"layout","layoutID":\(request.generation),"zoom":1,"width":\(request.pixelWidth),
            "height":\(2048 * request.scale),"documentWidth":\(request.width),
            "background":[255,255,255,255],"grid":{"columns":\((request.width + 511) / 512),"rows":4,"tileSize":512}
            """)
        header.formats = formats
        header.selectedFormat = request.format ?? request.preferredFormat
        header.preferredFormat = header.selectedFormat == "HTML" ? nil : header.selectedFormat
        header.url = redirect ?? request.url
        let site = DomainSettings.domain(for: header.url).flatMap { request.javaScriptSites?[$0] }
        header.javaScriptDisabled = site.map { !$0 } ?? (request.disableJavaScript == true)
        return .layout(header, try TileLayout(header, request: request, session: 1))
    }
}

extension Smoke {
    static func checkLiveInspectors() async throws {
        let peer = NavigationPeer()
        let browser = Browser(engine: peer, tiled: true)
        defer { browser.window.close() }
        browser.window.setContentSize(CGSize(width: 680, height: 700))
        browser.toggleDeveloperPanel(self)
        let panel = browser.panel!
        panel.sampleWhileVisible(true)
        defer { panel.sampleWhileVisible(false) }
        let header = panel.subviews.compactMap { $0 as? NSStackView }.first!
        let tabs = header.arrangedSubviews.compactMap { $0 as? NSSegmentedControl }.first!
        func select(_ title: String) {
            tabs.selectedSegment = (0..<tabs.segmentCount).first { tabs.label(forSegment: $0) == title }!
            tabs.sendAction(tabs.action, to: tabs.target)
        }
        func waitFor(_ ready: () -> Bool) async throws {
            let deadline = SuspendingClock.now + .seconds(3)
            while !ready() && SuspendingClock.now < deadline { try await Task.sleep(for: .milliseconds(10)) }
            precondition(ready())
        }
        peer.pauseLayout = true
        browser.openAddress("https://example.invalid/one")
        try await waitFor { peer.delayed != nil }
        let send = peer.sendProgress!
        // The first message arrives before the user selects either panel.
        send(.consoleLine(SourceView(text: "early\n", spans: [])))
        select("Network")
        let panes = panel.subviews.flatMap { $0.subviews }.compactMap { $0 as? NSScrollView }
        let table = panes.compactMap { $0.documentView as? NSTableView }.first!
        let text = panes.compactMap { $0.documentView as? NSTextView }.first!
        precondition(table.numberOfRows == 0)
        send(.exchange(Exchange(url: "https://example.invalid/one", kind: "Document", error: "",
                                status: 200, bytes: 12, start: 0, duration: 1)))
        try await waitFor { table.numberOfRows == 1 }
        select("Console")
        precondition(text.string == "early\n")
        send(.consoleLine(SourceView(text: "later\n", spans: [])))
        try await waitFor { text.string == "early\nlater\n" }
        select("Network")
        precondition(table.numberOfRows == 1 && browser.loading)
        browser.openAddress("https://example.invalid/two")
        send(.consoleLine(SourceView(text: "stale", spans: [])))
        precondition(table.numberOfRows == 0 && browser.loadingConsole.isEmpty)
        select("Performance")
        peer.delayed!.resume()
        try await ready(browser)
    }

    static func checkTabUnloading() async throws {
        let id = UUID().uuidString
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(id)
        let defaults = UserDefaults(suiteName: id)!
        defaults.set(true, forKey: "DisableHistory")
        let app = Application(directory: directory, defaults: defaults) { NavigationPeer() }
        defer {
            for tab in app.browsers { tab.window.close() }
            defaults.removePersistentDomain(forName: id)
            try? FileManager.default.removeItem(at: directory)
        }
        let url = "https://example.invalid/page?q=search#chapter"
        for i in 0..<12 {
            let tab = app.makeBrowser()
            tab.window.setContentSize(CGSize(width: 520, height: 360))
            tab.window.contentView!.layoutSubtreeIfNeeded()
            tab.openAddress(url)
            try await ready(tab)
            if i != 11 { tab.setInactive(true) }
        }
        let tabs = app.browsers
        // The visible tab contributes to the total but cannot be a victim.
        // At the boundary nothing is discarded. One byte over evicts only
        // the oldest hidden page, even if it was used less than an hour ago.
        app.layoutBudget = 100
        tabs[0].layoutBytes = 30
        tabs[1].layoutBytes = 20
        tabs[11].layoutBytes = 50
        app.enforceLayoutBudget()
        precondition(tabs.allSatisfy { $0.deferredTab == nil })
        tabs[11].layoutBytes += 1
        tabs[0].loading = true
        tabs[1].loading = true
        app.enforceLayoutBudget()
        precondition(tabs.allSatisfy { $0.deferredTab == nil })
        tabs[0].loading = false
        tabs[1].loading = false
        app.enforceLayoutBudget()
        precondition(tabs[0].deferredTab?.address == url && tabs[0].layoutBytes == 0)
        precondition(tabs.dropFirst().allSatisfy { $0.deferredTab == nil })
        tabs[0].setInactive(false)
        tabs[0].activateSessionTab()
        try await ready(tabs[0])
        precondition((tabs[0].engine as? NavigationPeer)?.lastNavigation?.action == "reload")
        app.layoutBudget = 0
        tabs[0].setInactive(true)
        app.unloadTabs()
        precondition(tabs.allSatisfy { $0.deferredTab == nil })
        let later = ContinuousClock.now.advanced(by: .seconds(3601))
        app.unloadTabs(now: later)
        app.unloadTabs(now: later)
        precondition(tabs[1...2].allSatisfy { $0.deferredTab?.address == url && $0.scroll.documentView == nil })
        precondition(tabs[0].deferredTab == nil && tabs.dropFirst(3).allSatisfy { $0.deferredTab == nil })
        app.unloadTabs(pressure: .warning)
        precondition(tabs.filter { $0.deferredTab != nil }.count == 5)
        app.unloadTabs(pressure: .critical)
        precondition(tabs[11].deferredTab == nil && tabs.dropLast().allSatisfy { $0.deferredTab != nil })
        let pending = app.makeBrowser()
        pending.window.contentView!.layoutSubtreeIfNeeded()
        pending.openAddress(url)
        pending.setInactive(true)
        app.unloadTabs(pressure: .critical)
        precondition(pending.deferredTab?.address == url && pending.latest == nil)
        let first = tabs[0]
        first.setInactive(false)
        first.activateSessionTab()
        try await ready(first)
        precondition(first.deferredTab == nil && first.displayedURL == url && first.generation > 1)
    }

    static func checkCommandClick() async throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        let app = Application(directory: directory) { NavigationPeer() }
        defer {
            for tab in app.browsers { tab.window.close() }
            try? FileManager.default.removeItem(at: directory)
        }
        let parent = app.makeBrowser()
        parent.openAddress("https://example.invalid/")
        let view = try await ready(parent)
        let bounds = Run.Box(Min: .init(X: 0, Y: 0), Max: .init(X: 100, Y: 30))
        view.links = [Run(Bounds: bounds, Text: "https://example.invalid/help", group: 1, ends: nil)]
        func commandClick(_ type: NSEvent.EventType) -> NSEvent {
            NSEvent.mouseEvent(
                with: type, location: view.convert(NSPoint(x: 10, y: 10), to: nil),
                modifierFlags: .command, timestamp: 0, windowNumber: parent.window.windowNumber,
                context: nil, eventNumber: 0, clickCount: 1, pressure: 1)!
        }
        view.imageRegions = [bounds]
        let menu = view.menu(for: commandClick(.rightMouseDown))!
        precondition(menu.item(withTitle: "Copy Image") != nil)
        precondition(menu.item(withTitle: "Copy Link Address") != nil)
        let downloads = Download.directory
        try FileManager.default.createDirectory(at: downloads, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: downloads) }
        let file = downloads.appendingPathComponent("Image.png")
        menu.performActionForItem(at: menu.indexOfItem(withTitle: "Save Image to Downloads"))
        for _ in 0..<200 where !FileManager.default.fileExists(atPath: file.path) {
            try await Task.sleep(for: .milliseconds(10))
        }
        let bitmap = NSBitmapImageRep(data: try Data(contentsOf: file))
        precondition(bitmap?.pixelsWide == 2 && bitmap?.pixelsHigh == 1)
        precondition(bitmap?.colorAt(x: 1, y: 0)?.alphaComponent == 0)
        let generation = parent.generation
        view.mouseDown(with: commandClick(.leftMouseDown))
        view.mouseUp(with: commandClick(.leftMouseUp))
        precondition(app.browsers.count == 2)
        let linked = app.browsers.last!
        precondition(linked.action == "follow" && linked.currentURL == "https://example.invalid/help")
        precondition(linked.window.tabGroup?.selectedWindow === parent.window)
        precondition(parent.generation == generation)
        try await ready(linked)
        precondition(linked.displayedURL == "https://example.invalid/help")
    }

    static func checkOpenTabs() async throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        let suite = UUID().uuidString
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let app = Application(directory: directory, defaults: defaults) { NavigationPeer() }
        let previous = NSApp.mainMenu
        let windows = NSApp.windowsMenu
        let help = NSApp.helpMenu
        app.installMenus()
        precondition(NSApp.helpMenu?.item(withTitle: "Report a Bug…")?.action == #selector(Browser.reportBug))
        defer {
            for tab in app.browsers { tab.window.close() }
            NSApp.mainMenu = previous
            NSApp.windowsMenu = windows
            NSApp.helpMenu = help
            try? FileManager.default.removeItem(at: directory)
        }
        let browser = app.makeBrowser()
        let other = app.makeBrowser()
        other.window.title = "Documentation"
        other.currentURL = "https://example.invalid/guide"
        let hidden = Browser(engine: NavigationPeer(), isPrivate: true)
        hidden.owner = app
        app.browsers.append(hidden)
        hidden.currentURL = "https://private.invalid/"
        precondition(!app.cookieOptOut)
        app.cookieOptOut = true
        for tab in [other, hidden] {
            tab.displayed = tab.generation
            tab.displayedURL = tab.currentURL
            tab.cookieOutcome = "rejected"
            let menu = NSMenu()
            tab.addCookieMenu(to: menu)
            precondition(menu.items.first?.title == "Optional cookies rejected")
            if tab.isPrivate { tab.showCookieNotice(menu.items.last!) }
        }
        precondition(hidden.cookiePause == "private.invalid" && other.cookiePause == nil)
        app.cookieOptOut = false
        app.commands.forEach { $0.target = browser }
        let event = NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [.command, .shift],
            timestamp: 0, windowNumber: browser.window.windowNumber, context: nil,
            characters: "T", charactersIgnoringModifiers: "T", isARepeat: false, keyCode: 17)!
        precondition(NSApp.mainMenu!.performKeyEquivalent(with: event))
        let list = browser.commandPanel!.body as! CommandList
        precondition(list.rows.count == 2 && list.rows[0].group != list.rows[1].group)
        let duplicate = app.makeBrowser()
        duplicate.currentURL = other.currentURL
        precondition(list.rows.count == 3)
        list.search.stringValue = "GUIDE"
        list.refresh()
        precondition(list.rows.count == 2 && list.selection?.tab === other)
        let editor = NSTextView()
        precondition(list.control(list.search, textView: editor, doCommandBy: #selector(NSResponder.moveDown(_:))))
        precondition(list.selection?.tab === duplicate)
        list.closeSelected()
        precondition(duplicate.motion.closed && !other.motion.closed && list.rows.count == 1)
        let row = list.table.view(atColumn: 0, row: 0, makeIfNecessary: true) as! NSStackView
        precondition(row.arrangedSubviews.last is NSButton)
        precondition(!hidden.runCommand("about:tabs"))
        hidden.submitAddress("else:tabs")
        let privateList = hidden.commandPanel!.body as! CommandList
        precondition(privateList.rows.count == 1 && privateList.selection?.tab === hidden)
        browser.submitAddress("!tabs docu")
        let filtered = browser.commandPanel!.body as! CommandList
        precondition(filtered.rows.count == 1 && filtered.selection?.tab === other)
        precondition(filtered.control(filtered.search, textView: editor, doCommandBy: #selector(NSResponder.insertNewline(_:))))
        precondition(other.window.isVisible && browser.currentURL == "else:welcome" && browser.generation == 0)
        other.submitAddress("!help")
        let manual = app.browsers.last!
        try await ready(manual)
        precondition(manual !== other && manual.displayedURL == "else:help")
        let menu = NSApp.helpMenu!
        for (title, address) in [("Else Help", "else:help"), ("Keyboard Shortcuts", "else:help/shortcuts"),
                                 ("Commands", "else:commands"), ("Browser Compatibility", "else:help/compatibility")] {
            let previous = app.browsers.count
            menu.performActionForItem(at: menu.indexOfItem(withTitle: title))
            let topic = app.browsers.last!
            try await ready(topic)
            precondition(app.browsers.count == previous + 1 && topic.displayedURL == address && isBundledPage(address))
        }
        let privacy = NSApp.mainMenu!.item(withTitle: "Privacy")!.submenu!
        privacy.performActionForItem(at: privacy.indexOfItem(withTitle: "Privacy Policy"))
        let policy = app.browsers.last!
        try await ready(policy)
        precondition(policy !== manual && policy.displayedURL == "else:privacy" && isBundledPage(policy.displayedURL))
        precondition(other.currentURL == "https://example.invalid/guide")
    }

    static func checkFormatShortcuts() async throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        let peer = NavigationPeer()
        let app = Application(directory: directory) { peer }
        let previous = NSApp.mainMenu
        let windows = NSApp.windowsMenu
        app.installMenus()
        let browser = Browser(engine: peer, tiled: true)
        defer {
            browser.window.close()
            NSApp.mainMenu = previous
            NSApp.windowsMenu = windows
            try? FileManager.default.removeItem(at: directory)
        }
        browser.window.setContentSize(CGSize(width: 680, height: 350))
        browser.window.contentView!.layoutSubtreeIfNeeded()
        app.commands.forEach { $0.target = browser }
        func press(_ key: String, _ code: UInt16) -> Bool {
            let event = NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [.command],
                timestamp: 0, windowNumber: browser.window.windowNumber, context: nil,
                characters: key, charactersIgnoringModifiers: key, isARepeat: false, keyCode: code)!
            return NSApp.mainMenu!.performKeyEquivalent(with: event)
        }
        let address = "https://example.invalid/article"
        peer.formats = ["HTML", "MD", "TXT"]
        browser.openAddress(address)
        try await ready(browser)
        for (key, code, format) in [("2", UInt16(19), "MD"), ("3", 20, "TXT"), ("1", 18, "HTML")] {
            precondition(press(key, code))
            try await ready(browser)
            precondition(browser.format == format && browser.displayedURL == address)
            let preferred: String? = format == "HTML" ? nil : format
            browser.follow(address + "/next")
            try await ready(browser)
            precondition(peer.lastNavigation?.format == nil && peer.lastNavigation?.preferredFormat == preferred)
            precondition(browser.format == preferred)
            browser.reload(self)
            try await ready(browser)
            precondition(browser.format == preferred)
            browser.openAddress(address)
            try await ready(browser)
            precondition(browser.format == preferred)
        }
        let generation = browser.generation
        browser.updateFormats(["MD", "TXT"])
        _ = press("1", 18)
        browser.setFormatsEnabled(false)
        _ = press("3", 20)
        precondition(browser.generation == generation)
    }

    static func checkNavigationSwap() async throws {
        try await checkTabUnloading()
        try await checkOpenTabs()
        try await checkSiteScripts()
        try await checkCommandClick()
        try await checkFormatShortcuts()
        try await checkLiveInspectors()
        let peer = NavigationPeer()
        let browser = Browser(engine: peer, tiled: true)
        defer { browser.window.close() }
        browser.window.setContentSize(CGSize(width: 680, height: 350))
        browser.window.contentView!.layoutSubtreeIfNeeded()
        let origin = "https://news.example.invalid"
        browser.openAddress(origin + "/news")
        let view = try await ready(browser)
        view.scroll(CGPoint(x: 0, y: 1050))
        try await ready(browser)
        let old = view.tiles!
        let point = NSPoint(x: browser.scroll.frame.midX, y: browser.scroll.frame.midY)
        func stall(_ path: String) async throws -> CheckedContinuation<Void, Never> {
            peer.pause = true
            peer.delayed = nil
            browser.follow(origin + path)
            let deadline = SuspendingClock.now + .seconds(3)
            while peer.delayed == nil && SuspendingClock.now < deadline {
                try await Task.sleep(for: .milliseconds(5))
            }
            guard let delayed = peer.delayed else { fatalError("No second tile") }
            CATransaction.flush()
            return delayed
        }
        let obsolete = try await stall("/item")
        precondition(!view.isHidden && view.tiles === old && old.missing == nil)
        precondition(view.visibleRect.minY == 1050 && browser.scroll.hitTest(point) == nil)
        precondition(browser.loadBar.active && browser.window.firstResponder !== view)
        peer.target = 550
        let current = try await stall("/comments")
        obsolete.resume()
        precondition(view.tiles === old && browser.displayedURL == origin + "/news")
        precondition(browser.address.stringValue == origin + "/comments")
        current.resume()
        try await ready(browser)
        precondition(view.tiles !== old && old.superview == nil && !view.isHidden)
        precondition(view.visibleRect.minY == 550 && browser.displayedURL == origin + "/comments")
        precondition(browser.scroll.hitTest(point) != nil && !browser.loadBar.active)
        precondition(browser.metrics.navigation != nil)
        let fade = Browser.navigationTransition()
        precondition(Browser.reducedMotion ? fade == nil : fade?.type == .fade && fade?.duration == 0.08)

        browser.follow(origin + "/more")
        precondition(browser.address.stringValue == origin + "/more")
        browser.stop(self)
        try await ready(browser)
        precondition(!view.isHidden && browser.scroll.hitTest(point) != nil)
        precondition(browser.displayedURL == origin + "/comments")
        precondition(browser.address.stringValue == browser.displayedURL)
        // Stop after the layout reply must not reactivate the previous document.
        peer.target = 0
        let committed = try await stall("/newest")
        browser.stop(self)
        committed.resume()
        try await ready(browser)
        precondition(browser.displayedURL == origin + "/newest" && view.visibleRect.minY == 0)
        precondition(!view.isHidden && !browser.loadBar.active && browser.scroll.hitTest(point) != nil)

        let editing = try await stall("/editing")
        browser.address.stringValue = "unfinished"
        editing.resume()
        try await ready(browser)
        precondition(browser.address.stringValue == "unfinished")

        peer.redirect = "https://other.invalid/"
        let redirected = try await stall("/redirect")
        precondition(browser.displayedURL == origin + "/editing" && view.tiles?.missing == nil)
        precondition(browser.address.stringValue == origin + "/redirect")
        redirected.resume()
        try await ready(browser)
        precondition(browser.displayedURL == peer.redirect && browser.address.stringValue == peer.redirect)
        peer.redirect = nil
        browser.openAddress("https://other.invalid:444/")
        precondition(view.isHidden && browser.scroll.holdingPage)
        precondition(browser.address.stringValue == "https://other.invalid:444/")
        try await ready(browser)
        precondition(browser.address.stringValue == "https://other.invalid:444/")
        peer.fail = true
        browser.follow("https://other.invalid/missing")
        precondition(view.isHidden && browser.scroll.holdingPage)
        precondition(browser.address.stringValue == "https://other.invalid/missing")
        let deadline = SuspendingClock.now + .seconds(3)
        while browser.loading && SuspendingClock.now < deadline {
            try await Task.sleep(for: .milliseconds(5))
        }
        precondition(!browser.scroll.holdingPage && browser.scroll.documentView === browser.page)
        precondition(browser.address.stringValue == "https://other.invalid/missing")
    }
}

extension Smoke {
    static func checkSiteScripts() async throws {
        let suite = UUID().uuidString
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(suite)
        let defaults = UserDefaults(suiteName: suite)!
        let peer = NavigationPeer()
        peer.formats = ["HTML", "MD"]
        let app = Application(directory: directory, defaults: defaults) { peer }
        let previous = NSApp.mainMenu, windows = NSApp.windowsMenu, help = NSApp.helpMenu
        app.installMenus()
        defer {
            for tab in app.browsers { tab.window.close() }
            NSApp.mainMenu = previous
            NSApp.windowsMenu = windows
            NSApp.helpMenu = help
            defaults.removePersistentDomain(forName: suite)
            try? FileManager.default.removeItem(at: directory)
        }
        let tab = app.makeBrowser()
        app.commands.forEach { $0.target = tab }
        let site = "example.invalid"
        let address = "https://" + site + "/article"
        if Application.javaScriptLocked {
            app[domain: site].javaScript = true
            tab.temporaryScriptHost = site
            tab.openAddress(address)
            try await ready(tab)
            precondition(peer.lastNavigation?.javaScriptSites == nil && peer.lastNavigation?.disableJavaScript == true)
            precondition(tab.displayedJavaScriptDisabled && !tab.controls.bar.scripts.isEnabled)
            let generation = tab.generation
            tab.toggleSiteScripts(self)
            tab.toggleTemporaryScripts(self)
            precondition(tab.generation == generation && app.savedJavaScript == [site: true])
            return
        }
        tab.openAddress(address)
        try await ready(tab)
        func press(temporary: Bool = false) async throws {
            let key = temporary ? "J" : "j"
            let event = NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: temporary ? [.command, .shift] : [.command],
                timestamp: 0, windowNumber: tab.window.windowNumber, context: nil,
                characters: key, charactersIgnoringModifiers: key, isARepeat: false, keyCode: 38)!
            precondition(NSApp.mainMenu!.performKeyEquivalent(with: event))
            try await ready(tab)
        }
        let button = tab.controls.bar.scripts
        precondition(app.allowJavaScript && !button.isHidden && button.isEnabled)
        try await press()
        precondition(app.allowJavaScript && app.savedJavaScript == [site: false] && tab.displayedJavaScriptDisabled, "sites=\(app.savedJavaScript), disabled=\(tab.displayedJavaScriptDisabled)")
        button.performClick(nil)
        try await ready(tab)
        precondition(app.savedJavaScript.isEmpty && !tab.displayedJavaScriptDisabled)
        defaults.set(true, forKey: "DisableJavaScript")
        tab.reload(self)
        try await ready(tab)
        try await press(temporary: true)
        precondition(tab.temporaryScriptHost == site && app.savedJavaScript.isEmpty && !tab.displayedJavaScriptDisabled)
        tab.follow(address + "/next")
        try await ready(tab)
        precondition(!tab.displayedJavaScriptDisabled && tab.temporaryScriptHost == site)
        try await press(temporary: true)
        precondition(tab.temporaryScriptHost == nil && tab.displayedJavaScriptDisabled)
        try await press(temporary: true)
        tab.follow("https://sub.example.invalid/")
        try await ready(tab)
        precondition(tab.displayedJavaScriptDisabled && tab.temporaryScriptHost == nil)
        tab.openAddress(address)
        try await ready(tab)
        try await press()
        precondition(!app.allowJavaScript && app.savedJavaScript == [site: true] && !tab.displayedJavaScriptDisabled)
        let hidden = Browser(engine: peer, isPrivate: true, tiled: true)
        hidden.owner = app
        app.browsers.append(hidden)
        hidden.openAddress(address)
        try await ready(hidden)
        precondition(!hidden.displayedJavaScriptDisabled)
        hidden.toggleSiteScripts(self)
        try await ready(hidden)
        precondition(hidden.displayedJavaScriptDisabled && app.privateJavaScript == [site: false] && app.savedJavaScript == [site: true])
        hidden.window.close()
        precondition(app.privateJavaScript.isEmpty)
        let reopened = Application(directory: directory, defaults: UserDefaults(suiteName: suite)!) { peer }
        precondition(reopened.savedJavaScript == [site: true])
        app[domain: site].zoom = 125
        tab.displayedURL = "else:settings"
        tab.elsePages.settingsSection = "security"
        tab.elsePages.displayedSettings = tab.pageSettings
        tab.applySetting("removeScriptSite-" + site, button: NSButton())
        precondition(app.savedJavaScript.isEmpty && app[domain: site].zoom == 125)
        app.clearDomainSettings()
    }
}
