import AppKit

@MainActor
final class NavigationState {
    fileprivate(set) var preferredFormat: String?
    fileprivate var displayedFormat: String?
    fileprivate var format: String?
    fileprivate(set) var readerAI = false
    fileprivate var displayedReaderAI = false
    fileprivate var recovering = false
    fileprivate var pendingForm: Submission?
    fileprivate var userActivated = false
    fileprivate var sessionTab = SessionTab()
    fileprivate var deferredTab: SessionTab?
    fileprivate var retainedHistory = false
    fileprivate var restoringTab: SessionTab?
    fileprivate var retryTab: SessionTab?
    fileprivate var formNavigation = false
    fileprivate var requiresFormContext = false
}

extension Browser {
    var sessionTab: SessionTab { navigation.sessionTab }
    var deferredTab: SessionTab? { navigation.deferredTab }
    var formNavigation: Bool { navigation.formNavigation }
    var format: String? { navigation.format }
    var requiresFormContext: Bool { navigation.requiresFormContext }

    func siteZoom(for address: String) -> Int {
        guard let host = DomainSettings.domain(for: address) else { return 100 }
        if isPrivate { return owner?.privateZoom[host] ?? 100 }
        return owner?[domain: host].zoom ?? 100
    }

    func updateSiteZoom(_ percent: Int, for host: String) {
        if let address = deferredTab?.address, DomainSettings.domain(for: address) == host {
            navigation.deferredTab?.zoom = percent
            navigation.sessionTab.zoom = percent
            selectZoom(percent)
        } else if DomainSettings.domain(for: currentURL) == host {
            applyZoom(percent)
        }
    }

    func prepareSessionTab(_ saved: SessionTab) {
        var tab = saved
        tab.zoom = tab.address.map { siteZoom(for: $0) } ?? 100
        navigation.sessionTab = tab
        navigation.deferredTab = tab
        selectZoom(tab.zoom)
        address.stringValue = tab.address ?? ""
        window.title = tab.address ?? "New Tab"
        owner?.updateTabLists()
    }

    @objc func supervisorExited(_ notification: Notification) {
        guard let pid = notification.object as? Int32, let engine = engine as? ProcessEngine,
              engine.lostSupervisor(pid), deferredTab == nil, !isPrivate,
              !navigation.recovering, !requiresFormContext, !formNavigation,
              sessionTab.address != nil else { return }
        // Only restore a committed URL and position. Never resume an upload,
        // pending destination or download approval. Bound repeated crashes.
        let saved = sessionTab
        navigation.recovering = true
        unload()
        prepareSessionTab(saved)
        activateSessionTab()
    }

    func deferReload(keepingHistory: Bool) {
        navigation.retainedHistory = keepingHistory
        // Use the last committed position, or the destination of a pending
        // navigation. Never replay submitted fields or turn a POST into a GET.
        var tab = sessionTab
        if displayed != generation, !requiresFormContext, SessionTab.eligible(currentURL) {
            tab = SessionTab(address: currentURL)
        }
        navigation.pendingForm = nil
        navigation.deferredTab = tab
    }

    func activateSessionTab() {
        guard let tab = deferredTab, owner?.sessions.assembling != true,
              owner?.sessions.finished != true else { return }
        navigation.deferredTab = nil
        guard let url = tab.address else {
            // Keep the tab's place without restoring any excluded page state.
            openAddress("else:welcome")
            return
        }
        currentURL = url
        address.stringValue = url
        window.contentView?.layoutSubtreeIfNeeded()
        // Follow applies the helper's public-address policy even on a fresh tab.
        let action = navigation.retainedHistory ? "reload" : (isBundledPage(url) ? "load" : "follow")
        navigate(action, restore: tab)
    }

    private func rememberPosition(_ view: PageView) {
        guard navigation.sessionTab.address != nil, navigation.restoringTab == nil else { return }
        let visible = scroll.documentVisibleRect
        navigation.sessionTab.zoom = Int((displayedZoom * 100).rounded())
        navigation.sessionTab.extent = max(0, view.bounds.height - visible.height)
        navigation.sessionTab.offset = min(navigation.sessionTab.extent, max(0, visible.minY))
    }

    func restoredTop(height: CGFloat, viewport: CGFloat, fallback: CGFloat) -> CGFloat {
        navigation.restoringTab?.position(in: height - viewport) ?? fallback
    }

    func recordScroll(_ view: PageView) {
        if let restoringTab = navigation.restoringTab, abs(scroll.documentVisibleRect.minY - restoringTab.position(
            in: view.bounds.height - scroll.documentVisibleRect.height)) > 1 {
            navigation.restoringTab = nil
        }
        rememberPosition(view)
        owner?.sessions.changed()
    }

    func recordFrame(_ frame: Frame, for request: Request) {
        if let bytes = frame.layoutBytes, let budget = frame.layoutBudget, budget > 0 {
            layoutBytes = Int(bytes)
            owner?.layoutBudget = Int(budget)
        }
        navigation.formNavigation = frame.fromForm == true
        if request.initial {
            navigation.preferredFormat = frame.preferredFormat
            navigation.format = frame.selectedFormat
            navigation.displayedFormat = navigation.format
            navigation.displayedReaderAI = request.readerAI == true
            updateFormats(frame.formats ?? [])
        }
    }

    func commitSession(_ view: PageView, for request: Request) {
        navigation.recovering = false
        if request.initial {
            navigation.sessionTab = !navigation.formNavigation && SessionTab.eligible(displayedURL)
                ? SessionTab(address: displayedURL) : SessionTab()
        }
        if !resourcesPending || navigation.restoringTab?.address != navigation.sessionTab.address {
            navigation.restoringTab = nil
        } else if let restoringTab = navigation.restoringTab {
            // A second layout may still change the final scroll range.
            navigation.sessionTab = restoringTab
        }
        rememberPosition(view)
        if request.initial { owner?.sessions.committed(self) }
        else { owner?.sessions.changed() }
    }

    func navigationFailed() {
        navigation.retryTab = navigation.restoringTab
        navigation.restoringTab = nil
        owner?.sessions.settled(self)
    }

    @objc func focus(_ sender: Any) { address.selectText(sender) }

    func follow(_ url: String, inNewTab: Bool = false) {
        let target: Browser
        if inNewTab {
            guard let tab = owner?.makeBrowser(isPrivate: isPrivate) else { return }
            tab.window.setFrame(window.frame, display: false)
            window.addTabbedWindow(tab.window, ordered: .above)
            window.tabGroup?.selectedWindow = window
            target = tab
        } else {
            target = self
        }
        if displayed == generation, displayedURL == "else:favourites" || displayedURL == "else:history",
           elsePages.displayedLibrary?.rows.contains(where: { $0.address == url }) == true {
            target.openAddress(url)
            return
        }
        target.currentURL = url
        target.address.stringValue = url
        target.window.makeFirstResponder(target.scroll.documentView)
        target.navigate("follow")
    }

    @objc func submit(_ sender: Any) {
        submitAddress(address.stringValue)
    }

    func submitAddress(_ input: String) {
        if runCommand(input) { return }
        guard let destination = addressDestination(input) else { return }
        // A link that was blocked leaves its address in the field. Return on it
        // unchanged follows the link again, as it must not become a typed address.
        if action == "follow", displayed != generation, destination == currentURL {
            window.makeFirstResponder(scroll.documentView)
            navigate("follow")
            return
        }
        openAddress(destination)
    }

    func openAddress(_ url: String) {
        address.stringValue = url
        currentURL = url
        window.makeFirstResponder(scroll.documentView)
        navigate("load")
    }

    @objc func back(_ sender: Any) { if button("Back")?.isEnabled == true { navigate("back") } }
    @objc func forward(_ sender: Any) { if button("Forward")?.isEnabled == true { navigate("forward") } }
    @objc func reload(_ sender: Any) {
        if loading && (displayed != generation || resourcesPending) {
            stop(sender)
        } else if let retryTab = navigation.retryTab {
            prepareSessionTab(retryTab)
            activateSessionTab()
        } else if displayed != generation && navigation.requiresFormContext {
            status.stringValue = "Return to the original page to submit the form again"
        } else {
            // Retrying a blocked page link must not turn it into a typed address.
            navigate(displayed == generation ? "reload" : (action == "follow" ? "follow" : "load"))
        }
    }

    @objc func stop(_ sender: Any) {
        // Once the engine has committed the new document, restoring the old
        // pixels as a live page would route input to the wrong document.
        if scroll.hold == .painting || scroll.hold == .stopped {
            scroll.hold = .stopped
            loadBar.cancel()
            return
        }
        if resourcesPending && displayed == generation {
            engine.stopLoading()
            loadBar.cancel()
            return
        }
        guard loading, displayed != generation else { return }
        engine.stopLoading()
        restoreAfterNavigation("Stopped")
    }

    func restoreAfterNavigation(_ message: String) {
        scroll.hold = nil
        navigation.restoringTab = nil
        owner?.sessions.settled(self)
        loadBar.cancel()
        navigation.pendingForm = nil
        latest = nil
        if displayed >= 0 {
            generation = displayed
            action = "load"
        }
        currentURL = displayedURL
        selectZoom(Int((displayedZoom * 100).rounded()))
        address.stringValue = displayedURL
        navigation.format = navigation.displayedFormat
        navigation.readerAI = navigation.displayedReaderAI
        restoreFormat()
        navigation.requiresFormContext = navigation.formNavigation
        if tiled, let view = scroll.documentView as? PageView {
            view.isHidden = false
            window.invalidateCursorRects(for: view)
            if window.firstResponder === window { window.makeFirstResponder(view) }
            updateTiles(view)
        }
        status.stringValue = message
        panel?.pageChanged()
    }

    func sendForm(_ data: Submission, to destination: String) {
        currentURL = destination
        address.stringValue = destination
        window.makeFirstResponder(scroll.documentView)
        navigate("load", form: data)
    }

    func navigate(_ type: String, form: Submission? = nil, restore: SessionTab? = nil, format: String? = nil, readerAI: Bool = false) {
        suggestions.dismiss()
        commandPanel?.dismiss()
        if type != "reload" {
            // A new Settings tab may start directly on its Cookies section.
            if generation != 0 || currentURL != "else:settings" { cookieList = nil }
            elsePages.settingsSection = "general"
            styleEditor = StyleEditor()
            elsePages.libraryQuery = ""
            elsePages.libraryOffset = 0
        }
        navigation.format = format
        navigation.readerAI = readerAI
        setFormatsEnabled(false)
        navigation.deferredTab = nil
        navigation.retainedHistory = false
        navigation.restoringTab = restore
        navigation.retryTab = nil
        navigation.userActivated = restore == nil && format == nil && ["load", "follow", "reload", "back", "forward"].contains(type)
            && NSApp.currentEvent.map { [.leftMouseDown, .leftMouseUp, .otherMouseUp, .keyDown].contains($0.type) } == true
        navigation.pendingForm = form
        navigation.requiresFormContext = form != nil || ((type == "reload" || format != nil) && navigation.formNavigation)
        if loading && (displayed != generation || resourcesPending) { engine.stopLoading() }
        resetLayoutForNavigation()
        if tiled, let view = scroll.documentView as? PageView {
            if let responder = window.firstResponder as? NSView, responder.isDescendant(of: view) {
                window.makeFirstResponder(nil)
            }
            scroll.layer?.removeAnimation(forKey: "transition")
            let hold = !view.isHidden && view.tiles?.hasViewport == true
                && (displayedURL != "else:welcome" || currentURL != displayedURL)
            scroll.hold = hold ? .loading : nil
            // Never show the old page under a different origin's address.
            let sameOrigin = currentURL == displayedURL || CookieStore.origin(displayedURL).map {
                $0 == CookieStore.origin(currentURL)
            } == true
            view.isHidden = !hold || !sameOrigin
            window.invalidateCursorRects(for: view)
        }
        loadBar.start()
        status.stringValue = "Loading…"
        metrics = PageMetrics(navigationStart: ProcessInfo.processInfo.systemUptime)
        action = type
        serial += 1
        generation = serial
        selectZoom(siteZoom(for: currentURL))
        window.contentView?.layoutSubtreeIfNeeded()
        render(force: true)
        panel?.pageChanged()
    }

    // The form the next navigation sends, kept so that an agreed download can send it again.
    var formToSend: Submission? {
        get { navigation.pendingForm }
        set { navigation.pendingForm = newValue }
    }

    func confirmDownload(_ name: String, host: String, size: Int?, form: Bool) async -> Bool {
        if let downloadChoice { return downloadChoice(name, host, size) }
        let alert = NSAlert()
        alert.messageText = "Download this file?"
        let length = size.map { ByteCountFormatter.string(fromByteCount: Int64($0), countStyle: .file) } ?? "Size unknown"
        alert.informativeText = "\(length), saved to Downloads."
            + (form ? " The form will be sent again to fetch the file." : "")
        let source = NSTextField(wrappingLabelWithString: "From: \(host)\nFile: \(name)")
        source.font = .browserText(13)
        source.lineBreakMode = .byCharWrapping
        source.preferredMaxLayoutWidth = 340
        source.frame.size = NSSize(width: 340, height: source.intrinsicContentSize.height)
        alert.accessoryView = source
        alert.addButton(withTitle: "Download")
        alert.addButton(withTitle: "Cancel")
        return await alert.beginSheetModal(for: window) == .alertFirstButtonReturn
    }

    func loadPage(_ request: Request) async -> Result<Page, Error> {
        do {
            if !request.initial && !resourcesPending { return .success(try await engine.load(request)) }
            // Consume once. A coalesced resize must never replay a POST.
            var command = request
            command.userAgent = owner?.userAgentOverride
            command.denyRules = owner?.denyRules
            command.challengeHosts = owner?.challengeHosts
            command.traceAPIs = owner?.traceAPIs == true ? true : nil
            command.logResponses = command.traceAPIs == true && activity.isKept ? true : nil
            command.shareSource = isPrivate ? nil : true
            command.cookies = owner?.allowCookies ?? true
            command.requiresFormContext = navigation.requiresFormContext || (!request.initial && navigation.formNavigation)
            command.userActivated = request.initial && navigation.userActivated ? true : nil
            command.submission = navigation.pendingForm
            navigation.pendingForm = nil
            let page = try await engine.load(command) { [weak self] update in
                guard let self, self.generation == request.generation,
                    self.loadBar.active else { return }
                switch update {
                case .exchange(var row):
                    if let trace = row.localResponse {
                        if self.owner?.traceAPIs == true { self.activity.add(response: trace, for: row) }
                        row.localResponse = nil
                    }
                    guard self.displayed != request.generation || self.resourcesPending else { return }
                    self.loadingExchanges.append(row)
                    self.panel?.progressChanged()
                case .consoleLine(let line):
                    guard self.displayed != request.generation || self.resourcesPending else { return }
                    self.loadingConsole.append(line)
                    self.panel?.progressChanged()
                case .uploading(let percent):
                    self.loadBar.uploading(percent)
                    self.status.stringValue = percent == 100 ? "Waiting for server…" : "Uploading… \(percent)%"
                case .received(let completed):
                    self.loadBar.received(completed)
                    self.status.stringValue = completed == 1 ? "Loading… 1 request complete" : "Loading… \(completed) requests complete"
                }
            }
            return .success(page)
        } catch { return .failure(error) }
    }
}
