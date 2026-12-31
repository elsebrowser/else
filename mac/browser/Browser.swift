import AppKit

// Hovered URLs can be thousands of characters long. Let the footer assign
// the remaining width without making the URL a window sizing constraint.
final class StatusField: NSTextField {
    override var intrinsicContentSize: NSSize {
        NSSize(width: NSView.noIntrinsicMetric, height: super.intrinsicContentSize.height)
    }
}

// Keep the previous viewport on screen without routing input to its controls.
final class PageScrollView: NSScrollView {
    enum Hold { case loading, painting, stopped }
    var hold: Hold?
    var holdingPage: Bool { hold != nil }

    override func hitTest(_ point: NSPoint) -> NSView? {
        holdingPage || layer?.animation(forKey: "transition") != nil ? nil : super.hitTest(point)
    }
}

struct DisplayedDocument {
    var certificate: PageCertificate?
    var feed: Feed?
    var feedURL: String?
}

@MainActor
final class Browser: NSObject, NSWindowDelegate {
    let engine: Engine
    let tiled: Bool
    private(set) var inactive = false
    private(set) var inactiveSince = ContinuousClock.now
    private var idleTrim: Task<Void, Never>?
    var retryingLayout = false
    var resourcesPending = false
    let motion = PageMotion()
    var resizePending = false
    var scheduler: TileScheduler?
    var tileTask: Task<Void, Never>?
    weak var owner: Application?
    let window = NSWindow(
        contentRect: .zero,
        styleMask: [.titled, .closable, .miniaturizable, .resizable],
        backing: .buffered, defer: false)
    let suggestions = AddressSuggestions(frame: .zero)
    let address = AddressField(string: "else:welcome")
    private(set) lazy var controls = BrowserToolbar(browser: self)
    let navigation = NavigationState()
    static let zoomLevels = SessionTab.zoomLevels
    static let actualSizeIndex = zoomLevels.firstIndex(of: 100)!
    var zoomIndex = Browser.actualSizeIndex
    var zoom: CGFloat { CGFloat(Self.zoomLevels[zoomIndex]) / 100 }
    var displayedZoom: CGFloat = 1
    let sizeLabel = NSTextField(labelWithString: "")
    let zoomButton = NSButton(title: "100%", target: nil, action: nil)
    var metrics = PageMetrics()
    private let panelSlot = NSView()
    private var preferredPanelHeight: CGFloat = 216
    private let minimumPageHeight: CGFloat = 40
    private lazy var panelHeight = panelSlot.heightAnchor.constraint(equalToConstant: 0)
    private(set) var panel: DeveloperPanel?
    let search = NSSearchField()
    let status = StatusField(labelWithString: "")
    let scroll = PageScrollView()
    let loadBar = LoadBar(frame: .zero)
    var displayedError: String?
    // Graphical pages never need the plain text and error view.
    private(set) lazy var page: NSTextView = {
        let view = NSTextView()
        view.isEditable = false
        view.isRichText = false
        view.font = .systemFont(ofSize: 28, weight: .medium)
        view.textContainerInset = NSSize(width: 36, height: 40)
        return view
    }()
    var applyingLayout = false
    private var tabGroupObservation: NSKeyValueObservation?
    private var tabOrderObservation: NSKeyValueObservation?
    private var selectionObservation: NSKeyValueObservation?
    var layoutBytes = 0
    var loading = false
    var latest: Request?
    // Tests answer the download prompt here.
    var downloadChoice: ((_ name: String, _ host: String, _ size: Int?) -> Bool)?
    var action = "load"
    var serial = 0
    weak var commandPanel: CommandPanel?
    // The panel can open halfway through a navigation. Keep its interim data
    // until regular inspection can read the committed document.
    var loadingExchanges: [Exchange] = []
    var loadingConsole: [SourceView] = []
    var generation = 0 {
        didSet {
            if generation != oldValue {
                activity.reset()
                loadingExchanges = []
                loadingConsole = []
            }
            updateFavourite()
            updateAddressBar()
        }
    }
    var displayed = -1 {
        didSet {
            if displayed != oldValue {
                updateFavourite()
                updateAddressBar()
            }
        }
    }
    var document = DisplayedDocument()
    let elsePages = ElsePages()
    var styleUpdatePending = false
    var styleEditor = StyleEditor()
    var cookieList: CookieList?
    var cookiePause: String?
    var cookieOutcome: String?
    var displayedCookieOptOut = false
    var temporaryScriptHost: String?
    var displayedJavaScriptDisabled = false
    var displayedScriptRestrictions: Request.ScriptRestrictions?
    var displayedTrustedFontsOnly = false
    var displayedBlockingDisabled = false
    var displayedCrossSiteBlockingDisabled = false
    var displayedURL = "else:welcome"
    var currentURL = "else:welcome" {
        didSet { if currentURL != oldValue { owner?.updateTabLists() } }
    }

    let isPrivate: Bool
    let activity: ActivityLog

    init(engine: Engine, isPrivate: Bool = false, tiled: Bool = !CommandLine.arguments.contains("--regions")) {
        self.isPrivate = isPrivate
        activity = ActivityLog(file: ActivityLog.local, isPrivate: isPrivate)
        self.tiled = tiled
        self.engine = engine
        super.init()
        NotificationCenter.default.addObserver(self, selector: #selector(supervisorExited(_:)),
                                               name: .supervisorExited, object: nil)
        logConsole()
        window.isReleasedWhenClosed = false
        window.isRestorable = false
        window.tabbingIdentifier = isPrivate ? "Else.Private" : "Else"
        window.title = "else"
        window.titleVisibility = .hidden
        window.minSize = NSSize(width: 480, height: 300)
        installToolbar()
        var frame = NSMakeRect(0, 0, 1312, 1024)
        if let visible = NSScreen.main?.visibleFrame {
            frame.size.width = min(frame.width, visible.width)
            frame.size.height = min(frame.height, visible.height)
        }
        window.setFrame(frame, display: false)

        scroll.wantsLayer = true
        scroll.hasVerticalScroller = true
        scroll.contentView.postsFrameChangedNotifications = true
        NotificationCenter.default.addObserver(
            self, selector: #selector(viewportChanged),
            name: NSView.frameDidChangeNotification,
            object: scroll.contentView)
        scroll.contentView.postsBoundsChangedNotifications = true
        NotificationCenter.default.addObserver(
            self, selector: #selector(scrolled),
            name: NSView.boundsDidChangeNotification,
            object: scroll.contentView)
        status.usesSingleLineMode = true
        status.lineBreakMode = .byTruncatingTail
        status.textColor = .secondaryLabelColor
        status.font = .browserText(12)
        search.placeholderString = "Find in page"
        search.sendsWholeSearchString = true
        search.target = self
        search.action = #selector(findNext)
        search.isHidden = true
        sizeLabel.font = .monospacedDigitSystemFont(ofSize: 12, weight: .regular)
        sizeLabel.textColor = .secondaryLabelColor
        sizeLabel.alignment = .right
        sizeLabel.setAccessibilityLabel("Window size in points")
        sizeLabel.toolTip = "Window width × height in points"
        updateWindowSize()
        zoomButton.isBordered = false
        zoomButton.font = sizeLabel.font
        zoomButton.target = self
        zoomButton.action = #selector(actualSize(_:))
        zoomButton.toolTip = "Reset zoom to 100% (⌘0)"
        zoomButton.setAccessibilityLabel("Reset page zoom to 100%")
        let footer = NSStackView(views: [status, search, sizeLabel, zoomButton])
        footer.orientation = .horizontal
        footer.alignment = .centerY
        footer.spacing = 12
        for view in [sizeLabel, zoomButton] as [NSView] {
            view.setContentCompressionResistancePriority(.required, for: .horizontal)
            view.setContentHuggingPriority(.required, for: .horizontal)
            footer.setVisibilityPriority(.mustHold, for: view)
        }
        if isPrivate {
            let badge = NSTextField(labelWithString: "Private")
            badge.font = .boldSystemFont(ofSize: 12)
            badge.textColor = .systemPurple
            badge.toolTip = "This tab keeps cookies in memory and stays out of history and saved windows."
            badge.setContentCompressionResistancePriority(.required, for: .horizontal)
            footer.insertArrangedSubview(badge, at: 0)
        }
        search.widthAnchor.constraint(equalToConstant: 210).isActive = true
        // A shorter window can temporarily reduce the drawer without losing the chosen height.
        panelHeight.priority = .dragThatCannotResizeWindow
        let content = window.contentView!
        for view in [scroll, panelSlot, footer, loadBar] {
            view.translatesAutoresizingMaskIntoConstraints = false
            content.addSubview(view)
        }
        NSLayoutConstraint.activate([
            loadBar.topAnchor.constraint(equalTo: scroll.topAnchor),
            loadBar.leadingAnchor.constraint(equalTo: scroll.leadingAnchor),
            loadBar.trailingAnchor.constraint(equalTo: scroll.trailingAnchor),
            loadBar.heightAnchor.constraint(equalToConstant: 3),
            scroll.topAnchor.constraint(equalTo: content.topAnchor),
            scroll.heightAnchor.constraint(greaterThanOrEqualToConstant: minimumPageHeight),
            scroll.leadingAnchor.constraint(equalTo: content.leadingAnchor),
            scroll.trailingAnchor.constraint(equalTo: content.trailingAnchor),
            scroll.bottomAnchor.constraint(equalTo: panelSlot.topAnchor),
            panelSlot.leadingAnchor.constraint(equalTo: content.leadingAnchor),
            panelSlot.trailingAnchor.constraint(equalTo: content.trailingAnchor),
            panelSlot.bottomAnchor.constraint(equalTo: footer.topAnchor, constant: -6),
            panelHeight,
            footer.leadingAnchor.constraint(equalTo: content.leadingAnchor, constant: 14),
            footer.trailingAnchor.constraint(equalTo: content.trailingAnchor, constant: -14),
            footer.bottomAnchor.constraint(equalTo: content.bottomAnchor, constant: -6),
        ])
    }

    func show(tabOf parent: NSWindow?) {
        if let parent {
            window.setFrame(parent.frame, display: false)
            parent.addTabbedWindow(window, ordered: .above)
        } else if let previous = NSApp.keyWindow {
            window.cascadeTopLeft(from: NSPoint(x: previous.frame.minX, y: previous.frame.maxY))
        } else {
            window.center()
        }
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        openAddress(address.stringValue)
    }

    func windowDidResize(_ notification: Notification) {
        suggestions.dismiss()
        owner?.sessions.changed()
        resizeAddress()
        updateWindowSize()
    }

    private func updateWindowSize() {
        let size = window.frame.size
        sizeLabel.stringValue = "\(Int(size.width.rounded())) × \(Int(size.height.rounded()))"
    }

    func windowDidMove(_ notification: Notification) { owner?.sessions.changed() }

    func observeTabs() {
        tabGroupObservation = window.observe(\.tabGroup, options: [.initial, .new]) { [weak self] _, _ in
            MainActor.assumeIsolated { self?.observeGroup() }
        }
    }

    private func observeGroup() {
        let group = window.tabGroup
        tabOrderObservation = group?.observe(\.windows) { [weak self] _, _ in
            MainActor.assumeIsolated { self?.owner?.sessions.changed() }
        }
        selectionObservation = group?.observe(\.selectedWindow) { [weak self] _, _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                if self.window.tabGroup?.selectedWindow === self.window { self.activateSessionTab() }
                self.owner?.sessions.changed()
            }
        }
        owner?.sessions.changed()
        owner?.updateTabLists()
    }

    func resizePanel(to height: CGFloat) {
        let available = panelSlot.frame.height + scroll.frame.height - minimumPageHeight
        preferredPanelHeight = max(200, min(height.rounded(), available))
        panelHeight.constant = preferredPanelHeight
        window.contentView?.layoutSubtreeIfNeeded()
    }

    @objc func toggleDeveloperPanel(_ sender: Any) {
        if let panel {
            panel.sampleWhileVisible(false)
            panel.removeFromSuperview()
            self.panel = nil
            panelHeight.constant = 0
        } else {
            let panel = DeveloperPanel(browser: self)
            self.panel = panel
            panelHeight.constant = preferredPanelHeight
            panelSlot.addSubview(panel)
            panel.frame = panelSlot.bounds
            panel.autoresizingMask = [.width, .height]
            window.contentView?.layoutSubtreeIfNeeded()
            panel.sampleWhileVisible(window.occlusionState.contains(.visible))
        }
    }

    @objc func pickElement(_ sender: Any) {
        if panel == nil { toggleDeveloperPanel(sender) }
        panel?.togglePicker()
    }

    @objc func viewSource(_ sender: Any) {
        if panel == nil { toggleDeveloperPanel(sender) }
        panel?.showSource()
    }

    func windowDidChangeOcclusionState(_ notification: Notification) {
        panel?.sampleWhileVisible(window.occlusionState.contains(.visible))
        if tiled && owner != nil { setInactive(!window.occlusionState.contains(.visible)) }
        if window.occlusionState.contains(.visible), window.tabGroup == nil || window.tabGroup?.selectedWindow === window {
            activateSessionTab()
        }
    }

    @objc func newWindowForTab(_ sender: Any?) { owner?.newTab(self) }

    // Frames come between other work, never during it.
    var canMove: Bool {
        tiled && !motion.closed && !inactive && !loading && !resourcesPending && displayed == generation && scheduler == nil && tileTask == nil && !motion.framing
    }

    func setInactive(_ hidden: Bool) {
        guard inactive != hidden else { return }
        inactive = hidden
        if hidden {
            inactiveSince = .now
            owner?.enforceLayoutBudget()
        }
        idleTrim?.cancel()
        guard let view = scroll.documentView as? PageView else { return }
        if hidden {
            motion.stop()
            trimTiles()
            idleTrim = Task { [weak self] in
                try? await Task.sleep(for: .seconds(30))
                guard !Task.isCancelled, let self, inactive else { return }
                engine.trim()
            }
        } else if displayed == generation && !loading {
            updateTiles(view)
        }
    }

    var canDiscardLayout: Bool {
        !loading && displayed == generation && !formNavigation && !requiresFormContext && sessionTab.address != nil
    }

    func unload(keepingHistory: Bool = false) {
        temporaryScriptHost = nil
        deferReload(keepingHistory: keepingHistory)
        if keepingHistory { engine.discardLayout(generation: generation) }
        layoutBytes = 0
        idleTrim?.cancel()
        cancelTileWork()
        motion.changePage()
        commandPanel?.dismiss()
        latest = nil
        displayed = -1
        // Invalidate replies from pending loads, downloads and animation frames.
        serial += 1
        generation = serial
        loadBar.cancel()
        if !keepingHistory { engine.close() }
        address.nextKeyView = nil
        window.makeFirstResponder(nil)
        if let text = scroll.documentView as? NSTextView { text.string = "" }
        scroll.documentView = nil
        scroll.hold = nil
        resourcesPending = false
        document = DisplayedDocument()
        elsePages.unload()
        cookieList = nil
        styleEditor = StyleEditor()
        if panel != nil { toggleDeveloperPanel(self) }
        button("Back")?.isEnabled = false
        button("Forward")?.isEnabled = false
        setFormatsEnabled(false)
        status.stringValue = "Unloaded"
        owner?.sessions.settled(self)
    }

    func trimTiles() {
        guard let surface = (scroll.documentView as? PageView)?.tiles else { return }
        surface.discard(hidden: inactive)
        scheduler?.refresh()
    }

    private(set) var lastFocused: UInt64 = 0

    func windowDidBecomeKey(_ notification: Notification) {
        lastFocused = DispatchTime.now().uptimeNanoseconds
        owner?.updateTabLists()
        setInactive(false)
        activateSessionTab()
        owner?.sessions.focused(self)
        refreshSettings()
        owner?.commands.forEach { $0.target = self }
    }

    func windowWillClose(_ notification: Notification) {
        suggestions.dismiss()
        tabGroupObservation = nil
        tabOrderObservation = nil
        selectionObservation = nil
        owner?.sessions.closing(self)
        idleTrim?.cancel()
        loadBar.cancel()
        panel?.sampleWhileVisible(false)
        NotificationCenter.default.removeObserver(self)
        // A restored tab can close before AppKit lays out its toolbar.
        // Detach it so pending layout doesn't keep the controls alive.
        window.toolbar = nil
        latest = nil
        motion.closed = true
        motion.stop()
        cancelTileWork()
        engine.close()
        owner?.browsers.removeAll { $0 === self }
        if isPrivate, let owner, !owner.browsers.contains(where: \.isPrivate) {
            owner.privateZoom.removeAll()
            owner.privateJavaScript.removeAll()
            owner.privateScriptDefault = nil
        }
        cookieList = nil
        owner?.sessions.changed()
    }
}
