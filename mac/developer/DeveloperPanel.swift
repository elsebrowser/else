import AppKit

@MainActor
final class DeveloperPanel: NSView {
    private enum Tab: String, CaseIterable {
        case performance = "Performance"
        case source = "Source"
        case dom = "DOM"
        case styles = "Styles"
        case network = "Network"
        case console = "Console"
        case media = "Media"
    }
    private weak var browser: Browser?
    private var timer: Timer?
    private var visible = false
    private let viewport = NSTextField(labelWithString: "")
    private let page = Column("Page", labels: ["Startup", "Navigation", "Last request"])
    private let document = Column("Document", labels: ["Fetch", "Parse", "Prepare"])
    private let render = Column("Rendering", labels: ["Layout", "Paint", "Geometry"])
    private let delivery = Column("Delivery", labels: ["Transfer", "Rate", "View update"])
    private let app = Column("AppKit · all tabs", labels: ["CPU", "Resident", "Peak RSS"])
    private let helper = Column("Go · all tabs", labels: ["CPU", "Resident", "Peak RSS"])
    private let tabs = NSSegmentedControl(
        labels: Tab.allCases.map(\.rawValue), trackingMode: .selectOne, target: nil, action: nil)
    private var tab: Tab { Tab.allCases[tabs.selectedSegment] }
    private let original = NSButton(checkboxWithTitle: "Original", target: nil, action: nil)
    private let content = NSView()
    private var contentConstraints: [NSLayoutConstraint] = []
    private let reloadLayout = NSTextField(wrappingLabelWithString: "")
    private let warning = NSTextField(wrappingLabelWithString: "")
    private let severe = NSTextField(wrappingLabelWithString: "")
    private let performance = NSStackView()
    private let performanceScroll = NSScrollView()
    private var frames = DisplayFrames()
    private var stopDisplay: (() -> Void)?
    private let displayFrames = Column("Display · this session", labels: ["Interval", "Longest", "Missed"])
    private let cache = Column("Tiles · this layout", labels: ["Hits", "Misses", "Queue"])
    private let memory = Column("Pixels · all tabs", labels: ["Retained", "In flight", "Peak flight"])
    private let painters = Column("Painters · this tab", labels: ["Painted", "Cancelled", "Peak bytes"])
    private var statsTask: Task<Void, Never>?
    private var sampledPaint: TimeInterval?
    let tree = DOMTree()
    private let picker = NSButton(
        image: NSImage(systemSymbolName: "scope", accessibilityDescription: "Pick element")!,
        target: nil, action: nil)
    private var pageView: PageView? { browser?.scroll.documentView as? PageView }
    private var inspecting: Bool { tab == .dom || tab == .styles }
    private var boxTask: Task<Void, Never>?
    private var boxes: [ElementBox] = []
    private var highlighted: Int?
    private var selection: Int?
    private(set) var picking = false {
        didSet {
            picker.state = picking ? .on : .off
            picker.contentTintColor = picking ? .controlAccentColor : .secondaryLabelColor
            if let pageView { window?.invalidateCursorRects(for: pageView) }
        }
    }
    private let network = NetworkList()
    private let textScroll = NSTextView.scrollableTextView()
    private var text: NSTextView { textScroll.documentView as! NSTextView }
    private var generation: Int?
    private var treeLoaded = false
    private var requestTask: Task<Void, Never>?

    init(browser: Browser) {
        self.browser = browser
        super.init(frame: .zero)
        let divider = PanelDivider()
        divider.browser = browser
        tabs.selectedSegment = 0
        tabs.target = self
        tabs.action = #selector(switchTab)
        tabs.segmentStyle = .texturedRounded
        tabs.controlSize = .small
        viewport.textColor = .secondaryLabelColor
        viewport.font = .monospacedDigitSystemFont(ofSize: 11, weight: .regular)
        viewport.lineBreakMode = .byTruncatingTail
        viewport.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        let close = NSButton(
            image: NSImage(systemSymbolName: "xmark", accessibilityDescription: "Close developer panel")!,
            target: browser, action: #selector(Browser.toggleDeveloperPanel))
        close.isBordered = false
        close.contentTintColor = .secondaryLabelColor
        picker.isBordered = false
        picker.target = self
        picker.action = #selector(togglePicker)
        picker.toolTip = "Pick element (⇧⌘C)\nBlue content · Green padding · Yellow border · Orange margin"
        picker.setAccessibilityLabel("Pick element")
        original.controlSize = .small
        original.target = self
        original.action = #selector(switchTab)
        original.toolTip = "Show the original HTML without formatting"
        original.setAccessibilityLabel("Show original source")
        original.isHidden = true
        let header = NSStackView(views: [picker, tabs, NSView(), viewport, original, close])
        header.spacing = 5
        performance.orientation = .vertical
        performance.alignment = .leading
        performance.spacing = 10
        severe.textColor = .systemRed
        warning.textColor = .systemOrange
        for field in [severe, warning] {
            field.font = .systemFont(ofSize: 12, weight: .semibold)
            field.isHidden = true
            performance.addArrangedSubview(field)
            field.widthAnchor.constraint(equalTo: performance.widthAnchor).isActive = true
        }
        reloadLayout.font = .systemFont(ofSize: 12)
        reloadLayout.isHidden = true
        render.stack.addArrangedSubview(reloadLayout)
        reloadLayout.widthAnchor.constraint(equalTo: render.stack.widthAnchor).isActive = true
        for columns in [[page, document, render], [delivery, app, helper], [cache, displayFrames, memory, painters]] {
            let row = NSStackView(views: columns.map(\.stack))
            row.distribution = .fillEqually
            row.spacing = 16
            performance.addArrangedSubview(row)
            row.widthAnchor.constraint(equalTo: performance.widthAnchor).isActive = true
        }
        performanceScroll.hasVerticalScroller = true
        performanceScroll.drawsBackground = false
        performance.translatesAutoresizingMaskIntoConstraints = false
        performanceScroll.documentView = performance
        let clip = performanceScroll.contentView
        NSLayoutConstraint.activate([
            performance.widthAnchor.constraint(equalTo: clip.widthAnchor),
            performance.leadingAnchor.constraint(equalTo: clip.leadingAnchor),
            performance.topAnchor.constraint(equalTo: clip.topAnchor),
        ])
        for view in [divider, header, content] {
            view.translatesAutoresizingMaskIntoConstraints = false
            addSubview(view)
        }
        NSLayoutConstraint.activate([
            divider.topAnchor.constraint(equalTo: topAnchor),
            divider.leadingAnchor.constraint(equalTo: leadingAnchor),
            divider.trailingAnchor.constraint(equalTo: trailingAnchor),
            divider.heightAnchor.constraint(equalToConstant: 7),
            header.topAnchor.constraint(equalTo: divider.bottomAnchor),
            header.leadingAnchor.constraint(equalTo: leadingAnchor, constant: 12),
            header.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -12),
            content.topAnchor.constraint(equalTo: header.bottomAnchor, constant: 7),
            content.leadingAnchor.constraint(equalTo: header.leadingAnchor),
            content.trailingAnchor.constraint(equalTo: header.trailingAnchor),
            content.bottomAnchor.constraint(equalTo: bottomAnchor, constant: -4),
        ])
        displayFrames.stack.toolTip = "Display link intervals and estimated missed refreshes while Performance is open."
        page.stack.toolTip = "Elapsed time until Swift receives the accepted frame."
        document.stack.toolTip = "Main response, document parsing, then style computation and subresource loading."
        render.stack.toolTip = "Last layout, most recent region paint and last text and link geometry pass."
        delivery.stack.toolTip =
            "Transfer runs from the first response chunk through header decoding and RGBA receipt. Rate uses RGBA bytes over that interval. View update excludes drawing."
        for column in [app, helper] {
            column.stack.toolTip = "One CPU core is 100%. Peak is the highest resident memory sampled while open."
        }
        text.isEditable = false
        text.isRichText = false
        text.textContainerInset = NSSize(width: 6, height: 6)
        text.usesFindBar = true
        tree.onSelect = { [weak self] in
            guard let self, treeLoaded else { return }
            selection = tree.element?.id
            highlight(selection)
            inspectSelection()
        }
        network.onSelect = { [weak self] detail in self?.setText(detail) }
    }

    required init?(coder: NSCoder) { nil }

    func sampleWhileVisible(_ visible: Bool) {
        self.visible = visible
        stopDisplay?()
        stopDisplay = nil
        timer?.invalidate()
        timer = nil
        requestTask?.cancel()
        app.previous = nil
        helper.previous = nil
        if visible { switchTab() } else { clearBoxes() }
    }

    private func display(_ primary: NSView, beside secondary: NSView? = nil, below: Bool = false) {
        // The Network details height stays attached to the shared text view
        // even when removed from its superview. Release it before reusing it.
        NSLayoutConstraint.deactivate(contentConstraints)
        for view in content.subviews { view.removeFromSuperview() }
        primary.translatesAutoresizingMaskIntoConstraints = false
        content.addSubview(primary)
        var constraints = [
            primary.topAnchor.constraint(equalTo: content.topAnchor),
            primary.leadingAnchor.constraint(equalTo: content.leadingAnchor),
        ]
        if let secondary {
            secondary.translatesAutoresizingMaskIntoConstraints = false
            content.addSubview(secondary)
            constraints += [
                secondary.bottomAnchor.constraint(equalTo: content.bottomAnchor),
                secondary.trailingAnchor.constraint(equalTo: content.trailingAnchor),
            ]
            if below {
                constraints += [
                    primary.trailingAnchor.constraint(equalTo: content.trailingAnchor),
                    secondary.leadingAnchor.constraint(equalTo: content.leadingAnchor),
                    secondary.topAnchor.constraint(equalTo: primary.bottomAnchor, constant: 4),
                    secondary.heightAnchor.constraint(equalToConstant: 48),
                ]
            } else {
                constraints += [
                    primary.bottomAnchor.constraint(equalTo: content.bottomAnchor),
                    primary.widthAnchor.constraint(equalTo: content.widthAnchor, multiplier: 0.46),
                    secondary.topAnchor.constraint(equalTo: content.topAnchor),
                    secondary.leadingAnchor.constraint(equalTo: primary.trailingAnchor, constant: 8),
                ]
            }
        } else {
            constraints += [
                primary.trailingAnchor.constraint(equalTo: content.trailingAnchor),
                primary.bottomAnchor.constraint(equalTo: content.bottomAnchor),
            ]
        }
        contentConstraints = constraints
        NSLayoutConstraint.activate(contentConstraints)
    }

    func findInInspector(next: Bool) -> Bool {
        guard text.window != nil, window?.firstResponder === text else { return false }
        let command = NSMenuItem()
        command.tag = (next ? NSTextFinder.Action.nextMatch : .showFindInterface).rawValue
        text.performFindPanelAction(command)
        return true
    }

    @objc func togglePicker() {
        if picking {
            cancelPicker()
            return
        }
        guard let pageView, let browser, browser.displayed == browser.generation else { return }
        if !inspecting {
            tabs.selectedSegment = Tab.allCases.firstIndex(of: .dom)!
            switchTab()
        }
        picking = true
        window?.makeFirstResponder(pageView)
        updateHover()
    }

    func cancelPicker() {
        picking = false
        highlight(selection)
    }

    // Scroll and reflow can move the page underneath a stationary pointer.
    func updateHover(at location: NSPoint? = nil) {
        guard picking, let pageView, let window else { return }
        let point = pageView.convert(location ?? window.mouseLocationOutsideOfEventStream, from: nil)
        pick(at: pageView.visibleRect.contains(point) ? point : nil)
    }

    func pick(at point: NSPoint?, select: Bool = false) {
        let id = point.flatMap { point -> Int? in
            if let local = pageView?.foregroundPoint(point),
                let match = boxes.last(where: { $0.fixed == true && $0.bounds.rect.contains(local) }) {
                return match.node
            }
            return boxes.last { $0.fixed != true && $0.bounds.rect.contains(point) }?.node
        }
        highlight(id)
        if select, let id {
            tree.select(id)
            selection = id
            cancelPicker()
        }
    }

    private func highlight(_ id: Int?) {
        guard highlighted != id, id == nil || !boxes.isEmpty else { return }
        highlighted = id
        guard let id else {
            pageView?.highlight = []
            return
        }
        let range = tree.subtree(id)
        let models = boxes.filter { $0.node == id && $0.model != nil }
        pageView?.highlight = models.isEmpty ? boxes.filter { range.contains($0.node) } : models
    }

    private func clearBoxes() {
        picking = false
        invalidateBoxes()
    }

    private func invalidateBoxes() {
        boxTask?.cancel()
        boxTask = nil
        boxes = []
        highlight(nil)
    }

    private func loadBoxes() {
        guard boxTask == nil else { return }
        boxTask = request("boxes") { panel, result in
            guard case .boxes(let boxes) = result else { return }
            panel.boxes = boxes
            if panel.picking { panel.updateHover() } else { panel.highlight(panel.selection) }
        }
    }

    func showSource() {
        tabs.selectedSegment = Tab.allCases.firstIndex(of: .source)!
        switchTab()
    }

    @available(macOS 14.0, *)
    @objc private func tick(_ link: CADisplayLink) {
        guard window?.occlusionState.contains(.visible) == true else {
            frames = DisplayFrames()
            return
        }
        frames.record(timestamp: link.timestamp, period: link.targetTimestamp - link.timestamp)
    }

    @objc private func switchTab() {
        stopDisplay?()
        stopDisplay = nil
        timer?.invalidate()
        timer = nil
        requestTask?.cancel()
        guard visible else { return }
        original.isHidden = tab != .source
        if !inspecting { clearBoxes() }
        viewport.stringValue = ""
        if tab == .performance {
            display(performanceScroll)
            frames = DisplayFrames()
            if #available(macOS 14.0, *) {
                let link = displayLink(target: self, selector: #selector(tick(_:)))
                link.add(to: .main, forMode: .common)
                stopDisplay = { link.invalidate() }
            }
            app.previous = nil
            helper.previous = nil
            refresh()
            let timer = Timer.scheduledTimer(
                timeInterval: 1, target: self, selector: #selector(refresh), userInfo: nil, repeats: true)
            timer.tolerance = 0.1
            self.timer = timer
        } else {
            loadInspector()
            guard tab == .console else { return }
            // Scripts can say something at any time while the page is used.
            let timer = Timer.scheduledTimer(
                timeInterval: 1, target: self, selector: #selector(loadConsole), userInfo: nil, repeats: true)
            timer.tolerance = 0.2
            self.timer = timer
        }
    }

    @objc private func loadConsole() {
        guard browser?.loading == false else { return }
        requestConsole()
    }

    private func requestConsole() {
        guard visible, tab == .console, let browser, browser.displayed == browser.generation else { return }
        requestTask?.cancel()
        requestTask = request("console") { panel, result in
            guard panel.tab == .console, case .source(let console) = result else { return }
            let value = console.text.isEmpty ? "No messages from this page’s scripts." : console.text
            guard panel.text.string != value else { return }
            panel.setText(value, spans: console.spans)
            panel.text.scrollToEndOfDocument(nil)
        }
    }

    func pageChanged() {
        guard let browser else { return }
        if generation != browser.generation || browser.displayed == -1 {
            network.rows = []
            shownLines = 0
            clearBoxes()
            selection = nil
            treeLoaded = false
            tree.populate([])
            generation = browser.generation
        }
        guard visible else { return }
        if tab == .performance { updateMetrics() } else { loadInspector() }
    }

    func layoutChanged() {
        if visible && (tab == .network || tab == .media) { loadInspector() }
        guard visible, inspecting, treeLoaded else { return }
        invalidateBoxes()
        loadBoxes()
        if tab == .styles { inspectSelection() }
    }

    private func setText(_ value: String, spans: [SourceView.Span] = [], heading: DOMEntry? = nil) {
        let base = tab == .network ? NSColor.textColor : SourcePalette.ink
        let output = SourcePalette.render(value, spans: spans, base: base)
        if let heading {
            output.insert(SourcePalette.render(heading.label + "\n\n", spans: heading.spans ?? []), at: 0)
        }
        text.textStorage?.setAttributedString(output)
        text.setSelectedRange(NSRange(location: 0, length: 0))
        text.scrollToBeginningOfDocument(nil)
    }

    private var refreshPending = false
    private var shownLines = 0

    // Coalesce bursts of requests and console messages into one view update.
    func progressChanged() {
        guard visible, tab == .network || tab == .console, !refreshPending else { return }
        refreshPending = true
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.1) { [weak self] in
            guard let self else { return }
            refreshPending = false
            guard visible, let browser, browser.generation == generation, showingProgress(browser) else { return }
            showProgress(browser)
        }
    }

    private func showingProgress(_ browser: Browser) -> Bool {
        browser.latest != nil && (browser.displayed != browser.generation || browser.resourcesPending)
    }

    private func showProgress(_ browser: Browser) {
        switch tab {
        case .network:
            showNetwork(browser.loadingExchanges, pending: true)
        case .console:
            let lines = browser.loadingConsole
            guard lines.count > shownLines, let storage = text.textStorage else { return }
            if shownLines == 0 { setText("") }
            storage.beginEditing()
            for line in lines.dropFirst(shownLines) {
                storage.append(SourcePalette.render(line.text, spans: line.spans))
            }
            storage.endEditing()
            shownLines = lines.count
            text.scrollToEndOfDocument(nil)
        default: break
        }
    }

    private func showNetwork(_ rows: [Exchange], pending: Bool) {
        network.rows = rows
        let count = rows.count == 1 ? "1 request" : "\(rows.count) requests"
        let blocked = rows.count { $0.blockedBy != nil }
        let summary = blocked == 0 ? count : "\(count)  ·  \(blocked) blocked"
        let local = rows.compactMap(\.librarySavedBytes)
        var totals = [summary]
        let cached = rows.count { $0.fromCache == true }
        if cached > 0 { totals.append("\(cached) cached") }
        if !local.isEmpty {
            let checked = rows.count { $0.scriptRevalidated == true }
            if local.count > checked { totals.append("\(local.count - checked) local JS") }
            if checked > 0 { totals.append("\(checked) revalidated JS") }
            let saved = local.reduce(0, +)
            if saved > 0 { totals.append("≈\(saved.formatted()) bytes saved") }
        }
        totals.append("\(rows.reduce(0) { $0 + $1.bytes }.formatted()) bytes read")
        viewport.stringValue = totals.joined(separator: "  ·  ")
        guard network.table.selectedRow < 0 else { return }
        let empty = pending ? "Waiting for requests…" : "No network requests for this page."
        setText(rows.isEmpty ? empty : "Select a request for details. Click a column to sort. Press ⌘C to copy selected requests.")
    }

    private func loadInspector() {
        guard let browser else { return }
        generation = browser.generation
        requestTask?.cancel()
        if tab != .console { shownLines = 0 }
        if tab != .network { network.table.deselectAll(nil) }
        text.setAccessibilityLabel(tab.rawValue + " details")
        viewport.stringValue = browser.displayed == generation ? browser.displayedURL : browser.currentURL
        if showingProgress(browser) && (tab == .network || tab == .console) {
            if tab == .network {
                display(network.scroll, beside: textScroll, below: true)
            } else {
                display(textScroll)
                shownLines = 0
                setText("Waiting for console messages…")
            }
            showProgress(browser)
            return
        }
        if tab == .console && browser.displayed != generation && !browser.loadingConsole.isEmpty {
            display(textScroll)
            showProgress(browser)
            return
        }
        if tab != .media && tab != .network && browser.displayed != generation {
            display(textScroll)
            setText(browser.latest == nil ? "No document available." : "Loading…")
            return
        }
        switch tab {
        case .performance: break
        case .source:
            display(textScroll)
            setText("Loading source…")
            let formatted = original.state == .off
            requestTask = request("source", formatted: formatted) { panel, result in
                guard case .source(let source) = result else { return }
                panel.setText(source.text, spans: source.spans)
                panel.text.setAccessibilityLabel(formatted ? "Formatted source" : "Original source")
            }
        case .media:
            display(textScroll)
            viewport.stringValue = "Native media diagnostics"
            setText("Checking native media…")
            requestTask = request("media") { panel, result in
                guard case .source(let report) = result else { return }
                panel.setText(report.text)
            }
        case .console:
            display(textScroll)
            if shownLines == 0 { setText("Loading messages…") }
            requestConsole()
        case .network:
            display(network.scroll, beside: textScroll, below: true)
            if network.table.selectedRow < 0 { setText("Loading requests…") }
            requestTask = request("network") { panel, result in
                guard case .network(let rows) = result else { return }
                panel.showNetwork(rows, pending: false)
            }
        case .dom, .styles:
            display(tree.scroll, beside: textScroll)
            if treeLoaded {
                loadBoxes()
                inspectSelection()
                return
            }
            setText("Loading tree…")
            requestTask = request("dom") { panel, result in
                guard case .tree(let nodes) = result else { return }
                panel.tree.populate(nodes)
                panel.treeLoaded = true
                panel.loadBoxes()
                panel.inspectSelection()
            }
        }
    }

    private func inspectSelection() {
        guard treeLoaded, inspecting else { return }
        requestTask?.cancel()
        guard let node = tree.selected else {
            setText("No node selected.")
            return
        }
        if tab == .dom {
            setText(node.entry.label, spans: node.entry.spans ?? [])
        } else if let element = tree.element {
            setText("Computing styles…")
            requestTask = request("styles", node: element.id) { panel, result in
                guard case .source(let css) = result else { return }
                panel.setText(css.text, spans: css.spans, heading: element.entry)
            }
        } else {
            setText("Select an element to inspect its styles.")
        }
    }

    private func request(
        _ type: String, node: Int = 0, formatted: Bool = false,
        receive: @escaping @MainActor (DeveloperPanel, Page) -> Void
    ) -> Task<Void, Never>? {
        guard let browser else { return nil }
        let request = Request(
            node: node, formatted: formatted, generation: browser.generation, type: type, url: "", width: 0, scale: 1)
        let engine = browser.engine
        return Task { [weak self] in
            guard !Task.isCancelled else { return }
            do {
                let result = try await engine.load(request)
                guard !Task.isCancelled, let self, self.browser?.generation == request.generation else { return }
                receive(self, result)
            } catch {
                if !Task.isCancelled { self?.setText(error.localizedDescription) }
            }
        }
    }

    @objc private func refresh() {
        guard let browser else { return }
        _ = app.sample(getpid())
        let cpu = helper.sample(browser.engine.processID)
        browser.metrics.load.sample(cpu: cpu, bytes: helper.previous?.resident ?? 0,
            at: ProcessInfo.processInfo.systemUptime)
        updateMetrics()
        // Sampling a stationary page should never wake the helper.
        guard browser.tiled, !browser.loading, browser.tileTask == nil,
            browser.engine.processID != nil, statsTask == nil,
            let painted = browser.metrics.lastPaint, sampledPaint != painted else { return }
        sampledPaint = painted
        statsTask = Task { [weak self, engine = browser.engine] in
            defer { self?.statsTask = nil }
            let request = Request(type: "tileStats", url: "", width: 0, scale: 1)
            guard case .tileStats(let stats) = try? await engine.load(request) else { return }
            self?.painters.show([String(stats.painted),
                String(stats.cancelledQueued + stats.interrupted + stats.discarded),
                Self.mib(stats.peakReservedBytes)])
        }
    }

    private static func mib(_ bytes: Int) -> String {
        String(format: "%.1f MiB", Double(bytes) / 1_048_576)
    }

    private func updateMetrics() {
        guard let browser else { return }
        let size = browser.scroll.contentSize
        let scale = Int(browser.window.backingScaleFactor)
        let metrics = browser.metrics
        reloadLayout.isHidden = metrics.reloadLayout == nil
        reloadLayout.stringValue = metrics.reloadLayout.map { $0 == "hit · shared" ? "Shared layout cache · hit" : "Reload layout cache · " + $0 } ?? ""
        let alerts = metrics.load.alerts
        for (field, title, details) in [(severe, "Severe", alerts.severe), (warning, "Warning", alerts.warning)] {
            field.stringValue = details.isEmpty ? "" : "\(title) · Page peaks · \(details)"
            field.isHidden = details.isEmpty
        }
        let details = "\(Int(size.width)) × \(Int(size.height)) pt  ·  \(scale)×"
        if viewport.stringValue != details { viewport.stringValue = details }
        func ms(_ seconds: Double?) -> String {
            guard let seconds else { return "—" }
            return String(format: "%.2f ms", seconds * 1000)
        }
        page.show([browser.owner?.startup, metrics.navigation, metrics.roundTrip].map(ms))
        if let t = metrics.timing {
            document.show([t.fetch, t.parse, t.prepare].map { $0 == 0 ? "—" : ms($0 / 1e9) })
            render.show([t.layout, t.paint, t.geometry].map { ms($0 / 1e9) })
        } else {
            document.show(["—", "—", "—"])
            render.show(["—", "—", "—"])
        }
        displayFrames.show([ms(frames.interval), ms(frames.longest), frames.interval == nil ? "—" : String(frames.missed)])
        let pool = TileMemory.shared
        memory.show([pool.retained, pool.inFlight, pool.peakFlight].map(Self.mib))
        if let surface = pageView?.tiles {
            cache.show([String(surface.cacheHits), String(surface.cacheMisses),
                ms(metrics.timing?.queue.map { $0 / 1e9 })])
        } else {
            cache.show(["—", "—", "—"])
        }
        let payload = String(format: "%.2f MiB", Double(metrics.bytes) / 1_048_576)
        delivery.heading.stringValue = metrics.bytes > 0 ? "Delivery · " + payload : "Delivery"
        delivery.show([
            ms(metrics.transfer),
            metrics.transferMiBPerSecond.map { String(format: "%.0f MiB/s", $0) } ?? "—",
            ms(metrics.update),
        ])
    }

    @MainActor private final class Column {
        let stack = NSStackView()
        let heading: NSTextField
        var previous: ProcessSample?
        private var peak: UInt64 = 0
        private var values: [NSTextField] = []

        init(_ title: String, labels: [String]) {
            stack.orientation = .vertical
            stack.alignment = .leading
            stack.spacing = 3
            heading = NSTextField(labelWithString: title)
            heading.font = .systemFont(ofSize: 12, weight: .semibold)
            stack.addArrangedSubview(heading)
            for label in labels {
                let key = NSTextField(labelWithString: label)
                key.textColor = .secondaryLabelColor
                key.font = .systemFont(ofSize: 12)
                let value = NSTextField(labelWithString: "—")
                value.font = .monospacedDigitSystemFont(ofSize: 12, weight: .medium)
                value.alignment = .left
                value.setAccessibilityLabel(label)
                value.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
                let labelWidth = key.widthAnchor.constraint(equalToConstant: title == "Page" ? 78 : 70)
                labelWidth.priority = .defaultHigh
                labelWidth.isActive = true
                let row = NSStackView(views: [key, value, NSView()])
                row.spacing = 4
                stack.addArrangedSubview(row)
                row.widthAnchor.constraint(equalTo: stack.widthAnchor).isActive = true
                values.append(value)
            }
        }

        func show(_ strings: [String]) {
            for (field, value) in zip(values, strings) where field.stringValue != value {
                field.stringValue = value
            }
        }

        func sample(_ pid: pid_t?) -> Double? {
            guard let current = ProcessSample.read(pid) else {
                previous = nil
                show(["—", "—", "—"])
                return nil
            }
            let percent = current.percent(since: previous)
            if let previous, previous.pid != current.pid { peak = 0 }
            peak = max(peak, current.resident)
            previous = current
            show([
                percent.map { String(format: "%.2f%%", $0) } ?? "—",
                String(format: "%.1f MiB", Double(current.resident) / 1_048_576),
                String(format: "%.1f MiB", Double(peak) / 1_048_576),
            ])
            return percent
        }
    }
}

private final class PanelDivider: NSView {
    weak var browser: Browser?
    private var dragOffset: CGFloat = 0

    override func draw(_ dirtyRect: NSRect) {
        NSColor.separatorColor.setFill()
        NSRect(x: 0, y: bounds.maxY - 1, width: bounds.width, height: 1).fill()
    }

    override func resetCursorRects() {
        addCursorRect(bounds, cursor: .resizeUpDown)
    }

    override func mouseDown(with event: NSEvent) {
        // Window coordinates stay fixed as the divider moves with the drawer.
        guard let panel = superview else { return }
        dragOffset = panel.frame.height - event.locationInWindow.y
    }

    override func mouseDragged(with event: NSEvent) {
        browser?.resizePanel(to: event.locationInWindow.y + dragOffset)
    }
}
