import AppKit

// Turns a trackpad pinch into whole zoom steps as the fingers move.
// The first step comes quickly and each later step in a gesture needs more travel.
struct PinchZoom {
    private var travel: CGFloat = 0
    private var taken = 0
    private var threshold: CGFloat { min(0.2, 0.04 + 0.05 * CGFloat(taken)) }

    mutating func steps(_ magnification: CGFloat, began: Bool = false) -> Int {
        if began { (travel, taken) = (0, 0) }
        travel += magnification
        var steps = 0
        while abs(travel) >= threshold {
            let direction = travel > 0 ? 1 : -1
            travel -= CGFloat(direction) * threshold
            steps += direction
            taken += 1
        }
        return steps
    }
}

// Keep short pages at the top and measure scroll offsets from the first line.
final class PageView: NSView {
    let forms = FormViews()
    var image: NSImage?
    var region = NSRect.zero
    var highlight: [ElementBox] = [] { didSet { invalidateOverlay() } }
    private let overlay = PageOverlay()
    private var pinnedChildren: [(NSAccessibilityElement, CGRect)] = []
    private var selectingFixed = false
    private var fixedText: [Run] = []
    private var fixedLinks: [Run] = []
    var cursors: [Run] = []
    private var fixedCursors: [Run] = []
    private var shown = ""
    private var sticky: StickyRange?
    private var bands: [StickyBand] { tiles?.layoutInfo.bands ?? [] }

    private func translation(_ rect: CGRect) -> CGFloat {
        let band = bands.first { rect.midY >= CGFloat($0.top) && rect.midY < CGFloat($0.top + $0.height) }
        return band?.offset(visibleRect.minY) ?? offset
    }

    private var offset: CGFloat { sticky?.origin(scroll: visibleRect.minY) ?? visibleRect.minY }

    private var scrollers: [ScrollBox] = []
    private var fixedScrollers: [ScrollBox] = []
    private(set) var offsets: [Int: Run.Point] = [:]
    private(set) var offsetPending = false

    // A gesture keeps scrolling what it started on, even past its end.
    private enum ScrollTarget { case undecided, page, box(Int) }
    private var scrollTarget = ScrollTarget.undecided
    private var scrollRemainder = CGPoint.zero

    // A box moved back to its start still has an offset, as scripts may have
    // left it somewhere else.
    func setScrollers(_ boxes: [ScrollBox], fixed: [ScrollBox], newPage: Bool = false) {
        scrollers = boxes
        fixedScrollers = fixed
        let moved = newPage ? [:] : offsets
        offsets.removeAll(keepingCapacity: true)
        for box in boxes + fixed where box.offset != .zero || moved[box.id] != nil { offsets[box.id] = box.offset }
        offsetPending = false
    }

    private func move(_ box: ScrollBox, by x: Int, _ y: Int) -> Bool {
        let old = offsets[box.id] ?? .zero
        let next = Run.Point(
            X: max(box.min.X, min(box.max.X, old.X + x)), Y: max(box.min.Y, min(box.max.Y, old.Y + y)))
        if next == old { return false }
        offsets[box.id] = next
        offsetPending = true
        return true
    }

    // Returns the box that moved. Inner boxes come before those around them.
    func scrollBox(at point: CGPoint, by x: Int, _ y: Int) -> Int? {
        let pinned = foregroundPoint(point)
        let boxes = fixedScrollers.filter { $0.bounds.rect.contains(pinned) }
        return (boxes + scrollers.filter { $0.bounds.rect.contains(point) }).first { move($0, by: x, y) }?.id
    }

    private var pinch = PinchZoom()

    override func magnify(with event: NSEvent) {
        let steps = pinch.steps(event.magnification, began: event.phase == .began)
        if steps != 0 { browser?.zoom(by: steps) }
    }

    override func scrollWheel(with event: NSEvent) {
        // Mouse wheels have no phases, so each turn chooses again.
        let gesture = event.phase != [] || event.momentumPhase != []
        if !gesture || event.phase == .began || event.phase == .mayBegin {
            scrollTarget = .undecided
            scrollRemainder = .zero
        }
        guard let browser else { return super.scrollWheel(with: event) }
        var x = event.scrollingDeltaX
        var y = event.scrollingDeltaY
        if event.modifierFlags.contains(.shift) && x == 0 { (x, y) = (y, 0) }
        if abs(x) > abs(y) { y = 0 } else { x = 0 }
        let step = (event.hasPreciseScrollingDeltas ? 1.0 : 24.0) / browser.zoom
        scrollRemainder.x -= x * step
        scrollRemainder.y -= y * step
        let whole = CGPoint(x: scrollRemainder.x.rounded(.towardZero), y: scrollRemainder.y.rounded(.towardZero))
        let (dx, dy) = (Int(whole.x), Int(whole.y))
        switch scrollTarget {
        case .page:
            return super.scrollWheel(with: event)
        case .box(let id):
            scrollRemainder.x -= whole.x
            scrollRemainder.y -= whole.y
            if let box = (fixedScrollers + scrollers).first(where: { $0.id == id }), move(box, by: dx, dy) {
                browser.boxScrolled(self)
            }
        case .undecided:
            // A gesture starts with events that hardly move.
            if gesture && dx == 0 && dy == 0 { return super.scrollWheel(with: event) }
            guard let id = scrollBox(at: convert(event.locationInWindow, from: nil), by: dx, dy) else {
                scrollTarget = .page
                return super.scrollWheel(with: event)
            }
            scrollTarget = .box(id)
            scrollRemainder.x -= whole.x
            scrollRemainder.y -= whole.y
            browser.boxScrolled(self)
        }
    }

    func setGeometry(_ frame: Frame, newPage: Bool) {
        setScrollers(frame.scrollers ?? [], fixed: frame.fixedLayer?.scrollers ?? [], newPage: newPage)
        sticky = frame.fixedLayer?.sticky
        imageRegions = frame.imageRegions ?? []
        fixedImageRegions = frame.fixedLayer?.imageRegions ?? []
        links = frame.links ?? []
        cursors = frame.cursors ?? []
        fixedCursors = frame.fixedLayer?.cursors ?? []
        var runs = frame.runs ?? []
        let pageRuns = runs.count  // at least as many as there are groups
        fixedText = frame.fixedLayer?.runs ?? []
        fixedLinks = frame.fixedLayer?.links ?? []
        if let fg = frame.fixedLayer {
            let base = links.count
            for var link in fg.links ?? [] {
                link.fixed = true
                link.group = (link.group ?? 1) + base
                links.append(link)
            }
            for var run in fg.runs ?? [] {
                run.fixed = true
                run.group = run.group.map { $0 + pageRuns }
                runs.append(run)
            }
        }
        if newPage { pressed = nil }
        let updated = PageText(runs)
        // A relayout while dragging or using the menu need not discard a selection.
        let keep = !newPage && hasSelection && text.string.isEqual(to: updated.string as String)
        let previous = selection
        text = updated
        if keep { selection = previous }
    }

    private func parentFrame(_ box: CGRect) -> CGRect {
        let origin = convert(bounds, to: nil).origin
        return convert(box, to: nil).offsetBy(dx: -origin.x, dy: -origin.y)
    }

    func pinForeground() {
        if let backdrop = tiles?.backdrop, backdrop.frame.minY != visibleRect.minY {
            backdrop.setFrameOrigin(CGPoint(x: 0, y: visibleRect.minY))
        }
        guard let plane = tiles?.foreground else { return }
        tiles?.moveBands(to: visibleRect.minY)
        let y = offset
        guard plane.frame.minY != y else { return }
        plane.setFrameOrigin(CGPoint(x: 0, y: y))
        for (child, box) in pinnedChildren {
            child.setAccessibilityFrameInParentSpace(parentFrame(box.offsetBy(dx: 0, dy: translation(box))))
        }
        invalidateOverlay()
        window?.invalidateCursorRects(for: self)
    }

    private func box(_ run: Run) -> CGRect {
        run.fixed == true ? run.rect.offsetBy(dx: 0, dy: translation(run.rect)) : run.rect
    }

    func foregroundPoint(_ point: CGPoint) -> CGPoint {
        if bands.isEmpty { return CGPoint(x: point.x, y: point.y - offset) }
        for band in bands {
            let y = point.y - band.offset(visibleRect.minY)
            if y >= CGFloat(band.top), y < CGFloat(band.top + band.height) {
                return CGPoint(x: point.x, y: y)
            }
        }
        // Gaps between translated bars must pass through to the document.
        return CGPoint(x: point.x, y: -1)
    }

    private func onForeground(_ point: CGPoint) -> Bool {
        guard let tiles, tiles.foreground != nil else { return false }
        let local = foregroundPoint(point)
        return tiles.painted(at: local)
            || fixedLinks.contains { $0.rect.contains(local) }
            || fixedText.contains { $0.rect.contains(local) }
    }

    override func hitTest(_ point: NSPoint) -> NSView? {
        let hit = super.hitTest(point)
        if let hit, hit !== self, forms.ignoresMouse(hit) { return self }
        guard let plane = tiles?.foreground, let hit, hit !== self, !hit.isDescendant(of: plane),
            onForeground(convert(point, from: superview)) else { return hit }
        return self
    }
    var tiles: TileSurface? {
        didSet {
            oldValue?.backdrop?.removeFromSuperview()
            oldValue?.foreground?.removeFromSuperview()
            oldValue?.removeFromSuperview()
            overlay.removeFromSuperview()
            if let tiles {
                addSubview(tiles, positioned: .below, relativeTo: nil)
                if let backdrop = tiles.backdrop { addSubview(backdrop, positioned: .below, relativeTo: tiles) }
                if let plane = tiles.foreground { addSubview(plane) }
                overlay.setAccessibilityElement(false)
                addSubview(overlay)
                invalidateOverlay()
            }
        }
    }

    func invalidateOverlay() {
        guard tiles != nil else { needsDisplay = true; return }
        overlay.isHidden = highlight.isEmpty && focused == nil && selection.length == 0
        if !overlay.isHidden {
            overlay.frame = visibleRect
            overlay.bounds = visibleRect
            overlay.needsDisplay = true
        }
    }

    private var picker: DeveloperPanel? {
        guard let panel = browser?.panel, panel.picking else { return nil }
        return panel
    }
    override func draw(_ dirtyRect: NSRect) {
        image?.draw(in: region, from: .zero, operation: .copy, fraction: 1, respectFlipped: true, hints: nil)
        if tiles == nil { drawOverlay(dirtyRect) }
    }

    func drawOverlay(_ dirtyRect: NSRect) {
        for box in highlight {
            let border = box.bounds.rect
            let dy = box.fixed == true ? translation(border) : 0
            func shade(_ rect: CGRect, _ color: NSColor, excluding inner: CGRect = .zero) {
                let outer = rect.offsetBy(dx: 0, dy: dy)
                guard outer.intersects(dirtyRect) else { return }
                let path = NSBezierPath(rect: outer)
                let hole = outer.intersection(inner.offsetBy(dx: 0, dy: dy))
                if !hole.isEmpty {
                    path.windingRule = .evenOdd
                    path.appendRect(hole)
                }
                color.withAlphaComponent(0.35).setFill()
                path.fill()
            }
            if let model = box.model {
                shade(model.margin.rect, .systemOrange, excluding: border)
                shade(border, .systemYellow, excluding: model.padding.rect)
                shade(model.padding.rect, .systemGreen, excluding: model.content.rect)
                shade(model.content.rect, .systemBlue)
            } else {
                shade(border, .systemBlue)
            }
        }
        if let focused, window?.firstResponder === self {
            NSColor.keyboardFocusIndicatorColor.setStroke()
            for link in links where link.group == focused {
                NSBezierPath(rect: box(link).insetBy(dx: -1, dy: -1)).stroke()
            }
        }
        if selection.length > 0 {
            NSColor.selectedTextBackgroundColor.withAlphaComponent(0.55).setFill()
            let rects = text.highlights(selection, in: dirtyRect, includingInert: selection == found, translation: translation)
            NSGraphicsContext.current?.cgContext.fill(rects)
        }
    }
    override var isFlipped: Bool { true }

    weak var browser: Browser?
    var imageRegions: [Run.Box] = []
    var fixedImageRegions: [Run.Box] = []
    var links: [Run] = []

    override func menu(for event: NSEvent) -> NSMenu? {
        contextMenu(at: convert(event.locationInWindow, from: nil))
    }
    // AppKit's focus getter is nonisolated. Only access the link on the main thread.
    nonisolated(unsafe) private weak var focusedLink: AccessibleLink?
    private var focused: Int? { focusedLink?.group }
    private var childrenForReading: [NSAccessibilityElement] = []

    override var accessibilityFocusedUIElement: Any? {
        if Thread.isMainThread, let focusedLink { return focusedLink }
        return super.accessibilityFocusedUIElement
    }

    private func focusLink(_ group: Int?) {
        guard group != focused else { return }
        focusedLink?.setAccessibilityFocused(false)
        focusedLink = group.flatMap { id in
            childrenForReading.first { ($0 as? AccessibleLink)?.group == id } as? AccessibleLink
        }
        invalidateOverlay()
        if let focusedLink {
            focusedLink.setAccessibilityFocused(true)
            NSAccessibility.post(element: focusedLink, notification: .focusedUIElementChanged)
        } else if window?.firstResponder === self {
            NSAccessibility.post(element: self, notification: .focusedUIElementChanged)
        }
    }

    override func resignFirstResponder() -> Bool {
        guard super.resignFirstResponder() else { return false }
        focusLink(nil)
        return true
    }

    func updateReadingOrder() {
        focusLink(nil)
        setAccessibilityElement(true)
        setAccessibilityRole(.group)
        setAccessibilityLabel("Page")
        var children: [NSAccessibilityElement] = []
        pinnedChildren = []
        var index = 0
        var fixed = false
        var line = ""
        var rect = CGRect.null
        // Accessibility expects points from the bottom left, even for a flipped,
        // zoomed document. Subtract the view origin to stay in parent space.
        func place(_ child: NSAccessibilityElement, _ box: CGRect) {
            if fixed { pinnedChildren.append((child, box)) }
            child.setAccessibilityFrameInParentSpace(parentFrame(box.offsetBy(dx: 0, dy: fixed ? translation(box) : 0)))
        }
        func flush() {
            guard !line.isEmpty else { return }
            let child = NSAccessibilityElement()
            child.setAccessibilityRole(.staticText)
            child.setAccessibilityValue(line)
            child.setAccessibilityParent(self)
            place(child, rect)
            children.append(child)
            line = ""
            rect = .null
        }
        var spanIndex = 0
        func appendText(before link: CGRect?) {
            while spanIndex < text.spans.count {
                let span = text.spans[spanIndex]
                guard (span.run.fixed == true) == fixed else { break }
                let box = span.run.rect
                if let link, box.midY >= link.maxY || (box.midY >= link.minY && box.midX >= link.minX) { break }
                if rect.minY != box.minY { flush() }
                rect = rect.union(box)
                line += (line.isEmpty || span.run.joined == true ? "" : " ") + span.run.Text
                spanIndex += 1
            }
            flush()
        }
        // Both lists follow document order. Merge adjacent fragments of one link.
        while index < links.count {
            let link = links[index]
            if link.fixed == true && !fixed {
                appendText(before: nil)
                fixed = true
            }
            appendText(before: link.rect)
            let child = AccessibleLink()
            child.view = self
            child.group = link.group
            child.destination = link.Text
            child.setAccessibilityParent(self)
            child.setAccessibilityRole(.link)
            child.setAccessibilityURL(URL(string: link.Text))
            var box = link.rect
            var label = ""
            while index < links.count && links[index].group == link.group {
                let part = links[index].rect
                box = box.union(part)
                while spanIndex < text.spans.count {
                    let span = text.spans[spanIndex]
                    if (span.run.fixed == true) != fixed || !part.contains(NSPoint(x: span.run.rect.midX, y: span.run.rect.midY)) { break }
                    label += (label.isEmpty || label.hasSuffix(" ") || span.run.joined == true ? "" : " ") + span.run.Text
                    spanIndex += 1
                }
                label += " "
                index += 1
            }
            label = label.trimmingCharacters(in: .whitespaces)
            child.setAccessibilityLabel(label.isEmpty ? link.Text : label)
            place(child, box)
            children.append(child)
        }
        appendText(before: nil)
        if !fixed {
            fixed = true
            appendText(before: nil)
        }
        childrenForReading = children
        setAccessibilityChildren((children as [Any]) + forms.visible)
    }

    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        // Leave Command-arrows to the field editor when editing text.
        let modifiers = event.modifierFlags.intersection([.command, .option, .control, .shift])
        guard window?.firstResponder === self, let browser, modifiers == .command,
              event.keyCode == 123 || event.keyCode == 124 else {
            return super.performKeyEquivalent(with: event)
        }
        if event.keyCode == 123 { browser.back(self) } else { browser.forward(self) }
        return true
    }

    override func keyDown(with event: NSEvent) {
        // Leave Command combinations to AppKit even if no menu item handled them.
        if event.modifierFlags.contains(.command) {
            super.keyDown(with: event)
            return
        }
        if event.keyCode == 53, let panel = browser?.commandPanel {
            panel.dismiss()
            return
        }
        let heard = browser?.keyPressed(event) ?? false
        switch event.keyCode {
        case 48:
            let reverse = event.modifierFlags.contains(.shift)
            let next =
                reverse
                ? links.last { ($0.group ?? 0) < (focused ?? Int.max) }
                : links.first { ($0.group ?? 0) > (focused ?? 0) }
            if let next {
                if next.fixed != true || !bands.isEmpty { scrollToVisible(box(next).insetBy(dx: 0, dy: -8)) }
                browser?.status.stringValue = next.Text
                focusLink(next.group)
            } else {
                focusLink(nil)
                if let field = reverse ? forms.visible.last : forms.visible.first {
                    field.scrollToVisible(field.bounds)
                    window?.makeFirstResponder(field)
                } else { browser?.focus(self) }
            }
        case 36, 76:
            if let focused, let link = links.first(where: { $0.group == focused }) { browser?.follow(link.Text) }
        case 49, 121: scroll(NSPoint(x: 0, y: visibleRect.maxY))
        case 116: scroll(NSPoint(x: 0, y: visibleRect.minY - visibleRect.height))
        case 115: scroll(.zero)
        case 119: scroll(NSPoint(x: 0, y: bounds.maxY))
        case 53:
            if let picker { picker.cancelPicker() } else { browser?.stop(self) }
        default: if !heard { super.keyDown(with: event) }
        }
    }

    var text = PageText([]) {
        didSet {
            selection = NSRange()
            found = nil
            anchor = nil
        }
    }
    private var selection = NSRange() { didSet { invalidateOverlay() } }
    var hasSelection: Bool { selection.length > 0 }
    var countableText: String { text.forCounting(selection: hasSelection ? selection : nil) }
    // A search also shows matches in text that can't be selected.
    private var found: NSRange?
    private var anchor: Int?

    @objc func copy(_ sender: Any) {
        let chosen = text.selected(selection)
        guard !chosen.isEmpty else { return }
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(chosen, forType: .string)
    }

    override func selectAll(_ sender: Any?) {
        selection = NSRange(location: 0, length: text.string.length)
    }

    func find(_ query: String) -> Bool {
        guard let match = text.find(query, after: NSMaxRange(selection)) else { return false }
        found = match
        selection = match
        if let span = text.spans.first(where: { NSLocationInRange(match.location, $0.range) }) {
            if span.run.fixed != true || !bands.isEmpty { scrollToVisible(box(span.run).insetBy(dx: 0, dy: -20)) }
        }
        return true
    }
    // A hover repaint can replace the link array between down and up.
    private enum LinkPress {
        case pending(NSPoint, String)
        case dragged
    }
    private var pressed: LinkPress?

    var holdingPage: Bool { browser?.scroll.holdingPage == true }
    override var acceptsFirstResponder: Bool { !holdingPage }

    private func link(at event: NSEvent) -> Int? {
        let point = convert(event.locationInWindow, from: nil)
        return linkIndex(at: point)
    }

    func linkIndex(at point: NSPoint) -> Int? {
        let fixed = onForeground(point)
        let local = fixed ? foregroundPoint(point) : point
        return links.lastIndex { ($0.fixed == true) == fixed && $0.inert != true && $0.rect.contains(local) }
    }

    // The page's cursor areas are in the order they were painted, so the last is on top.
    // Returns the CSS name of the cursor at a point.
    func cursor(at point: NSPoint) -> String {
        let fixed = onForeground(point)
        let local = fixed ? foregroundPoint(point) : point
        let kind = (fixed ? fixedCursors : cursors).last { $0.rect.contains(local) }?.Text ?? "auto"
        if kind == "auto", let span = text.span(at: local, fixed: fixed), span.run.inert != true { return "text" }
        return kind
    }

    override func resetCursorRects() {
        guard !holdingPage else { return }
        if picker != nil {
            addCursorRect(visibleRect, cursor: .crosshair)
            return
        }
        // Areas can overlap, which cursor rects don't allow for. Use one for the
        // whole view and change it as the mouse moves.
        guard let window else { return }
        let point = convert(window.mouseLocationOutsideOfEventStream, from: nil)
        shown = visibleRect.contains(point) ? cursor(at: point) : "default"
        addCursorRect(visibleRect, cursor: .css(shown))
    }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        for area in trackingAreas where area.owner === self { removeTrackingArea(area) }
        addTrackingArea(
            NSTrackingArea(
                rect: .zero,
                options: [
                    .inVisibleRect, .activeInKeyWindow,
                    .mouseMoved, .mouseEnteredAndExited,
                ], owner: self))
    }

    override func mouseMoved(with event: NSEvent) {
        guard !holdingPage else { return }
        if let picker {
            picker.updateHover(at: event.locationInWindow)
            return
        }
        browser?.pointerMoved(to: event.locationInWindow, pressed: false)
        if cursor(at: convert(event.locationInWindow, from: nil)) != shown {
            window?.invalidateCursorRects(for: self)
        }
        browser?.status.stringValue = link(at: event).map { links[$0].Text } ?? window?.title ?? ""
    }

    override func mouseExited(with event: NSEvent) {
        guard !holdingPage else { return }
        picker?.pick(at: nil)
        browser?.pointerMoved(to: nil, pressed: false)
        browser?.status.stringValue = window?.title ?? ""
    }

    override func mouseDown(with event: NSEvent) {
        focusLink(nil)
        window?.makeFirstResponder(self)
        let point = convert(event.locationInWindow, from: nil)
        if let picker {
            anchor = nil
            pressed = nil
            picker.pick(at: point, select: true)
            return
        }
        browser?.pointerMoved(to: event.locationInWindow, pressed: true)
        selectingFixed = onForeground(point)
        let local = selectingFixed ? foregroundPoint(point) : point
        pressed = link(at: event).map { .pending(event.locationInWindow, links[$0].Text) }
        let span = text.span(at: local, fixed: selectingFixed)
        // Pressing on text that can't be selected leaves the selection as it was.
        guard span?.run.inert != true else {
            anchor = nil
            return
        }
        anchor = text.position(at: local, fixed: selectingFixed)
        found = nil
        selection = NSRange()
        if let span, event.clickCount == 2 || span.run.group != nil {
            selection = text.widened(span.range)
            if event.clickCount == 2 { pressed = nil }
        }
    }

    override func mouseDragged(with event: NSEvent) {
        browser?.pointerMoved(to: event.locationInWindow, pressed: true)
        if case .pending(let origin, _) = pressed {
            // Measure in window points, independent of page zoom and scrolling.
            let point = event.locationInWindow
            let distance = hypot(point.x - origin.x, point.y - origin.y)
            guard distance >= 4 else { return }
            pressed = .dragged
            browser?.activity.add(.linkDragged, "link press cancelled: dragged \(Int(distance)) pt")
        }
        guard let anchor else { return }
        if !selectingFixed { autoscroll(with: event) }
        let point = convert(event.locationInWindow, from: nil)
        let end = text.position(at: selectingFixed ? foregroundPoint(point) : point, fixed: selectingFixed)
        selection = text.widened(NSRange(location: min(anchor, end), length: abs(end - anchor)))
    }

    override func mouseUp(with event: NSEvent) {
        guard !holdingPage else { return }
        defer { pressed = nil }
        browser?.pointerMoved(to: event.locationInWindow, pressed: false)
        switch pressed {
        case .dragged:
            return
        case .pending(_, let destination):
            guard let index = link(at: event), links[index].Text == destination else {
                browser?.activity.add(.linkCancelled, "link press cancelled: released off the original link")
                return
            }
            if event.modifierFlags.contains(.command) {
                browser?.follow(destination, inNewTab: true)
            } else {
                browser?.clicked { [weak browser] in browser?.follow(destination) }
            }
        case nil:
            if picker == nil && event.clickCount > 0 { browser?.clicked() }
        }
    }
}

private final class AccessibleLink: NSAccessibilityElement {
    weak var view: PageView?
    var group: Int?
    var destination = ""
    override func accessibilityPerformPress() -> Bool {
        Task { @MainActor [weak view, destination] in
            guard let view, !view.holdingPage else { return }
            view.browser?.follow(destination)
        }
        return true
    }
}
