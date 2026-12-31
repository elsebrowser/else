import AppKit
import CoreText

@MainActor
private final class AddressPeer: Engine {
    nonisolated let processID: pid_t? = nil
    nonisolated func stopLoading() {}
    nonisolated func close() {}
    var loads: [String] = []
    var exchanges: [Exchange] = []

    func load(_ request: Request, progress: LoadProgress?) async throws -> Page {
        if request.type == "defaultDenyRules" { return .text("tracker.invalid\nexample.invalid/path/*") }
        if request.type == "network" { return .network(exchanges) }
        if request.type == "images" {
            let row = PageImages.Row(address: "https://example.invalid/photo", alt: "A photo",
                                     width: 800, height: 600, pixels: Data(count: 160 * 96 * 4))
            return .images(PageImages(rows: [row], total: 1))
        }
        loads.append(request.url)
        throw URLError(.notConnectedToInternet)
    }
}

extension Smoke {
    static func checkAddressBar() async throws {
        for address in [
            "else:welcome", "https://bad address", "http://localhost:8000", "file:///tmp",
            "example.com", "example.com:8443/docs", "example.com./a?b#c", "café.example",
            "localhost", "localhost:8080", "127.0.0.1:8000", "[::1]:8080", "user@example.org", "~/notes",
        ] {
            precondition(addressDestination(" " + address + " ") == address, address)
        }
        for query in ["golang", "3.14", "999.999.999.999", "example.com reviews", "bad..example", "-bad.example", "C++ & Go #1", "100% café"] {
            let url = addressDestination(query)!
            let parts = URLComponents(string: url)!
            precondition(url.hasPrefix("https://html.duckduckgo.com/html/?q=") && !url.contains("+"), query)
            precondition(parts.queryItems == [URLQueryItem(name: "q", value: query)], query)
        }

        precondition(addressDisplay("https://café.example:8443/a") == "https://xn--caf-dma.example:8443/a")
        precondition(addressDisplay("https://example.org/\u{202E}a") == "https://example.org/%E2%80%AEa")
        precondition(addressDisplay("else:welcome") == "else:welcome")

        // A name too long for the field keeps its end, which says whose it is.
        let font = NSFont.systemFont(ofSize: 13)
        let long = "https://accounts.example." + String(repeating: "a", count: 200) + ".other.invalid/sign-in"
        let fitted = AddressField.fitted(long, width: 400, font: font)
        precondition(fitted.hasPrefix("https://…") && fitted.hasSuffix(".other.invalid/sign-in") && !fitted.contains("accounts"), fitted)
        precondition((fitted.dropLast("/sign-in".count) as NSString).size(withAttributes: [.font: font]).width <= 400)
        for plain in ["https://example.invalid/" + String(repeating: "a", count: 500), "else:welcome", "two words"] {
            precondition(AddressField.fitted(plain, width: 400, font: font) == plain)
        }

        precondition(pageTitle("  A\u{202E}b\n\tc\u{0007}  ") == "Ab c")
        precondition(pageTitle(String(repeating: "long ", count: 500)).count == 200 && pageTitle("\u{2066}") == "")

        let peer = AddressPeer()
        let browser = Browser(engine: peer)
        defer { browser.window.close() }
        let field = browser.address
        let bar = browser.controls.bar
        for font in [field.font!, browser.status.font!] {
            let sample = "https://office.googlelogoligature.invalid/fi"
            let line = CTLineCreateWithAttributedString(NSAttributedString(string: sample, attributes: [.font: font]))
            precondition(CTLineGetGlyphCount(line) == sample.count)
        }
        browser.window.setFrame(CGRect(x: 0, y: 0, width: 1000, height: 600), display: false)
        browser.resizeAddress()
        browser.window.contentView?.layoutSubtreeIfNeeded()
        // A hidden window can leave its toolbar detached.
        if field.window == nil {
            browser.window.contentView!.addSubview(bar)
            bar.frame = CGRect(x: 0, y: 0, width: 400, height: 26)
            bar.layoutSubtreeIfNeeded()
        }
        let width = bar.constraints.first { $0.firstAttribute == .width && $0.secondItem == nil }!
        let compact = width.constant
        precondition(compact == 300 && bar.star.isHidden && bar.lock.isHidden)
        field.stringValue = "https://a.co/"
        precondition(field.toolTip == nil)
        field.stringValue = "https://example.invalid/" + String(repeating: "path/", count: 100)
        precondition(field.toolTip == field.stringValue)
        field.stringValue = long
        precondition(field.toolTip == long && field.stringValue == long)
        browser.focus(self)
        precondition(field.currentEditor()?.string == long && field.toolTip == nil)
        precondition(width.constant > compact && !bar.star.isHidden)
        precondition(browser.window.makeFirstResponder(nil))
        precondition(width.constant == compact && field.toolTip == long)
        precondition(browser.window.makeFirstResponder(field))
        precondition(width.constant > compact && field.toolTip == nil)
        precondition(browser.window.makeFirstResponder(nil))
        precondition(width.constant == compact)
        browser.address.stringValue = "   "
        browser.submit(self)
        precondition(!browser.loading && peer.loads.isEmpty)
        let view = PageView(frame: NSRect(x: 0, y: 0, width: 300, height: 200))
        func run(_ text: String, inert: Bool = false) -> Run {
            Run(Bounds: .init(Min: .init(X: 0, Y: 0), Max: .init(X: 100, Y: 20)),
                Text: text, inert: inert, ends: nil)
        }
        browser.scroll.documentView = view
        let wrapped = Run(Bounds: .init(Min: .init(X: 0, Y: 40), Max: .init(X: 100, Y: 60)), Text: "world", ends: nil)
        let last = Run(Bounds: .init(Min: .init(X: 0, Y: 2000), Max: .init(X: 100, Y: 2020)),
                       Text: "End!", paragraph: true, ends: nil)
        view.text = PageText([run("Hello"), wrapped, run("skip", inert: true), last])
        precondition(view.countableText == "Hello world skip\nEnd!")
        precondition(view.text.forCounting(selection: NSRange(location: 6, length: view.text.string.length - 6)) == "world\nEnd!")
        func submit(_ command: String) {
            field.stringValue = command
            browser.submit(self)
            precondition(field.stringValue == browser.currentURL && !browser.loading && peer.loads.isEmpty)
        }
        submit("!cert")
        precondition((browser.commandPanel?.body as? NSTextField)?.stringValue.contains("No certificate") == true)
        browser.currentURL = "https://example.org/"
        browser.displayedURL = browser.currentURL
        browser.document.certificate = PageCertificate(subject: "example.org", issuer: "Test CA", validFrom: "Yesterday",
                                              validUntil: "Tomorrow", fingerprint: String(repeating: "AB", count: 32))
        browser.displayed = browser.generation
        field.stringValue = browser.currentURL
        precondition(!bar.lock.isHidden && bar.star.isHidden)
        bar.lock.performClick(nil)
        let details = (browser.commandPanel!.body as! NSTextField).stringValue
        precondition(details.contains("Test CA") && details.contains("example.org"))
        browser.focus(self)
        bar.layoutSubtreeIfNeeded()
        precondition(bar.lock.frame.midY == bar.bounds.midY && bar.star.frame.midY == bar.lock.frame.midY)
        precondition(bar.lock.frame.maxX <= field.frame.minX && field.frame.maxX <= bar.star.frame.minX)
        let addressEditor = field.currentEditor() as! NSTextView
        addressEditor.insertText("other.example", replacementRange: NSRange(location: 0, length: addressEditor.string.utf16.count))
        precondition(!bar.lock.isHidden && !bar.lock.isEnabled && !bar.star.isHidden)
        submit("!cert")
        precondition((browser.commandPanel?.body as? NSTextField)?.stringValue == details)
        precondition(!bar.lock.isHidden && bar.star.isHidden)
        browser.generation += 1
        precondition(!bar.lock.isHidden && !bar.lock.isEnabled)
        submit("!cert")
        precondition((browser.commandPanel?.body as? NSTextField)?.stringValue.contains("No certificate") == true)
        browser.displayed = browser.generation
        precondition(!bar.lock.isHidden && bar.lock.isEnabled)
        browser.generation += 1
        browser.currentURL = "else:welcome"
        field.stringValue = browser.currentURL
        precondition(!bar.lock.isHidden && !bar.lock.isEnabled)
        browser.displayedURL = browser.currentURL
        browser.document.certificate = nil
        browser.displayed = browser.generation
        precondition(bar.lock.isHidden)
        browser.generation += 1
        submit("  !COUNT ")
        browser.window.contentView?.layoutSubtreeIfNeeded()
        let result = browser.commandPanel!
        precondition(result.heading.stringValue == "Entire page")
        let stats = result.body as! NSTextField
        precondition(stats.stringValue.hasPrefix("2 paragraphs · 4 words · 17 letters"))
        precondition(result.frame.width > 200 && result.frame.height > 60 && stats.bounds.height > 24)
        browser.status.stringValue = "Hover preview"
        precondition(result.superview != nil)
        precondition(view.find("world"))
        browser.focus(self)
        submit("!count")
        precondition(result.superview == nil && browser.commandPanel?.heading.stringValue == "Selection")
        precondition((browser.commandPanel?.body as? NSTextField)?.stringValue == "1 paragraph · 1 word · 5 letters\n5 characters · 1 min read")
        browser.commandPanel!.close.performClick(nil)
        precondition(browser.commandPanel?.superview == nil)
        submit("!unknown private text")
        precondition((browser.commandPanel?.body as? NSTextField)?.stringValue.contains("!help") == true)
        submit("!count extra")
        precondition((browser.commandPanel?.body as? NSTextField)?.stringValue == BrowserCommand.count.usage)
        submit("!links")
        precondition((browser.commandPanel?.body as? NSTextField)?.stringValue.contains("No page links") == true)
        precondition(BrowserCommand.statistics("e\u{301} 👩‍💻").contains("3 characters"))
        precondition(BrowserCommand.statistics("").hasPrefix("0 paragraphs · 0 words · 0 letters"))
        precondition(BrowserCommand.statistics("e\u{301} 12 👩‍💻\r\n  \n猫").contains("2 letters"))
        precondition(BrowserCommand.statistics("a\r\n  \nb").hasPrefix("2 paragraphs"))
        precondition(BrowserCommand.statistics(String(repeating: "word ", count: 201)).hasSuffix("2 min read"))
        let first = "https://example.invalid/a", second = "https://example.invalid/b"
        browser.displayed = browser.generation
        view.browser = browser
        view.links = [run(first)]
        let menu = view.contextMenu(at: NSPoint(x: 5, y: 5))!
        precondition(menu.item(withTitle: "Copy")?.isEnabled == true)
        precondition(menu.item(withTitle: "Select All") != nil)
        precondition(menu.item(withTitle: "Open Link in New Tab") != nil)
        precondition(menu.item(withTitle: "Copy Link Address") != nil)
        precondition(menu.item(withTitle: "Save Image to Downloads") == nil)
        precondition(view.contextMenu(at: NSPoint(x: 110, y: 5))?.item(withTitle: "Copy Link Address") == nil)
        view.links = []
        func exchange(_ address: String, _ status: Int, blocked: Bool = false, cached: Bool = false) -> Exchange {
            Exchange(url: address, kind: "Image", error: status == 404 ? "Not Found" : "",
                     fromCache: cached, blockedBy: blocked ? "||ads.invalid^" : nil,
                     status: status, bytes: 0, start: 0, duration: 0)
        }
        var foreign = exchange("https://EXAMPLE.invalid:8443/a?private=1", 302)
        foreign.cookiesBlocked = 3
        foreign.cookieRejection = "cross-origin resource"
        peer.exchanges = [
            foreign,
            exchange(second, 404), exchange(first, 0, blocked: true),
            exchange("https://ads.invalid/banner", 0, blocked: true),
            exchange("https://local.invalid/cached", 200, cached: true),
            exchange("https://failed.invalid/", 0), exchange("else:help", 200),
        ]
        let id = UUID().uuidString
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(id)
        let defaults = UserDefaults(suiteName: id)!
        defer {
            defaults.removePersistentDomain(forName: id)
            try? FileManager.default.removeItem(at: directory)
        }
        let app = Application(directory: directory, defaults: defaults) { peer }
        browser.owner = app
        app.browsers.append(browser)
        submit("!network EXAMPLE")
        let until = SuspendingClock.now + .seconds(3)
        while app.defaultDenyRules == nil && SuspendingClock.now < until {
            try await Task.sleep(for: .milliseconds(10))
        }
        let domains = browser.commandPanel!.body as! NetworkDomains
        let mixed = DomainActivity(host: "example.invalid", contacted: 2, blocked: 1, filteredByPattern: true, cookieWrites: 3, thirdParty: 3)
        precondition(domains.rows == [mixed] && domains.frame.width > 300)
        func ruleButton(_ row: Int) -> NSButton {
            browser.window.contentView?.layoutSubtreeIfNeeded()
            let table = (browser.commandPanel!.body as! NetworkDomains).table
            return table.view(atColumn: table.column(withIdentifier: .init("Rule")), row: row, makeIfNecessary: true) as! NSButton
        }
        let bundled = ["tracker.invalid", "example.invalid/path/*"]
        precondition(app.defaultDenyRules == bundled && app.denyRules == nil)
        precondition(ruleButton(0).title == "Block")
        ruleButton(0).performClick(nil)
        precondition(app.denyRules == bundled + ["example.invalid"] && domains.rows == [mixed])
        precondition(ruleButton(0).title == "Unblock")
        ruleButton(0).performClick(nil)
        precondition(app.denyRules == nil)
        precondition(Browser.rules("@@Ads.Invalid\nexample.invalid/Path", paths: true) == ["@@ads.invalid", "example.invalid/Path"])
        precondition(Browser.rules("@@ads.invalid/path", paths: true) == nil)
        precondition(Browser.rules("@@ads.invalid", paths: false) == nil)
        domains.search.stringValue = ""
        domains.controlTextDidChange(Notification(name: NSControl.textDidChangeNotification))
        precondition(domains.rows == [DomainActivity(host: "ads.invalid", blocked: 1, filteredByPattern: true), mixed])
        precondition(ruleButton(0).title == "Unblock")
        ruleButton(0).performClick(nil)
        precondition(app.denyRules == bundled + ["@@ads.invalid"])
        app.denyRules = ["keep.invalid/path", "example.invalid"]
        app.refreshSettings()
        ruleButton(1).performClick(nil)
        precondition(app.denyRules == ["keep.invalid/path"])
        app.denyRules = ["parent.invalid"]
        peer.exchanges = [exchange("https://cdn.parent.invalid/picture", 200)]
        browser.latest = Request(type: "layout", url: first, width: 640, scale: 1)
        browser.resourcesPending = true
        browser.loadingExchanges = peer.exchanges
        submit("!network")
        precondition(ruleButton(0).title == "Unblock")
        ruleButton(0).performClick(nil)
        precondition(app.denyRules == ["parent.invalid", "@@cdn.parent.invalid"])
        ruleButton(0).performClick(nil)
        precondition(app.denyRules == ["parent.invalid"])
        app.disableDomainBlocking = true
        app.refreshSettings()
        precondition(!ruleButton(0).isEnabled)
        browser.owner = nil
        domains.search.stringValue = "absent"
        domains.controlTextDidChange(Notification(name: NSControl.textDidChangeNotification))
        precondition(domains.rows.isEmpty)
        browser.latest = Request(type: "layout", url: first, width: 640, scale: 1)
        browser.resourcesPending = true
        browser.loadingExchanges = [exchange(first, 200)]
        submit("!network")
        precondition((browser.commandPanel?.body as? NetworkDomains)?.rows == [DomainActivity(host: "example.invalid", contacted: 1)])
        browser.loadingExchanges = []
        submit("!network")
        precondition((browser.commandPanel?.body as? NSTextField)?.stringValue.contains("No contacted") == true)
        browser.latest = nil
        browser.resourcesPending = false
        // A delayed inspector reply must never replace a newer command.
        submit("!network")
        submit("!images")
        let deadline = SuspendingClock.now + .seconds(3)
        while !(browser.commandPanel?.body is ImageList) && SuspendingClock.now < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }
        browser.window.contentView?.layoutSubtreeIfNeeded()
        let images = browser.commandPanel!.body as! ImageList
        let row = images.arrangedSubviews.first as! NSStackView
        let thumbnail = row.arrangedSubviews.first as! NSButton
        precondition(thumbnail.image != nil && thumbnail.toolTip == "https://example.invalid/photo")
        precondition(images.frame.width > 300 && row.frame.height >= 48 && peer.loads.isEmpty)
        view.links = [run(first), run(first), run("ignored", inert: true), run(second)]
        submit("!links /B")
        let list = browser.commandPanel!.body as! CommandList
        precondition(list.selection?.address == second)
        list.search.stringValue = "absent"
        list.controlTextDidChange(Notification(name: NSControl.textDidChangeNotification))
        precondition(list.selection == nil && !list.open.isEnabled)
        list.search.stringValue = ""
        list.controlTextDidChange(Notification(name: NSControl.textDidChangeNotification))
        precondition(list.rows.map(\.address) == [first, second] && list.selection?.address == first)
        let editor = list.search.currentEditor() as! NSTextView
        editor.doCommand(by: #selector(NSResponder.cancelOperation(_:)))
        precondition(peer.loads.isEmpty && view.hasSelection && list.window == nil)
        submit("!links /b")
        let filtered = browser.commandPanel!.body as! CommandList
        filtered.open.performClick(nil)
        precondition(filtered.window == nil)
        precondition(browser.action == "follow")

        func waitForFailure() async throws {
            let deadline = SuspendingClock.now + .seconds(5)
            while browser.loading && SuspendingClock.now < deadline {
                try await Task.sleep(for: .milliseconds(5))
            }
            precondition(browser.window.title == "Page unavailable")
        }
        try await waitForFailure()
        browser.address.stringValue = "  two words  "
        browser.submit(self)
        try await waitForFailure()
        let search = "https://html.duckduckgo.com/html/?q=two%20words"
        precondition(browser.address.stringValue == search)
        browser.address.stringValue = "example.invalid"
        browser.submit(self)
        try await waitForFailure()
        browser.openAddress("intranet")
        try await waitForFailure()
        browser.submitAddress("!help")
        try await waitForFailure()
        precondition(peer.loads == [second, search, "example.invalid", "intranet", "else:help"])
    }
}
