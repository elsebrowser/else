import AppKit

extension Smoke {
    static func checkNewTabFocus(_ executable: URL) async throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        let app = Application(directory: directory) { ProcessEngine(executable: executable) }
        app.newWindow(self)
        let parent = app.browsers.first!
        defer { parent.window.close() }
        try await ready(parent)
        precondition(parent.displayedURL == "else:welcome")
        parent.newWindowForTab(nil)
        let tab = app.browsers.last!
        defer { tab.window.close() }
        precondition(tab !== parent)
        func checkSelection() {
            let editor = tab.address.currentEditor() as! NSTextView
            precondition(tab.window.firstResponder === editor)
            precondition(editor.selectedRange() == NSRange(location: 0, length: editor.string.utf16.count))
        }
        checkSelection()
        try await ready(tab)
        precondition(tab.displayedURL == "else:favourites")
        checkSelection()
        tab.openAddress("else:about")
        let about = try await ready(tab)
        (about.forms.view(named: "else:help") as! NSButton).performClick(nil)
        let manual = try await ready(tab)
        let topics = manual.forms.views.values.compactMap { $0 as? NSButton }
        precondition(topics.count == 10)
        (manual.forms.view(named: "else:help/tabs") as! NSButton).performClick(nil)
        let tabs = try await ready(tab)
        precondition(tab.displayedURL == "else:help/tabs")
        (tabs.forms.view(named: "else:help/compatibility") as! NSButton).performClick(nil)
        try await ready(tab)
        precondition(tab.displayedURL == "else:help/compatibility")
        tab.openAddress("else:commands")
        let help = try await ready(tab)
        precondition(tab.displayedURL == "else:commands")
        for command in BrowserCommand.allCases {
            precondition(help.text.string.contains(command.name), "Missing help for \(command.name)")
        }
    }

    @discardableResult
    static func ready(_ browser: Browser, file: StaticString = #fileID, line: UInt = #line) async throws -> PageView {
        // A sleeping Mac must not consume the helper's rendering deadline.
        let deadline = SuspendingClock.now + .seconds(10)
        while (browser.loading || browser.tileTask != nil || browser.motion.framing) && SuspendingClock.now < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }
        guard !browser.loading, browser.tileTask == nil, browser.displayed == browser.generation,
            let view = browser.scroll.documentView as? PageView
        else {
            fatalError("No rendered page (loading \(browser.loading), tiles pending \(browser.tileTask != nil), " +
                       "displayed \(browser.displayed), generation \(browser.generation), status \(browser.status.stringValue))",
                       file: file, line: line)
        }
        if browser.tiled {
            guard let surface = view.tiles else { fatalError("Missing tile layers") }
            precondition(!surface.visible.isEmpty && surface.missing == nil)
            precondition(surface.visible == surface.layoutInfo.visible(in: view.visibleRect) + surface.layoutInfo.fixedKeys)
            precondition(view.image == nil && view.region == .zero)
        }
        return view
    }

    // The opening frame has no text runs. Wait for the animated link before
    // checking the welcome page's final text and accessibility geometry.
    static func welcomeReady(_ browser: Browser) async throws -> PageView {
        let view = try await ready(browser)
        let deadline = SuspendingClock.now + .seconds(20)
        while !view.text.string.contains("Join us on GitHub") && SuspendingClock.now < deadline {
            try await Task.sleep(for: .milliseconds(50))
        }
        return try await ready(browser)
    }

    // Backing scale changes should repaint the same layout without adding a history entry.
    static func checkScaleChange(_ executable: URL) async throws {
        let engine = ProcessEngine(executable: executable)
        defer { engine.close() }
        var first: Data?
        for scale in [1, 2, 1] {
            let request = Request(
                pixelsOnly: first != nil, top: 400, viewport: 100, generation: 1,
                url: "else:welcome", width: 480, scale: scale)
            guard case .rgba(let pixels, let frame) = try await engine.load(request) else {
                fatalError("Expected page pixels")
            }
            precondition(frame.width == 480 * scale && frame.height == 300 * scale && frame.top == 300)
            precondition(!frame.back && !frame.forward)
            if let first {
                precondition(frame.runs == nil && frame.links == nil)
                if scale == 1 { precondition(first == pixels) }
            } else {
                first = pixels
            }
        }
    }

    static func checkPanelLayout(_ browser: Browser) async throws {
        browser.toggleDeveloperPanel(self)
        let panel = browser.panel!
        panel.sampleWhileVisible(true)
        let header = panel.subviews.compactMap { $0 as? NSStackView }.first!
        let tabs = header.arrangedSubviews.compactMap { $0 as? NSSegmentedControl }.first!
        let content = browser.window.contentView!
        content.layoutSubtreeIfNeeded()
        let initialHeight = panel.bounds.height
        let pageHeight = browser.scroll.frame.height
        let tabOffset = panel.bounds.height - tabs.convert(tabs.bounds, to: panel).maxY

        let savedLoad = browser.metrics.load
        browser.metrics.load = PageLoad()
        browser.metrics.load.record(Timings(fetch: 0, parse: 0, prepare: 0, layout: 1e9, geometry: 0, paint: 1e8))
        panel.pageChanged()
        content.layoutSubtreeIfNeeded()
        let performance = panel.subviews.flatMap { $0.subviews }.compactMap { $0 as? NSScrollView }.first!
        let labels = performance.documentView!.subviews.compactMap { $0 as? NSTextField }
        precondition(labels.contains { $0.stringValue.contains("Layout 1000 ms") && $0.frame.height > 0 })
        precondition(labels.contains { $0.stringValue.contains("Paint 100 ms") && $0.frame.height > 0 })
        browser.metrics.load = savedLoad
        panel.pageChanged()

        func checkTabs() {
            // Network's short details pane is also used by the full-height inspectors.
            for title in ["Network", "Source", "DOM", "Styles", "Network", "Performance"] {
                tabs.selectedSegment = (0..<tabs.segmentCount).first { tabs.label(forSegment: $0) == title }!
                tabs.sendAction(tabs.action, to: tabs.target)
                content.layoutSubtreeIfNeeded()
                let strip = tabs.convert(tabs.bounds, to: panel)
                precondition(panel.bounds.height - strip.maxY == tabOffset, "Shifted tabs on \(title)")
                if title == "Performance" { continue }
                let panes = panel.subviews.flatMap { $0.subviews }.compactMap { $0 as? NSScrollView }
                precondition(panes.count == (title == "Source" ? 1 : 2))
                for pane in panes.prefix(title == "Network" ? 1 : panes.count) {
                    precondition(strip.minY - pane.convert(pane.bounds, to: panel).maxY == 7, "Gap on \(title)")
                }
            }
        }

        func drag(_ delta: CGFloat) {
            let point = panel.convert(NSPoint(x: panel.bounds.midX, y: panel.bounds.maxY - 2), to: nil)
            let divider = content.hitTest(content.convert(point, from: nil))!
            func mouse(_ type: NSEvent.EventType, _ y: CGFloat) -> NSEvent {
                NSEvent.mouseEvent(
                    with: type, location: NSPoint(x: point.x, y: y), modifierFlags: [], timestamp: 0,
                    windowNumber: browser.window.windowNumber, context: nil, eventNumber: 0,
                    clickCount: 1, pressure: 1)!
            }
            divider.mouseDown(with: mouse(.leftMouseDown, point.y))
            divider.mouseDragged(with: mouse(.leftMouseDragged, point.y + delta))
            divider.mouseUp(with: mouse(.leftMouseUp, point.y + delta))
        }

        browser.viewSource(self)
        let toggle = header.arrangedSubviews.compactMap { $0 as? NSButton }.first { $0.title == "Original" }!
        let source = panel.subviews.flatMap { $0.subviews }.compactMap { ($0 as? NSScrollView)?.documentView as? NSTextView }.first!
        for original in [false, true, false] {
            if original != (toggle.state == .on) { toggle.performClick(nil) }
            let deadline = SuspendingClock.now + .seconds(5)
            while !source.string.contains("<!doctype html>") && SuspendingClock.now < deadline {
                try await Task.sleep(for: .milliseconds(10))
            }
            precondition(source.string.contains(original ? "\n<header>" : "\n    <header>"))
            let storage = source.textStorage!
            func color(_ token: String) -> NSColor {
                let range = (source.string as NSString).range(of: token)
                return storage.attribute(.foregroundColor, at: range.location, effectiveRange: nil) as! NSColor
            }
            precondition(color("<html") != color("lang=") && color("lang=") != color("\"en\""))
            precondition(color("p {") != color("max-width") && color("max-width") != color("32em"))
        }
        func show(_ title: String, containing token: String) async throws {
            tabs.selectedSegment = (0..<tabs.segmentCount).first { tabs.label(forSegment: $0) == title }!
            tabs.sendAction(tabs.action, to: tabs.target)
            let deadline = SuspendingClock.now + .seconds(5)
            while !source.string.contains(token) && SuspendingClock.now < deadline {
                try await Task.sleep(for: .milliseconds(10))
            }
            precondition(source.string.contains(token))
        }
        try await show("DOM", containing: "<body")
        let selected = panel.tree.selected!
        let cell = panel.tree.outlineView(panel.tree.outline, viewFor: nil, item: selected) as! NSTableCellView
        let label = cell.textField!
        let styled = label.attributedStringValue
        precondition(styled.attribute(.foregroundColor, at: 0, effectiveRange: nil) as? NSColor == SourcePalette.sage)
        cell.backgroundStyle = .emphasized
        precondition(label.textColor == .alternateSelectedControlTextColor)
        cell.backgroundStyle = .normal
        precondition(label.attributedStringValue.isEqual(to: styled))
        try await show("Styles", containing: "display:")
        precondition(panel.tree.selected === selected)
        let css = source.textStorage!
        let property = (css.string as NSString).range(of: "display:").location
        precondition(css.attribute(.foregroundColor, at: property, effectiveRange: nil) as? NSColor == SourcePalette.plum)
        precondition(css.attribute(.foregroundColor, at: property + 9, effectiveRange: nil) as? NSColor == SourcePalette.spruce)
        checkTabs()
        drag(120)
        precondition(panel.bounds.height == initialHeight + 120 && browser.scroll.frame.height == pageHeight - 120)
        checkTabs()
        let originalSize = content.bounds.size
        browser.window.setContentSize(NSSize(width: originalSize.width, height: 340))
        content.layoutSubtreeIfNeeded()
        precondition(content.bounds.height == 340 && browser.scroll.frame.height > 0)
        precondition(panel.bounds.height < initialHeight + 120)
        browser.window.setContentSize(originalSize)
        content.layoutSubtreeIfNeeded()
        precondition(panel.bounds.height == initialHeight + 120)
        drag(-60)
        precondition(panel.bounds.height == initialHeight + 60)
        browser.toggleDeveloperPanel(self)
        content.layoutSubtreeIfNeeded()
        browser.toggleDeveloperPanel(self)
        precondition(browser.panel?.bounds.height == initialHeight + 60)
        browser.toggleDeveloperPanel(self)
        content.layoutSubtreeIfNeeded()
    }

    static func checkPicker(_ browser: Browser, view: PageView) async throws {
        let generation = browser.generation
        browser.toggleDeveloperPanel(self)
        let panel = browser.panel!
        panel.sampleWhileVisible(true)  // The test window is deliberately hidden.
        browser.pickElement(self)
        for percent in [125, 90] {
            while browser.zoom * 100 < CGFloat(percent) { browser.zoomIn(self) }
            while browser.zoom * 100 > CGFloat(percent) { browser.zoomOut(self) }
            try await ready(browser)
            let link = view.links[0].rect
            view.scrollToVisible(link)
            try await ready(browser)
            let point = NSPoint(x: link.midX, y: link.midY)
            func mouse(_ type: NSEvent.EventType) -> NSEvent {
                NSEvent.mouseEvent(
                    with: type, location: view.convert(point, to: nil), modifierFlags: [], timestamp: 0,
                    windowNumber: browser.window.windowNumber, context: nil, eventNumber: 0,
                    clickCount: 1, pressure: 1)!
            }
            let deadline = SuspendingClock.now + .seconds(5)
            repeat {
                try await Task.sleep(for: .milliseconds(10))
                if panel.picking { view.mouseMoved(with: mouse(.mouseMoved)) }
            } while view.highlight.isEmpty && SuspendingClock.now < deadline
            precondition(view.highlight.contains { $0.bounds.rect.contains(point) }, "Missing or stale link highlight")
            if percent == 125 {
                precondition(panel.picking)
                // A parent element under the stationary cursor can also
                // enclose the link. Compare the highlighted nodes, not overlap.
                let linkNodes = view.highlight.map(\.node)
                let origin = view.visibleRect.origin
                let stationary = mouse(.mouseMoved).locationInWindow
                view.scroll(.zero)
                let moved = view.convert(stationary, from: nil)
                precondition(!link.contains(moved), "Scroll did not move the cursor off the link")
                panel.updateHover(at: stationary)
                precondition(view.highlight.map(\.node) != linkNodes, "Picker kept the link after scrolling away")
                view.scroll(origin)
                panel.updateHover(at: stationary)
                precondition(view.highlight.map(\.node) == linkNodes, "Picker did not restore the link after scrolling back")
                view.keyDown(with: NSEvent.keyEvent(
                    with: .keyDown, location: .zero, modifierFlags: [], timestamp: 0,
                    windowNumber: browser.window.windowNumber, context: nil, characters: "\u{1b}",
                    charactersIgnoringModifiers: "\u{1b}", isARepeat: false, keyCode: 53)!)
                precondition(!panel.picking && view.highlight.isEmpty)
                browser.pickElement(self)
                view.mouseDown(with: mouse(.leftMouseDown))
                view.mouseUp(with: mouse(.leftMouseUp))
                precondition(!panel.picking && browser.generation == generation)
                precondition(panel.tree.selected?.entry.label.hasPrefix("<a ") == true)
            }
        }
        let linkID = panel.tree.selected!.id
        panel.tree.select(0)
        precondition(view.highlight.isEmpty)
        panel.tree.select(linkID)
        precondition(!view.highlight.isEmpty)
        browser.toggleDeveloperPanel(self)
        precondition(view.highlight.isEmpty)
        browser.window.contentView?.layoutSubtreeIfNeeded()
        browser.actualSize(self)
        try await ready(browser)
    }

    // Exercise the real toolbar and scroll view without showing or activating a window.
    static func checkWindow(_ executable: URL, tiled: Bool) async throws {
        let browser = Browser(engine: ProcessEngine(executable: executable), tiled: tiled)
        let other = Browser(engine: ProcessEngine(executable: executable), tiled: tiled)
        defer { other.window.close() }
        let screen = NSScreen.main?.visibleFrame.size ?? NSSize(width: 1312, height: 1024)
        let initial = NSSize(width: min(1312, screen.width), height: min(1024, screen.height))
        precondition(browser.window.frame.size == initial, "Unexpected window size \(browser.window.frame)")
        let dimensions = "\(Int(initial.width)) × \(Int(initial.height))"
        precondition(browser.sizeLabel.stringValue == dimensions)
        browser.submit(self)
        other.submit(self)
        let view = try await welcomeReady(browser)
        try await ready(other)
        let otherPID = other.engine.processID!
        precondition(browser.engine.processID == otherPID)
        precondition(!browser.window.isVisible && browser.window.title.contains("Welcome to Else"))
        let toolbar = browser.window.toolbar!.items
        let formats = toolbar.first { $0.label == "Format" }!.view as! NSPopUpButton
        precondition(!formats.isHidden && formats.titleOfSelectedItem == "HTML")
        precondition(toolbar.firstIndex { $0.itemIdentifier == .flexibleSpace }! < toolbar.firstIndex { $0.label == "Format" }!)
        let initialWidth = browser.window.frame.width
        let originalStatus = browser.status.stringValue
        browser.status.stringValue = "https://example.org/?" + String(repeating: "tracking=abc&", count: 80)
        browser.window.contentView!.layoutSubtreeIfNeeded()
        precondition(browser.window.frame.width == initialWidth)
        precondition(browser.status.frame.width > 0 && browser.status.frame.width < initialWidth)
        precondition(browser.status.intrinsicContentSize.width <= initialWidth)
        func checkFooter() {
            let size = browser.sizeLabel
            let zoom = browser.zoomButton
            let footer = size.superview!
            precondition(size.window === browser.window && zoom.window === browser.window)
            precondition(size.visibleRect.width >= size.intrinsicContentSize.width)
            precondition(zoom.visibleRect.width >= zoom.intrinsicContentSize.width)
            precondition(size.frame.maxX < zoom.frame.minX && zoom.frame.maxX == footer.bounds.maxX)
        }
        checkFooter()
        browser.status.stringValue = originalStatus

        let wideHeight = view.frame.height
        let children = view.accessibilityChildren() as! [NSAccessibilityElement]
        func screenFrame(_ rect: NSRect) -> NSRect {
            browser.window.convertToScreen(view.convert(rect, to: nil))
        }
        let firstRun = view.text.spans[0].run.rect
        precondition(children[0].accessibilityFrame().contains(screenFrame(firstRun)))
        precondition(children.last?.accessibilityFrame() == screenFrame(view.links[0].rect))
        let lines = children.compactMap { $0.accessibilityValue() as? String }
        precondition(lines.first == "Else Browser")
        precondition(lines[1].hasPrefix("It’s time to try"))
        precondition(children.last?.accessibilityRole() == .link)
        precondition(children.last?.accessibilityLabel() == "Join us on GitHub")

        try await checkPanelLayout(browser)
        try await checkPicker(browser, view: view)
        let originalLink = view.links[0].rect
        let generation = browser.generation
        let contentWidth = browser.scroll.contentSize.width
        for percent in [110, 125, 150, 125, 110, 100, 90, 80] {
            if CGFloat(percent) / 100 > browser.zoom { browser.zoomIn(self) } else { browser.zoomOut(self) }
            try await ready(browser)
            precondition(browser.zoom == CGFloat(percent) / 100 && other.zoom == 1)
            precondition(browser.sizeLabel.stringValue == dimensions)
            precondition(browser.generation == generation && browser.button("Back")?.isEnabled == false)
            precondition(view.frame.width == browser.scroll.contentSize.width)
            precondition(abs(view.bounds.width * browser.zoom - view.frame.width) < 0.01)
            precondition(view.find("Join us on GitHub"))
            try await ready(browser)
            let zoomed = view.accessibilityChildren() as! [NSAccessibilityElement]
            let actual = zoomed.last!.accessibilityFrame()
            let expected = screenFrame(view.links[0].rect)
            precondition(abs(actual.midX - expected.midX) < 0.01 && abs(actual.midY - expected.midY) < 0.01)
            precondition(abs(actual.width - expected.width) < 0.01 && abs(actual.height - expected.height) < 0.01)
            precondition(view.visibleRect.intersects(view.links[0].rect))
        }
        // Rapid changes coalesce, stop at the limits and never affect the other tab.
        for _ in 0..<15 { browser.zoomOut(self) }
        try await ready(browser)
        precondition(browser.zoom == 0.5 && view.bounds.width == contentWidth * 2)
        for _ in 0..<15 { browser.zoomIn(self) }
        try await ready(browser)
        precondition(browser.zoom == 4 && view.bounds.width == contentWidth / 4)
        precondition(view.find("Join us on GitHub"))
        try await ready(browser)
        precondition((tiled || view.region.intersects(view.visibleRect)) && view.visibleRect.minY > 0)
        precondition(browser.zoomButton.title == "400%")
        browser.zoomButton.performClick(nil)
        try await ready(browser)
        precondition(browser.zoomButton.title == "100%")
        precondition(browser.zoom == 1 && view.frame.height == wideHeight)
        precondition(view.links[0].rect == originalLink)
        view.scroll(.zero)

        // Use a short viewport so the offline article extends beyond the prefetched rows.
        browser.window.minSize = NSSize(width: 480, height: 170)
        for width in [720, 900, 480] {
            browser.window.setContentSize(NSSize(width: width, height: 200))
            browser.window.contentView?.layoutSubtreeIfNeeded()
            checkFooter()
            precondition(browser.sizeLabel.stringValue == "\(width) × \(Int(browser.window.frame.height))")
        }
        try await ready(browser)
        precondition(view.frame.width == browser.scroll.contentSize.width && view.frame.height > browser.scroll.contentSize.height)
        if !tiled {
            precondition(view.image?.size.width == view.frame.width)
            precondition(view.region.height < view.frame.height)
        }
        // Reverse direction before the helper can return the bottom of the document.
        view.scroll(NSPoint(x: 0, y: view.frame.height))
        precondition(tiled ? browser.tileTask != nil : browser.loading)
        view.scroll(.zero)
        try await ready(browser)
        if !tiled { precondition(view.region.contains(browser.scroll.documentVisibleRect), "Stale scroll region") }
        precondition(view.find("Join us on GitHub"))
        try await ready(browser)
        precondition(browser.scroll.documentVisibleRect.minY > 0)
        let link = view.links[0]
        let resized = view.accessibilityChildren() as! [NSAccessibilityElement]
        precondition(resized.last?.accessibilityFrame() == screenFrame(link.rect))
        let point = NSPoint(x: link.rect.midX, y: link.rect.midY)
        precondition(view.visibleRect.contains(point))
        func mouse(_ type: NSEvent.EventType, dx: CGFloat = 0) -> NSEvent {
            var location = view.convert(point, to: nil)
            location.x += dx
            return NSEvent.mouseEvent(
                with: type, location: location, modifierFlags: [], timestamp: 0,
                windowNumber: browser.window.windowNumber, context: nil, eventNumber: 0,
                clickCount: 1, pressure: 1)!
        }
        view.resetCursorRects()
        view.mouseMoved(with: mouse(.mouseMoved))
        precondition(browser.status.stringValue == "https://github.com/elsebrowser/else")
        // Redirect the fixture link locally so the click never needs the network.
        view.links = [Run(Bounds: link.Bounds, Text: "else:welcome", group: 1, ends: nil)]
        // A selection drag stays cancelled even if it ends back on the link.
        let beforeDrag = browser.generation
        view.mouseDown(with: mouse(.leftMouseDown))
        view.mouseDragged(with: mouse(.leftMouseDragged, dx: 12))
        view.mouseUp(with: mouse(.leftMouseUp))
        precondition(browser.generation == beforeDrag)
        // Motion before the press and a little sideways drift still make a click.
        view.mouseMoved(with: mouse(.mouseMoved, dx: -20))
        view.mouseDown(with: mouse(.leftMouseDown))
        view.mouseDragged(with: mouse(.leftMouseDragged, dx: 2))
        view.mouseUp(with: mouse(.leftMouseUp, dx: 2))
        try await ready(browser)
        precondition(browser.button("Back")?.isEnabled == true)
        precondition(other.button("Back")?.isEnabled == false)
        func arrow(_ code: UInt16, _ flags: NSEvent.ModifierFlags = .command) -> Bool {
            let key = code == 123 ? "\u{f702}" : "\u{f703}"
            let event = NSEvent.keyEvent(
                with: .keyDown, location: .zero, modifierFlags: flags.union([.function, .numericPad]),
                timestamp: 0, windowNumber: browser.window.windowNumber, context: nil,
                characters: key, charactersIgnoringModifiers: key, isARepeat: false, keyCode: code)!
            return browser.window.performKeyEquivalent(with: event)
        }
        precondition(browser.window.makeFirstResponder(view))
        precondition(!arrow(123, []))
        precondition(!arrow(123, [.command, .shift]))
        precondition(arrow(123))
        try await ready(browser)
        precondition(browser.button("Forward")?.isEnabled == true)
        precondition(arrow(124))
        try await ready(browser)
        precondition(browser.button("Back")?.isEnabled == true)
        browser.window.close()
        precondition(browser.engine.processID == nil && other.engine.processID == otherPID)
        let otherPage = try await ready(other)
        precondition(other.window.makeFirstResponder(otherPage))
        other.reload(self)
        if tiled { precondition(other.window.firstResponder === other.window) }
        let reloaded = try await ready(other)
        precondition(other.window.firstResponder === reloaded)
        precondition(other.engine.processID == otherPID && other.button("Back")?.isEnabled == false)
        let bar = other.loadBar
        precondition(!bar.active && bar.fraction == 1)
        other.reload(self)
        let start = bar.fraction
        bar.received(1)
        let first = bar.fraction
        bar.received(6)
        precondition(bar.active && start < first && first < bar.fraction && bar.fraction < 0.9)
        other.stop(self)
        try await ready(other)
        precondition(other.window.firstResponder === reloaded)
        precondition(!bar.active && bar.isHidden && other.status.stringValue == "Stopped")
        other.address.stringValue = "https://bad\naddress"
        other.submit(self)
        let deadline = SuspendingClock.now + .seconds(5)
        while other.loading && SuspendingClock.now < deadline {
            try await Task.sleep(for: .milliseconds(5))
        }
        precondition(other.window.title == "Page unavailable" && !bar.active && bar.isHidden)
    }
}
