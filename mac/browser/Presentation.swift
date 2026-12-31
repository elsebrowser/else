import AppKit

extension Browser {
    func showText(_ text: String, isError: Bool = false) {
        displayedError = isError ? text : nil
        page.frame = scroll.contentView.bounds
        page.autoresizingMask = [.width, .height]
        page.string = text
        scroll.documentView = page
    }

    static func navigationTransition() -> CATransition? {
        guard !reducedMotion else { return nil }
        let fade = CATransition()
        fade.type = .fade
        fade.duration = 0.08
        return fade
    }

    func present(_ result: Result<Page, Error>, for request: Request, replacement: TileSurface? = nil) {
        if replacement != nil {
            CATransaction.begin()
            CATransaction.setDisableActions(true)
        }
        defer { if replacement != nil { CATransaction.commit() } }
        let stopped = scroll.hold == .stopped
        scroll.hold = nil
        do {
            let page = try result.get()
            switch page {
            case .feed, .snapshot, .download, .downloadOffer, .source, .images, .tree, .boxes, .network, .tileStats, .sessionCookies, .rendererFailure, .frame: throw CocoaError(.fileReadCorruptFile)
            case .text(let text):
                showText(text)
                loadBar.finish()
            case .rgba(_, let frame), .layout(let frame, _):
                if request.initial, replacement != nil, let fade = Self.navigationTransition() {
                    scroll.layer?.add(fade, forKey: "transition")
                }
                applyingLayout = true
                defer { applyingLayout = false }
                resourcesPending = !stopped && frame.resourcesPending == true
                motion.refreshing = false
                recordFrame(frame, for: request)
                cookieOutcome = frame.cookieOutcome
                displayedCookieOptOut = request.cookieOptOut == true
                let view = scroll.documentView as? PageView ?? PageView()
                view.isHidden = false
                let density = request.pixelsPerCSSPixel
                if case .layout(_, let layout) = page {
                    view.image = nil
                    view.region = .zero
                    view.tiles = replacement ?? TileSurface(layout: layout)
                } else if case .rgba(let data, _) = page {
                    let pixels = try rgbaImage(data, width: frame.width, height: frame.height)
                    let size = NSSize(width: CGFloat(frame.width) / density, height: CGFloat(frame.height) / density)
                    view.image = NSImage(cgImage: pixels, size: size)
                    let origin = (CGFloat(frame.top) * density).rounded() / density
                    view.region = NSRect(origin: NSPoint(x: 0, y: origin), size: size)
                }
                button("Back")?.isEnabled = frame.back
                button("Forward")?.isEnabled = frame.forward
                let title = pageTitle(frame.title)
                let newTitle = title.isEmpty ? frame.url : title
                if window.title != newTitle {
                    window.title = newTitle
                    owner?.updateTabLists()
                }
                if displayed != generation {
                    motion.changePage()
                    if (action != "load" && action != "follow")
                        || address.stringValue.trimmingCharacters(in: .whitespacesAndNewlines) == currentURL
                    {
                        address.stringValue = frame.url
                    }
                    currentURL = frame.url
                    displayedURL = frame.url
                    document = DisplayedDocument(certificate: frame.certificate, feed: frame.feed, feedURL: frame.feedURL)
                    elsePages.present(frame.url, request: request)
                    displayedJavaScriptDisabled = frame.javaScriptDisabled == true
                    if temporaryScriptHost != scriptHost { temporaryScriptHost = nil }
                    displayedScriptRestrictions = request.scriptRestrictions
                    displayedTrustedFontsOnly = request.trustedFontsOnly == true
                    displayedBlockingDisabled = request.disableDomainBlocking == true
                    displayedCrossSiteBlockingDisabled = request.disableCrossSiteBlocking == true
                }
                // Keep the view's local coordinate space in CSS pixels. AppKit maps
                // input, selection and scrolling through the same transform as the image.
                let offset = restoredTop(height: CGFloat(frame.documentHeight), viewport: scroll.contentSize.height / request.zoom,
                    fallback: displayed == generation ? scroll.documentVisibleRect.minY : CGFloat(frame.target))
                view.browser = self
                // A scroll can resolve an image's intrinsic size and reflow the page.
                let resized = !request.pixelsOnly || (tiled && view.bounds.height != CGFloat(max(frame.documentHeight, frame.fixedLayer?.documentHeight ?? 0)))
                if resized || frame.scrollDependent == true {
                    view.setGeometry(frame, newPage: displayed != generation)
                }
                displayedZoom = request.zoom
                if resized {
                    let width = scroll.contentSize.width
                    let height = CGFloat(max(frame.documentHeight, frame.fixedLayer?.documentHeight ?? 0))
                    view.setFrameSize(NSSize(width: width, height: height * request.zoom))
                    view.setBoundsSize(NSSize(width: width / request.zoom, height: height))
                }
                displayedError = nil
                if scroll.documentView !== view { scroll.documentView = view }
                if resized || frame.fixedLayer != nil {
                    view.forms.update(frame, on: view, reset: request.initial)
                    view.updateReadingOrder()
                    address.nextKeyView = view
                    if displayed != generation && window.firstResponder !== address.currentEditor() {
                        window.makeFirstResponder(view)
                    }
                }
                view.scroll(NSPoint(x: 0, y: offset))
                displayed = generation
                if !resourcesPending {
                    loadingExchanges = []
                    loadingConsole = []
                }
                commitSession(view, for: request)
                view.pinForeground()
                if tiled { updateTiles(view) } else { loadBar.finish() }
                view.needsDisplay = true
                window.invalidateCursorRects(for: view)
            }
            status.stringValue = window.title
            if !isPrivate, request.initial, !isBundledPage(displayedURL),
                owner?.allowCookies == true, owner?.cookieStore.hasError == true {
                status.stringValue = "Couldn’t access saved cookies. Check Keychain access and storage."
            }
            if !isPrivate, request.initial, request.format == nil, displayed == generation, !formNavigation, let owner, owner.rememberHistory {
                do {
                    try owner.history.record(.init(title: window.title, address: displayedURL))
                    if SavedPages.historyAddress(displayedURL) { owner.refreshHistory() }
                }
                catch { status.stringValue = "Couldn’t save history · \(error.localizedDescription)" }
            }
        } catch {
            loadBar.cancel()
            resourcesPending = false
            latest = nil
            temporaryScriptHost = nil
            displayed = -1
            navigationFailed()
            if request.format != nil && !(error is EngineDisconnected) {
                setFormatsEnabled(true)
            } else {
                updateFormats([])
            }
            window.title = "Page unavailable"
            showText(error.localizedDescription, isError: true)
            if error is EngineDisconnected {
                button("Back")?.isEnabled = false
                button("Forward")?.isEnabled = false
            }
            if (error as? EngineDisconnected)?.signingFailure == true {
                status.stringValue = "Couldn’t start the browser engine · Check app signing"
            } else {
                status.stringValue = requiresFormContext
                    ? "Return to the original page to submit the form again"
                    : "Couldn’t load page · Press ⌘R to retry"
            }
        }
    }
}
