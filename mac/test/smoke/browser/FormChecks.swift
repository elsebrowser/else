import AppKit

private final class ScrollReceiver: NSResponder {
    var received = 0
    override func scrollWheel(with event: NSEvent) { received += 1 }
}

extension Smoke {
    static func checkTextAreaScroll(_ scroll: NSScrollView) {
        let receiver = ScrollReceiver()
        let parent = scroll.nextResponder
        scroll.nextResponder = receiver
        defer { scroll.nextResponder = parent }
        let text = scroll.documentView as! NSTextView
        let wheel = NSEvent(cgEvent: CGEvent(scrollWheelEvent2Source: nil, units: .pixel,
            wheelCount: 1, wheel1: -20, wheel2: 0, wheel3: 0)!)!
        for (value, expected) in [("", 1), ("short", 2), (String(repeating: "line\n", count: 40), 2), ("short", 3)] {
            text.string = value
            text.layoutManager?.ensureLayout(for: text.textContainer!)
            text.scrollWheel(with: wheel)
            precondition(receiver.received == expected, "Textarea forwarded \(receiver.received) events, expected \(expected)")
        }
        text.string = ""
    }

    static func checkSearchReader(_ executable: URL, archive: String) async throws {
        let engine = ProcessEngine(executable: executable)
        let browser = Browser(engine: engine)
        defer { browser.window.close() }
        guard let data = Data(base64Encoded: archive) else { throw CocoaError(.fileReadCorruptFile) }
        _ = try await engine.load(Request(snapshot: data, type: "snapshotChunk", url: "", width: 0, scale: 1))
        _ = try await engine.load(Request(action: "replay", type: "snapshotStart", url: "", width: 0, scale: 1))
        let url = "https://www.google.com/search?q=reader+test"
        browser.openAddress(url)
        try await ready(browser)
        let formats = browser.window.toolbar!.items.first { $0.label == "Format" }!.view as! NSPopUpButton
        precondition(formats.itemTitles == ["HTML", "MD", "TXT"])
        formats.selectItem(withTitle: "MD")
        formats.sendAction(formats.action, to: formats.target)
        for (index, ai) in [false, true, false].enumerated() {
            let view = try await ready(browser)
            precondition(view.text.string.contains("OverviewOnly") == ai && view.text.string.contains("ResultOnly") != ai)
            precondition(browser.address.stringValue == url && formats.titleOfSelectedItem == "MD")
            precondition(browser.button("Back")?.isEnabled == false)
            if index < 2 {
                let tab = view.forms.views[ai ? 0 : 1] as! NSButton
                tab.performClick(nil)
            }
        }
    }

    static func checkFormPage(_ executable: URL, address: String) async throws {
        let browser = Browser(engine: ProcessEngine(executable: executable))
        defer { browser.window.close() }
        browser.follow(address + "/")
        // Neither a reload nor Return in the address field turns the blocked
        // link into an address that the user typed.
        for attempt in 0...2 {
            if attempt == 1 { browser.reload(self) }
            if attempt == 2 { browser.submit(self) }
            let deadline = SuspendingClock.now + .seconds(5)
            while browser.loading && SuspendingClock.now < deadline { try await Task.sleep(for: .milliseconds(10)) }
            precondition(browser.page.string.contains("local network blocked"), browser.page.string)
        }
        browser.openAddress(address + "/formats")
        try await ready(browser)
        let formats = browser.window.toolbar!.items.first { $0.label == "Format" }!.view as! NSPopUpButton
        precondition(!formats.isHidden && formats.titleOfSelectedItem == "HTML")
        precondition(formats.itemTitles == ["HTML", "MD", "TXT", "JSON"])
        for (label, text) in [("MD", "Reading mode"), ("JSON", "Published"), ("HTML", "Original article"), ("TXT", "Original article")] {
            formats.selectItem(withTitle: label)
            formats.sendAction(formats.action, to: formats.target)
            let page = try await ready(browser)
            precondition(page.find(text) && formats.titleOfSelectedItem == label)
            precondition(browser.address.stringValue == address + "/formats" && browser.button("Back")?.isEnabled == false)
        }
        let txt = try await ready(browser)
        let next = address + "/next.md"
        precondition(txt.links.count >= 2 && txt.links.allSatisfy { $0.Text == next })
        browser.follow(txt.links[0].Text)
        let direct = try await ready(browser)
        precondition(direct.find("Direct Markdown") && formats.itemTitles == ["MD", "TXT"])
        precondition(formats.titleOfSelectedItem == "MD" && direct.links.first?.Text == address + "/article.md")
        for label in ["TXT", "MD"] {
            formats.selectItem(withTitle: label)
            formats.sendAction(formats.action, to: formats.target)
            try await ready(browser)
            precondition(formats.titleOfSelectedItem == label && browser.address.stringValue == next)
        }
        browser.follow(direct.links[0].Text)
        let linked = try await ready(browser)
        precondition(linked.find("Reading mode") && formats.titleOfSelectedItem == "MD")
        browser.openAddress(address + "/")
        let view = try await ready(browser)
        precondition(formats.itemTitles == ["HTML", "MD", "TXT"] && formats.titleOfSelectedItem == "HTML")
        let username = view.forms.views[4] as! NSTextField
        let password = view.forms.views[5] as! NSSecureTextField
        func checkLoginFields() {
            precondition(view.forms.views[4] === username && view.forms.views[5] === password)
            for field in [username, password] {
                precondition(field.superview === view && !field.isHidden && field.isEditable)
                precondition(field.frame.width >= 80 && field.frame.height >= 20)
            }
            precondition(username.frame.minX == password.frame.minX && username.frame.maxY <= password.frame.minY)
        }
        checkLoginFields()
        let input = view.forms.views[0] as! NSTextField
        input.stringValue = "é & tea"
        (view.forms.views[2] as! NSPopUpButton).selectItem(at: 1)
        browser.window.setContentSize(CGSize(width: 540, height: 360))
        browser.window.contentView?.layoutSubtreeIfNeeded()
        try await ready(browser)
        checkLoginFields()
        precondition(view.forms.views[0] === input && input.stringValue == "é & tea")
        let previousID = view.tiles!.layoutInfo.id
        let button = view.forms.views[3] as! NSButton
        button.sendAction(button.action, to: button.target)
        try await ready(browser)
        precondition(browser.window.title == "Result" && view.forms.views.isEmpty)
        precondition(browser.formNavigation)
        precondition(view.tiles!.layoutInfo.id == previousID + 1 && !browser.loadBar.active)
        let network = Request(generation: browser.generation, type: "network", url: "", width: 0, scale: 1)
        guard case .network(let initialRequests) = try await browser.engine.load(network) else { fatalError() }
        // The remote renderer prepares images on bind, before scrolling.
        precondition(initialRequests.count { $0.url.hasSuffix("/lazy.svg") } == 1)
        view.scroll(CGPoint(x: 0, y: 1900))
        try await ready(browser)
        precondition(view.tiles!.layoutInfo.id == previousID + 1 && browser.formNavigation)
        guard case .network(let requests) = try await browser.engine.load(network) else { fatalError() }
        precondition(requests.count { $0.url.hasSuffix("/lazy.svg") } == 1)
        // A new helper has lost the page that established the form policy.
        browser.engine.close()
        browser.reload(self)
        let deadline = SuspendingClock.now + .seconds(5)
        while browser.loading && SuspendingClock.now < deadline { try await Task.sleep(for: .milliseconds(10)) }
        precondition(browser.page.string.contains("form context unavailable"), browser.page.string)
        browser.reload(self)
        precondition(!browser.loading)
        browser.openAddress(address + "/")
        try await ready(browser)
        _ = try await browser.engine.load(Request(type: "clearData", url: "", width: 0, scale: 1))
        browser.follow(address + "/result")
        try await ready(browser)
        try await checkStickyScroll(browser, address: address + "/sticky")
        try await checkStickyScroll(browser, address: address + "/sticky-backdrop", backdrop: true)
        browser.openAddress(address + "/fixed")
        let article = try await ready(browser)
        let initial = article.tiles!
        let plane = initial.foreground!
        let field = article.forms.views[0] as! NSTextField
        field.stringValue = "preserve"
        let link = article.links.first { $0.fixed == true }!
        precondition(link.Text.hasSuffix("/next") && link.group != article.links.first?.group)
        precondition(field.superview === plane && plane.pixels.layer?.sublayers?.isEmpty == false)
        let firstLayer = plane.pixels.layer!.sublayers!.first!
        let local = CGPoint(x: link.rect.midX, y: link.rect.midY)
        let sample = CGPoint(x: 300, y: plane.frame.height - 10)
        precondition(initial.painted(at: sample) && !initial.painted(at: CGPoint(x: 300, y: 20)))
        article.scroll(CGPoint(x: 0, y: 800))
        try await ready(browser)
        let top = article.visibleRect.minY
        precondition(top > 0 && plane.frame.minY == top && article.tiles === initial)
        precondition(firstLayer === plane.pixels.layer!.sublayers!.first)
        precondition(article.linkIndex(at: local) == nil)
        let index = article.linkIndex(at: CGPoint(x: local.x, y: local.y + top))!
        precondition(article.links[index] == link)
        precondition(article.find("Pinned") && article.visibleRect.minY == top)
        _ = try await browser.engine.load(Request(generation: browser.generation, type: "dom", url: "", width: 0, scale: 1))
        let boxes = Request(generation: browser.generation, type: "boxes", url: "", width: 0, scale: 1)
        guard case .boxes(let result) = try await browser.engine.load(boxes) else { fatalError() }
        precondition(result.contains { $0.fixed == true && $0.bounds.rect.contains(local) })
        try await checkWarmScroll(browser, article)
        browser.window.setContentSize(CGSize(width: 540, height: 490))
        browser.window.contentView?.layoutSubtreeIfNeeded()
        try await ready(browser)
        precondition(article.tiles!.layoutInfo.id != initial.layoutInfo.id)
        precondition(article.tiles!.foreground!.frame.height > plane.frame.height)
        precondition(field.superview === article.tiles!.foreground && field.stringValue == "preserve")
        let send = article.forms.views[1] as! NSButton
        send.sendAction(send.action, to: send.target)
        try await ready(browser)
        precondition(browser.formNavigation && browser.window.title == "Sent")
        try await checkUpload(browser, address: address)
    }

    private static func checkUpload(_ browser: Browser, address: String) async throws {
        // A sparse fixture exercises the full aggregate limit without a large allocation.
        let sample = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: sample) }
        try Data([0, 10, 255]).write(to: sample)
        let file = try FileHandle(forWritingTo: sample)
        try file.truncate(atOffset: UInt64(Submission.Upload.limit / 2))
        try file.close()
        browser.openAddress(address + "/upload-form")
        let page = try await ready(browser)
        let form = page.forms
        form.setFiles([sample, sample, sample], for: 0)
        precondition(form.submission(for: 1) == nil)
        form.setFiles([sample, sample], for: 0)
        let metadata = try encodeCommand(form.submission(for: 1)!)
        let wire = try JSONSerialization.jsonObject(with: metadata) as! [String: Any]
        let fields = wire["fields"] as! [[String: Any]]
        let upload = fields[0]["file"] as! [String: Any]
        precondition(metadata.count < 1024 && Set(upload.keys) == ["size", "type"])
        let slow = form.views[2] as! NSButton
        let pid = browser.engine.processID
        slow.sendAction(slow.action, to: slow.target)
        let deadline = SuspendingClock.now + .seconds(5)
        while !browser.status.stringValue.hasPrefix("Uploading") && SuspendingClock.now < deadline {
            try await Task.sleep(for: .milliseconds(5))
        }
        precondition(browser.status.stringValue.hasPrefix("Uploading"))
        browser.stop(self)
        try await ready(browser)
        precondition(browser.engine.processID == pid && browser.window.title == "Files")
        let send = form.views[1] as! NSButton
        send.sendAction(send.action, to: send.target)
        try await ready(browser)
        precondition(browser.window.title == "Uploaded" && browser.engine.processID == pid)
    }

    // Exercise real clip-view notifications and the pipe without activating a window.
    private static func checkWarmScroll(_ browser: Browser, _ view: PageView) async throws {
        let surface = view.tiles!
        func stats() async throws -> TileStats {
            let request = Request(type: "tileStats", url: "", width: 0, scale: 1)
            guard case .tileStats(let stats) = try await browser.engine.load(request) else { fatalError() }
            return stats
        }
        for y in stride(from: 0, through: 1200, by: 100) {
            view.scroll(CGPoint(x: 0, y: y))
            try await ready(browser)
        }
        let before = try await stats()
        let misses = surface.cacheMisses
        let start = ProcessInfo.processInfo.systemUptime
        for step in 0..<480 {
            let y = abs(step % 240 - 120) * 10
            view.scroll(CGPoint(x: 0, y: y))
            precondition(surface.missing == nil && surface.foreground!.frame.minY == view.visibleRect.minY)
        }
        let elapsed = ProcessInfo.processInfo.systemUptime - start
        try await ready(browser)
        let after = try await stats()
        precondition(after.painted == before.painted && surface.cacheMisses == misses)
        precondition(surface.memory.inFlight == 0 && surface.memory.peakFlight <= surface.memory.flightLimit)
        guard ProcessInfo.processInfo.environment["ELSE_M9_BENCH"] == "1" else { return }
        try await Task.sleep(for: .milliseconds(300))
        let app = ProcessSample.read(getpid())
        let helper = ProcessSample.read(browser.engine.processID)
        try await Task.sleep(for: .seconds(2))
        let uiCPU = ProcessSample.read(getpid())?.percent(since: app) ?? -1
        let goCPU = ProcessSample.read(browser.engine.processID)?.percent(since: helper) ?? -1
        print(String(format: "M9 warm scroll 480 updates %.2f ms, %d paints, %dx, %.2f MiB retained, %.2f MiB peak flight, idle app %.3f%% helper %.3f%%",
            elapsed * 1000, after.painted - before.painted, surface.layoutInfo.scale,
            Double(surface.retainedBytes) / 1048576, Double(surface.memory.peakFlight) / 1048576, uiCPU, goCPU))
    }

    static func checkForms() throws {
        var controls: [[String: Any]] = ["text", "hidden", "password", "checkbox", "select", "textarea", "submit", "submit", "radio", "radio"].enumerated().map { i, kind in
            let height = i == 1 ? 0 : 26
            return ["id": i, "form": 1, "kind": kind, "name": "field\(i)", "label": kind, "value": "",
                "placeholder": "", "disabled": false, "required": i == 0, "readOnly": false, "checked": false,
                "selected": 1, "options": [["label":"A", "value":"a", "disabled":false], ["label":"B", "value":"b", "disabled":false]],
                "bounds": ["Min":["X":0,"Y":30*i],"Max":["X":130,"Y":30*i+height]]]
        }
        let page = PageView(frame: CGRect(x: 0, y: 0, width: 400, height: 400))
        func update(_ method: String, reset: Bool, blocked: Bool = false, origin: String = "https://example.invalid/", action: String = "https://example.invalid/send") throws {
            let header: [String: Any] = ["type":"layout", "url":origin, "title":"", "width":400,"height":400,
                "target":0,"top":0,"documentHeight":400,"back":false,"forward":false,
                "forms":[["method":method,"action":action,"blocked":blocked]], "controls":controls]
            let frame = try JSONDecoder().decode(Frame.self, from: JSONSerialization.data(withJSONObject: header))
            precondition(frame.validForms)
            var invalid = controls
            invalid[0]["form"] = -1
            var malformed = header
            malformed["controls"] = invalid
            let rejected = try JSONDecoder().decode(Frame.self, from: JSONSerialization.data(withJSONObject: malformed))
            precondition(!rejected.validForms)
            page.forms.update(frame, on: page, reset: reset)
        }
        try update("post", reset: true)
        let form = page.forms
        precondition(form.views[1] == nil && form.views[2] is NSSecureTextField && form.views[5] is NSScrollView)
        let area = form.views[5] as! NSScrollView
        checkTextAreaScroll(area)
        let text = area.documentView as! NSTextView
        precondition(text.delegate === form, "Textarea edits must reach page scripts")
        let newline = #selector(NSResponder.insertNewline(_:))
        precondition(!form.textView(text, doCommandBy: newline))
        controls[5]["searchArea"] = true
        controls[2]["kind"] = "hidden"
        try update("get", reset: false)
        (form.views[0] as! NSTextField).stringValue = "required"
        text.string = "edited"
        precondition(form.textView(text, doCommandBy: newline) && text.string == "edited")
        let query = form.submission(for: 5)
        precondition(query?.submitter == 6 && query?.fields.first { $0.name == "field5" }?.value == "edited")
        precondition(!form.textView(text, doCommandBy: #selector(NSResponder.insertTab(_:))))
        controls[6]["override"] = ["action":"https://example.invalid/send", "method":"post"]
        try update("get", reset: false)
        precondition(!form.textView(text, doCommandBy: newline))
        controls[6]["override"] = nil
        controls[5]["searchArea"] = nil
        controls[2]["kind"] = "password"
        (form.views[0] as! NSTextField).stringValue = ""
        controls[0]["textStyle"] = ["size":18, "inset":0, "rgb":0, "native":true]
        controls[5]["textStyle"] = ["size":18, "inset":6, "top":12, "rgb":0x123456]
        try update("post", reset: false)
        let search = form.views[0] as! NSTextField
        precondition(search.isBezeled && search.drawsBackground && search.font?.pointSize == 18)
        precondition(area.borderType == .noBorder && !area.drawsBackground && !text.drawsBackground)
        precondition(text.font?.pointSize == 18 && text.textContainerInset == NSSize(width: 6, height: 12))
        precondition(text.textContainer?.lineFragmentPadding == 0 && text.textColor == text.insertionPointColor)
        controls[5]["textStyle"] = ["size":16, "inset":2, "rgb":0]
        try update("post", reset: false)
        precondition(area.documentView === text && text.string == "edited" && text.font?.pointSize == 16)
        precondition(text.textContainerInset == NSSize(width: 2, height: 0))
        text.string = ""
        precondition(form.submission(for: 6) == nil)
        (form.views[0] as! NSTextField).stringValue = "edited"
        let checkbox = form.views[3] as! NSButton
        controls[3]["checked"] = true
        try update("post", reset: false)
        precondition(checkbox.state == .on && form.submission(for: 6)!.fields.contains { $0.name == "field3" })
        controls[3]["checked"] = false
        try update("post", reset: false)
        precondition(checkbox.state == .off && !form.submission(for: 6)!.fields.contains { $0.name == "field3" })
        controls[1]["kind"] = "checkbox"
        controls[1]["checked"] = true
        try update("post", reset: false)
        precondition(form.views[1] == nil && form.submission(for: 6)!.fields.contains { $0.name == "field1" })
        controls[1]["checked"] = false
        try update("post", reset: false)
        precondition(!form.submission(for: 6)!.fields.contains { $0.name == "field1" })
        controls[1]["kind"] = "hidden"
        checkbox.state = .on
        try update("post", reset: false)
        try update("post", reset: false, blocked: true)
        precondition(form.submission(for: 6) == nil)
        try update("post", reset: false)
        let fields = form.submission(for: 6)!.fields
        precondition(fields.map(\.name) == [0,1,2,3,4,5,6].map { "field\($0)" })
        precondition(fields[0].value == "edited" && fields[4].value == "b")
        // A menu keeps what the reader chose until a script chooses or gives it other options.
        let popup = form.views[4] as! NSPopUpButton
        precondition(popup.target === form && popup.action != nil)
        popup.selectItem(at: 0)
        try update("post", reset: false)
        precondition(form.views[4] === popup && popup.indexOfSelectedItem == 0)
        controls[4]["selected"] = 0
        try update("post", reset: false)
        controls[4]["selected"] = 1
        try update("post", reset: false)
        precondition(form.views[4] === popup && popup.indexOfSelectedItem == 1)
        let options = controls[4]["options"]
        controls[4]["options"] = [["label":"A", "value":"a", "disabled":false], ["label":"C", "value":"c", "disabled":false]]
        try update("post", reset: false)
        precondition((form.views[4] as! NSPopUpButton).itemTitles == ["A", "C"] && form.submission(for: 6)!.fields[4].value == "c")
        controls[4]["options"] = options
        try update("post", reset: false)
        for target in ["https://other.invalid/", "https://example.invalid:444/", "http://example.invalid/", "https://user@example.invalid/"] {
            try update("post", reset: false, action: target)
            precondition(form.submission(for: 6) == nil)
        }
        try update("post", reset: false, origin: "http://localhost/", action: "http://localhost/send")
        precondition(form.submission(for: 6) == nil)
        try update("post", reset: false, action: "https://EXAMPLE.invalid:443/send")
        precondition(form.submission(for: 6) != nil)
        try update("get", reset: false)
        precondition(form.submission(for: 6) == nil)
        try update("post", reset: true)
        precondition((form.views[0] as! NSTextField).stringValue.isEmpty)

        func check(_ kind: String, _ attrs: [String: Any], _ valid: String, _ invalid: String) throws {
            var attributes = controls[0]
            attributes["kind"] = kind
            attributes.merge(attrs) { _, new in new }
            let field = try JSONDecoder().decode(FormControl.self, from: JSONSerialization.data(withJSONObject: attributes))
            precondition(field.validationError(field.normalized(valid)) == nil, valid)
            precondition(field.validationError(field.normalized(invalid)) != nil, invalid)
        }
        try check("email", ["multiple":true], "a@b, c@d.org", "a@b,")
        try check("url", [:], "https://example.org", "/relative")
        try check("text", ["pattern":"[A-Z]{2}"], "US", "USA")
        try check("text", ["pattern":"[[a-z]--[aeiou]]+"], "bc", "abc")
        try check("textarea", ["maxLength":2], "😀", "😀a")
        try check("text", ["minLength":3], "abc", "ab")
        try check("date", [:], "2024-02-29", "2023-02-29")
        try check("week", [:], "2020-W53", "2021-W53")
        try check("month", ["min":"2025-01"], "2025-01", "2024-12")
        try check("time", ["min":"23:00", "max":"03:00"], "02:00", "04:00")
        try check("datetime-local", [:], "2024-03-01T14:07", "2024-03-01T14:07:01")
        try check("number", ["step":"0.1", "min":"0.2"], "0.3", "0.31")
        try check("number", ["step":"any", "max":"1"], ".01", "1.001")

        controls[0]["kind"] = "file"
        controls[0]["multiple"] = true
        controls[4]["multiple"] = true
        controls[4]["options"] = ["a", "b", "c"].map { ["label":$0, "value":$0, "selected":true, "disabled":$0 == "b"] }
        controls[6]["override"] = ["action":"https://example.invalid/upload", "method":"post", "encoding":"multipart/form-data"]
        controls[7]["override"] = ["action":"https://example.invalid/draft", "method":"post", "noValidate":true]
        controls[9]["kind"] = "reset"
        try update("get", reset: true)
        precondition(form.submission(for: 6) == nil && form.submission(for: 7)?.submitter == 7)
        let sample = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString + ".txt")
        defer { try? FileManager.default.removeItem(at: sample) }
        let bytes = Data([0, 255, 10])
        try bytes.write(to: sample)
        form.setFiles([sample, sample], for: 0)
        let sent = form.submission(for: 6)!
        precondition(sent.fields.prefix(2).allSatisfy { $0.value == sample.lastPathComponent && $0.file?.size == bytes.count && $0.file?.url == sample })
        precondition(sent.fields.filter { $0.name == "field4" }.map(\.value) == ["a", "c"])
        let menu = form.views[4]!.menu!
        menu.performActionForItem(at: 0)
        precondition(form.submission(for: 6)!.fields.filter { $0.name == "field4" }.map(\.value) == ["c"])
        let reset = form.views[9] as! NSButton
        reset.sendAction(reset.action, to: reset.target)
        precondition(form.submission(for: 6) == nil)
    }
}
