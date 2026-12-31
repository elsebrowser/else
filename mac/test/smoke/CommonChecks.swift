import AppKit

extension Smoke {
    static func checkCommon() async throws {
        var frames = DisplayFrames()
        for tick in [1, 2, 5] { frames.record(timestamp: Double(tick) / 120, period: 1.0 / 120) }
        precondition(frames.missed == 2 && frames.interval == frames.longest)
        checkInteraction()
        checkLinkFocus()
        let scrollView = PageView(frame: CGRect(x: 0, y: 0, width: 390, height: 400))
        let box = ScrollBox(id: 5, min: .zero, max: .init(X: 80, Y: 50), offset: .zero,
            bounds: .init(Min: .init(X: 10, Y: 10), Max: .init(X: 110, Y: 40)))
        scrollView.setScrollers([box], fixed: [])
        let inside = CGPoint(x: 30, y: 25)
        precondition(scrollView.scrollBox(at: .zero, by: 40, 0) == nil)
        precondition(scrollView.scrollBox(at: inside, by: 90, 0) == 5)
        precondition(scrollView.scrollBox(at: inside, by: 0, 20) == 5)
        precondition(scrollView.offsets == [5: .init(X: 80, Y: 20)])
        precondition(scrollView.scrollBox(at: inside, by: -120, -30) == 5)
        precondition(scrollView.offsets == [5: .zero] && scrollView.scrollBox(at: inside, by: 0, -10) == nil)
        var pinch = PinchZoom()
        precondition(pinch.steps(0.03, began: true) == 0 && pinch.steps(0.02) == 1 && pinch.steps(0.05) == 0 && pinch.steps(-0.4) == -2)
        checkWaterfall()
        checkNetworkSelection()
        checkPageLoad()
        try checkForms()
        if pipePeer.lastPathComponent == "pipe-peer" { try await checkFormRedirectCookies() }
        try checkLibrary()
        try checkFavourites()
        try await checkFeedRefresh()
        try checkReminders()
        try await checkAddressBar()
        try checkSessionStore()
        var metrics = PageMetrics()
        precondition(metrics.transferMiBPerSecond == nil)
        metrics.bytes = 4 * 1_048_576
        metrics.transfer = 0
        precondition(metrics.transferMiBPerSecond == nil)
        metrics.transfer = 0.002
        precondition(metrics.transferMiBPerSecond == 2000)
    }

    static func checkWaterfall() {
        let list = NetworkList()
        let column = list.table.tableColumn(withIdentifier: .init("Waterfall"))!
        func bar(_ row: Int) -> WaterfallBar {
            let view = list.tableView(list.table, viewFor: column, row: row) as! WaterfallBar
            view.frame.size = NSSize(width: 200, height: 22)
            return view
        }
        list.rows = [
            Exchange(url: "/", kind: "Document", error: "", status: 200, bytes: 50, start: 0, duration: 4e6),
            Exchange(url: "/a", kind: "Image", error: "404", status: 404, bytes: 0, start: 6e6, duration: 2e6),
        ]
        precondition(column.title.contains("8.0 ms") && bar(0).barRect.width == 100)
        let library = list.table.tableColumn(withIdentifier: .init("Library"))!
        precondition(library.isHidden)
        list.rows[0].library = "jQuery 3.7.1"
        precondition(!library.isHidden && list.rows[0].libraryLabel == "Verified · jQuery 3.7.1")
        list.rows[0].librarySavedBytes = 31
        let local = list.tableView(list.table, viewFor: library, row: 0) as! NSTextField
        precondition(local.stringValue == "Local · jQuery 3.7.1" && local.toolTip?.contains("31 bytes") == true)
        list.rows[0].library = nil
        precondition(!library.isHidden && list.rows[0].libraryLabel == "Local")
        list.rows[0].scriptRevalidated = true
        precondition(list.rows[0].diagnostic.contains("304 Not Modified") && !list.rows[0].diagnostic.contains("SHA-384"))
        list.rows[1].cookieRejection = "missing Secure"
        let diagnostics = list.table.tableColumn(withIdentifier: .init("Diagnostics"))!
        let cell = list.tableView(list.table, viewFor: diagnostics, row: 1) as! NSTextField
        precondition(cell.stringValue == "404 · Cookie rejected: missing Secure")
        let image = bar(1)
        precondition(image.barRect.minX == 150 && image.barRect.width == 50)
        image.frame.size.width = 400
        precondition(image.barRect.minX == 300 && image.barRect.width == 100)
        list.rows = [Exchange(url: "https://www.facebook.com/tr", kind: "Image", error: "",
                              blockedBy: "facebook.com/tr", status: 0, bytes: 0, start: 1, duration: 0)]
        let status = list.table.tableColumn(withIdentifier: .init("Status"))
        let field = list.tableView(list.table, viewFor: status, row: 0) as! NSTextField
        precondition(field.stringValue == "Blocked")
        list.rows.append(Exchange(url: "/style.css", kind: "text/css", error: "", fromCache: true,
                                  status: 200, bytes: 500, start: 1, duration: 0))
        let cached = list.tableView(list.table, viewFor: status, row: 1) as! NSTextField
        precondition(cached.stringValue == "Cached")
        var detail = ""
        list.onSelect = { detail = $0 }
        list.table.selectRowIndexes(IndexSet(integer: 0), byExtendingSelection: false)
        precondition(detail.contains("Blocked by domain rule: facebook.com/tr"))
        list.rows = [Exchange(url: "/", kind: "Document", error: "Blocked", status: 0, bytes: 0, start: 0, duration: 0)]
        precondition(column.title == "Waterfall" && bar(0).barRect.width == 2)
    }

    static func checkNetworkSelection() {
        let list = NetworkList()
        let table = list.table
        let first = Exchange(url: "https://example.org/", kind: "Document", error: "401 Unauthorized",
                             cookiesSent: 1, cookiesReceived: 3, cookiesAccepted: 2, cookieRejection: "missing Secure",
                             status: 401, bytes: 100, start: 0, duration: 3e6)
        let second = Exchange(url: "https://example.org/a", kind: "Script", error: "",
                              scriptRevalidated: true, status: 200, bytes: 20, start: 8e6, duration: 1e6)
        list.rows = [first, second]
        precondition(table.allowsMultipleSelection && list.selectionText == nil)
        for column in table.tableColumns { precondition(column.sortDescriptorPrototype != nil) }
        let cookies = table.tableColumn(withIdentifier: .init("Cookies"))!
        let cell = list.tableView(table, viewFor: cookies, row: 0) as! NSTextField
        precondition(cell.toolTip?.contains("1 sent, 3 received, 2 accepted, 1 rejected") == true)
        var details = ""
        list.onSelect = { details = $0 }
        table.selectRowIndexes(IndexSet(integer: 0), byExtendingSelection: false)
        precondition(details.contains("1 rejected") && details.contains("missing Secure"))
        let single = list.selectionText!
        precondition(single.contains("\t401\t100\t3.00\t1\t3\t2\t1\t") && single.split(separator: "\n").count == 2)
        table.sortDescriptors = [NSSortDescriptor(key: "Bytes", ascending: true)]
        precondition(table.selectedRow == 1 && list.selectionText == single)
        table.selectRowIndexes(IndexSet(integersIn: 0..<2), byExtendingSelection: false)
        let selected = list.selectionText!
        let lines = selected.split(separator: "\n")
        precondition(lines.count == 3 && lines[1].hasPrefix(second.url) && lines[1].contains("\t304\t"))
        list.rows.append(Exchange(url: "/late", kind: "Image", error: "", status: 200, bytes: 2, start: 9e6, duration: 2e6))
        precondition(list.selectionText == selected && table.selectedRowIndexes == IndexSet(integersIn: 1..<3))
        table.sortDescriptors = [NSSortDescriptor(key: "Cookies", ascending: false)]
        precondition(list.selectionText!.split(separator: "\n")[1].hasPrefix(first.url))
        table.sortDescriptors = [NSSortDescriptor(key: "Waterfall", ascending: true)]
        precondition(table.selectedRowIndexes == IndexSet(integersIn: 0..<2))
        list.rows = []
        precondition(list.selectionText == nil)
    }

    static func checkInteraction() {
        func run(_ x: Int, _ y: Int, _ text: String, _ group: Int? = nil, inert: Bool? = nil, joined: Bool? = nil) -> Run {
            Run(Bounds: .init(Min: .init(X: x, Y: y), Max: .init(X: x + 40, Y: y + 15)), Text: text, group: group, inert: inert, joined: joined, ends: nil)
        }
        let view = PageView(frame: NSMakeRect(0, 0, 200, 100))
        view.links = [run(0, 0, "https://example.com/"), run(0, 0, "https://example.org/", inert: true)]
        view.cursors = [run(0, 0, "pointer"), run(20, 0, "auto"), run(0, 40, "grab")]
        view.text = PageText([run(0, 0, "one"), run(40, 0, "two"), run(0, 20, "skip", inert: true), run(0, 40, "all", 1), run(40, 40, "of it", 1), run(0, 60, "end"), run(40, 60, "ed", joined: true)])
        // The link on top ignores the mouse, and the last cursor area wins.
        precondition(view.linkIndex(at: CGPoint(x: 5, y: 5)) == 0)
        for (x, y, name) in [(5, 5, "pointer"), (30, 5, "text"), (70, 5, "text"), (150, 5, "auto"), (5, 25, "auto"), (5, 45, "grab"), (50, 45, "text")] {
            precondition(view.cursor(at: CGPoint(x: x, y: y)) == name, "\(x), \(y) is not \(name)")
        }
        let text = view.text
        precondition(text.find("two\nskip", after: 0) != nil && text.find("one two", after: 0)?.location == 0)
        let everything = NSRange(location: 0, length: text.string.length)
        precondition(text.string == "one two\nskip\nall of it\nended")
        precondition(text.selected(everything) == "one two\nall of it\nended")
        precondition(text.selected(NSRange(location: 4, length: 3)) == "two")
        precondition(text.selected(NSRange(location: 9, length: 2)).isEmpty)
        precondition(text.widened(NSRange(location: 14, length: 1)) == text.string.range(of: "all of it"))
        precondition(text.widened(NSRange(location: 0, length: 2)) == NSRange(location: 0, length: 2))
        precondition(text.widened(NSRange(location: 14, length: 0)).length == 0)
        // A selected space fills the gap even when the selection ends there.
        let pair = PageText([run(0, 0, "one"), run(46, 0, "two")])
        let one = pair.spans[0], two = pair.spans[1]
        precondition(pair.highlights(everything, in: .infinite) == [CGRect(x: 0, y: 0, width: 86, height: 15)])
        precondition(pair.highlights(one.range, in: .infinite) == [one.run.rect])
        precondition(pair.highlights(two.range, in: .infinite) == [two.run.rect])
        let space = CGRect(x: 40, y: 0, width: 6, height: 15)
        precondition(pair.highlights(NSRange(location: 3, length: 1), in: space) == [space])
        for next in [run(46, 20, "line"), run(140, 0, "cell"), run(46, 0, "joined", joined: true)] {
            let separate = PageText([one.run, next])
            precondition(separate.highlights(everything, in: .infinite) == [one.run.rect, next.rect])
        }
        let lines = PageText([one.run, two.run, run(0, 20, "three"), run(46, 20, "four")])
        precondition(lines.highlights(everything, in: .infinite).count == 2)
        let excluded = PageText([one.run, run(46, 0, "skip", inert: true), run(92, 0, "end")])
        precondition(excluded.highlights(everything, in: .infinite) == [one.run.rect, excluded.spans[2].run.rect])
        precondition(excluded.highlights(everything, in: .infinite, includingInert: true).count == 1)
        // Right-to-left text is selected from its right.
        var hebrew = run(40, 80, "\u{5d0}\u{5d1}")
        hebrew = Run(Bounds: hebrew.Bounds, Text: hebrew.Text, rtl: true, ends: [60, 40])
        var right = run(86, 80, "ab")
        right.rtl = true
        let rtl = PageText([right, hebrew])
        precondition(rtl.highlights(NSRange(location: 2, length: 2), in: .infinite)
            == [CGRect(x: 60, y: 80, width: 26, height: 15)])
        let mixed = PageText([run(80, 80, "ab"), hebrew])
        precondition(mixed.position(at: CGPoint(x: 78, y: 85)) == 3 && mixed.position(at: CGPoint(x: 42, y: 85)) == 5)
        precondition(mixed.spans[1].highlight(NSRange(location: 3, length: 1)) == CGRect(x: 60, y: 80, width: 20, height: 15))
        for name in ["none", "help", "zoom-in", "nwse-resize", "auto"] { _ = NSCursor.css(name) }
    }

    static func checkLinkFocus() {
        func run(_ group: Int?, _ y: Int, _ text: String) -> Run {
            let box = Run.Box(Min: .init(X: 0, Y: y), Max: .init(X: 80, Y: y + 15))
            return Run(Bounds: box, Text: text, group: group, ends: nil)
        }
        let view = PageView(frame: NSMakeRect(0, 0, 100, 100))
        view.links = [
            run(1, 0, "https://example.com/"), run(1, 20, "https://example.com/"),
            run(3, 40, "https://example.org/"),
        ]
        view.text = PageText([run(nil, 0, "Wrapped"), run(nil, 20, "link"), run(nil, 40, "Next")])
        view.updateReadingOrder()
        let children = view.accessibilityChildren() as! [NSAccessibilityElement]
        precondition(children.count == 2 && children[0].accessibilityLabel() == "Wrapped link")
        func tab(reverse: Bool = false) {
            let event = NSEvent.keyEvent(
                with: .keyDown, location: .zero, modifierFlags: reverse ? [.shift] : [], timestamp: 0,
                windowNumber: 0, context: nil, characters: "\t", charactersIgnoringModifiers: "\t",
                isARepeat: false, keyCode: 48)!
            view.keyDown(with: event)
        }
        func check(_ index: Int) {
            precondition(view.accessibilityFocusedUIElement as? NSAccessibilityElement === children[index])
            precondition(children[index].isAccessibilityFocused())
            precondition(!children[1 - index].isAccessibilityFocused())
        }
        tab()
        check(0)
        tab()
        check(1)
        tab(reverse: true)
        check(0)
        tab(reverse: true)
        precondition(!children[0].isAccessibilityFocused())
        tab(reverse: true)
        check(1)
        view.updateReadingOrder()
        precondition(!children[1].isAccessibilityFocused())
    }
}

private func checkPageLoad() {
    var load = PageLoad()
    func record(_ layout: Double, _ paint: Double, _ geometry: Double) {
        load.record(Timings(fetch: 5e9, parse: 5e9, prepare: 5e9, layout: layout * 1e6,
            geometry: geometry * 1e6, queue: 5e9, paint: paint * 1e6))
    }
    record(249, 99, 99)
    load.sample(cpu: nil, bytes: (256 << 20) - 1, at: 0)
    precondition(load.alerts == ("", ""))
    record(250, 100, 100)
    load.sample(cpu: 90, bytes: 256 << 20, at: 1)
    for label in ["Layout", "Paint", "Geometry", "Go RSS"] {
        precondition(load.alerts.warning.contains(label))
    }
    for i in 2...4 { load.sample(cpu: 90, bytes: 0, at: Double(i)) }
    precondition(load.sustainedCPU == 0)
    load.sample(cpu: 90, bytes: 0, at: 5)
    precondition(load.alerts.warning.contains("90%"))
    record(1000, 500, 500)
    record(0, 1, 0)
    load.sample(cpu: 180, bytes: 512 << 20, at: 6)
    load.sample(cpu: 179, bytes: 0, at: 7)
    for i in 8...11 { load.sample(cpu: 180, bytes: 0, at: Double(i)) }
    precondition(load.sustainedCPU == 90)
    load.sample(cpu: 180, bytes: 0, at: 12)
    precondition(load.alerts.warning.isEmpty)
    for label in ["Layout", "Paint", "Geometry", "Go RSS", "180%"] {
        precondition(load.alerts.severe.contains(label))
    }
    load = PageMetrics().load
    precondition(load.alerts == ("", ""))
    for i in [0, 1, 2, 3, 9, 10, 11] { load.sample(cpu: 180, bytes: 0, at: Double(i)) }
    load.sample(cpu: nil, bytes: 0, at: 12)
    for i in 13...16 { load.sample(cpu: 180, bytes: 0, at: Double(i)) }
    precondition(load.sustainedCPU == 0)
}
