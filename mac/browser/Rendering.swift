import AppKit

extension Browser {
    func resetLayoutForNavigation() {
        styleUpdatePending = false
        resourcesPending = false
        retryingLayout = false
    }

    func windowDidChangeBackingProperties(_ notification: Notification) {
        viewportChanged(notification)
    }

    @objc func viewportChanged(_ notification: Notification) {
        guard latest != nil || (displayed >= 0 && displayed == generation) else { return }
        // During a drag, finish one viewport before starting the newest width.
        // Cancelling every few pixels could starve the display until mouse-up.
        if tiled, window.inLiveResize, loading, displayed == generation {
            resizePending = true
            return
        }
        render(force: false)
    }

    @objc func scrolled(_ notification: Notification) {
        guard !applyingLayout, let view = scroll.documentView as? PageView, displayed == generation else { return }
        recordScroll(view)
        view.pinForeground()
        panel?.updateHover()
        if tiled {
            if !loading {
                if needsScrollSnapshot(view) { render(force: true) }
                else { updateTiles(view) }
            }
            return
        }
        let visible = scroll.documentVisibleRect
        // A rapid reversal may return to the current region while a distant one is in flight.
        if loading, let latest, latest.pixelsOnly {
            if abs(CGFloat(latest.top) - visible.minY) >= visible.height / 2 {
                render(force: false)
            }
            return
        }
        let margin = visible.height / 3
        if (view.region.minY > 0 && visible.minY < view.region.minY + margin)
            || (view.region.maxY < view.bounds.height && visible.maxY > view.region.maxY - margin)
        {
            render(force: false)
        }
    }

    private func needsScrollSnapshot(_ view: PageView) -> Bool {
        let top = max(0, Int(scroll.documentVisibleRect.minY))
        return view.tiles?.layoutInfo.needsSnapshot(at: top) == true
    }

    func boxScrolled(_ view: PageView) {
        guard displayed == generation, scroll.documentView === view else { return }
        render(force: true)
    }

    func cancelTileWork() {
        scheduler?.cancel()
        scheduler = nil
        tileTask?.cancel()
        tileTask = nil
    }

    private func recordNavigation(at now: TimeInterval) {
        metrics.navigation = now - metrics.navigationStart
        if let owner, owner.startup == nil { owner.startup = now - appStart }
    }

    func render(force: Bool) {
        guard let viewport = renderViewport(retryingLayout: retryingLayout) else { return }
        if tiled, !force, viewport.pixelsOnly, let view = viewport.view,
            view.tiles?.layoutInfo.scale == viewport.scale, !loading {
            updateTiles(view)
            return
        }
        let request = renderRequest(for: viewport)
        guard force || request != latest else { return }
        cancelTileWork()
        latest = request
        guard !loading else { return }
        loading = true

        Task {
            if displayed != generation || resourcesPending {
                button("Reload")?.image = NSImage(systemSymbolName: "xmark", accessibilityDescription: "Stop")
                button("Reload")?.toolTip = "Stop"
            }
            defer {
                loading = false
                owner?.enforceLayoutBudget()
                updateAddressBar()
                defer { settle() }
                button("Reload")?.toolTip = "Reload"
                button("Reload")?.image = NSImage(
                    systemSymbolName: "arrow.clockwise", accessibilityDescription: "Reload")
                if resizePending {
                    resizePending = false
                    if displayed == generation { render(force: false) }
                }
            }
            // Keep only the newest viewport while Go paints the previous one.
            while let request = latest {
                let started = ProcessInfo.processInfo.systemUptime
                let form = formToSend
                var result = await loadPage(request)
                let took = ProcessInfo.processInfo.systemUptime - started
                if took > 0.25, request.generation == generation {
                    let duration = Int(took * 1000)
                    let label = request.initial ? "page of \(URL(string: request.url)?.host ?? "the app")" : request.type
                    activity.add(request.initial ? .slowNavigation : .slowRender, "\(label): \(duration) ms", durationMs: duration)
                }
                if case .success(.download(let message)) = result, request.generation == generation {
                    restoreAfterNavigation(message)
                    return
                }
                if case .success(.downloadOffer(let name, let host, let size)) = result, request.generation == generation {
                    let agreed = await confirmDownload(name, host: host, size: size, form: form != nil)
                    // The user may have gone elsewhere while the prompt was open.
                    guard request == latest else { continue }
                    guard request.generation == generation else { return }
                    guard agreed else {
                        restoreAfterNavigation("Download cancelled")
                        return
                    }
                    // Nothing was read of the first response, so ask for the file again.
                    var download = request
                    download.download = true
                    formToSend = form
                    latest = download
                    continue
                }
                if request != latest {
                    // Scrolling can outrun the pipe. Display useful intermediate rows
                    // without accepting obsolete layouts or navigations.
                    guard let latest, request.pixelsOnly, latest.pixelsOnly,
                        request.generation == latest.generation, request.width == latest.width,
                        request.scale == latest.scale, request.zoom == latest.zoom,
                        case .success(.rgba(_, let frame)) = result, frame.top <= latest.top,
                        CGFloat(frame.height) / request.pixelsPerCSSPixel
                            >= CGFloat(latest.top + latest.viewport - frame.top)
                    else { continue }
                }
                switch result {
                case .success(.rgba(_, let frame)), .success(.layout(let frame, _)):
                    if request.initial && scroll.hold == .loading { scroll.hold = .painting }
                    // Redirects and history traversal can reveal a different host.
                    // Reflow the same generation before presenting its first frame.
                    if request.initial, DomainSettings.domain(for: frame.url) != DomainSettings.domain(for: request.url),
                       selectZoom(siteZoom(for: frame.url)) {
                        render(force: true)
                        continue
                    }
                    let now = ProcessInfo.processInfo.systemUptime
                    metrics.recordFrame(frame, started: started, received: now)
                    if request.initial && !tiled { recordNavigation(at: now) }
                default: break
                }
                // Keep the old pixels until every visible replacement tile is ready.
                var replacement: TileSurface?
                if case .success(.layout(let frame, let layout)) = result,
                    let old = (scroll.documentView as? PageView)?.tiles,
                    old.layoutInfo.session == layout.session, old.retainedBytes > 0,
                    !request.initial || (scroll.holdingPage && !inactive) {
                    do {
                        replacement = try await prepareViewport(layout, for: request, target: frame.target)
                    } catch {
                        guard request == latest else { continue }
                        if error is StaleLayout, !retryingLayout {
                            retryingLayout = true
                            continue
                        }
                        result = .failure(error)
                    }
                    guard request == latest else { continue }
                    retryingLayout = false
                    if request.initial, replacement != nil { recordNavigation(at: ProcessInfo.processInfo.systemUptime) }
                }
                let updateStart = ProcessInfo.processInfo.systemUptime
                if request.updateStyles == true && request == latest { styleUpdatePending = false }
                present(result, for: request, replacement: replacement)
                metrics.update = ProcessInfo.processInfo.systemUptime - updateStart
                if request.initial { elsePages.refresh(in: self) }
                if request.initial || displayed == -1 {
                    panel?.pageChanged()
                } else if !request.pixelsOnly {
                    panel?.layoutChanged()
                }
                // Coalesce motion while a viewport-dependent paint is in flight.
                if request == latest, case .success(.layout) = result, displayed == generation,
                   let view = scroll.documentView as? PageView,
                   needsScrollSnapshot(view) || (resourcesPending && !inactive && tileTask == nil) {
                    render(force: true)
                }
                if request == latest { break }
            }
        }
    }

    private func prepareViewport(_ layout: TileLayout, for request: Request, target: Int) async throws -> TileSurface {
        let surface = TileSurface(layout: layout)
        let reload = request.initial && request.action == "reload" && layout.reuseDocumentFrom != nil
        if reload || ((request.pixelsOnly || motion.refreshing) && displayed == generation), let old = (scroll.documentView as? PageView)?.tiles {
            surface.reuseDocument(from: old)
        }
        while request == latest {
            // New documents paint at their destination. Reflows follow scrolling
            // in the current document while the helper paints.
            surface.update(replacementViewport(for: layout, zoom: request.zoom, target: request.initial ? target : nil))
            guard surface.missing != nil else { break }
            try await paintDemand(on: surface)
        }
        return surface
    }

    private func paintDemand(on surface: TileSurface) async throws {
        let batch = TileScheduler(surface: surface, engine: engine) { [self] tile, key in
            try await paintTile(tile, at: key, on: surface)
        }
        scheduler = batch
        defer { if scheduler === batch { scheduler = nil } }
        try await batch.run()
    }

    private func paintTile(_ tile: TileRequest, at key: TileIndex, on surface: TileSurface) async throws {
        let bytes = Int(tile.pixels.rect.width * tile.pixels.rect.height) * 4
        try Task.checkCancellation()
        await surface.memory.reserve(bytes)
        defer { surface.memory.release(bytes) }
        try Task.checkCancellation()
        let request = Request(tile: tile, type: "tile", url: "", width: 0, scale: tile.scale)
        let start = ProcessInfo.processInfo.systemUptime
        let result = try await engine.load(request)
        try Task.checkCancellation()
        guard case .rgba(let data, let frame) = result else { throw CocoaError(.fileReadCorruptFile) }
        let received = ProcessInfo.processInfo.systemUptime
        try surface.install(data, frame: frame, at: key)
        if !resourcesPending, loadBar.active, displayed == generation, (scroll.documentView as? PageView)?.tiles === surface {
            loadBar.painted(surface)
        }
        metrics.recordTile(frame, bytes: data.count, started: start, received: received,
            installed: ProcessInfo.processInfo.systemUptime)
    }

    func updateTiles(_ view: PageView) {
        guard let surface = view.tiles else { return }
        if inactive {
            surface.discard(hidden: true)
            return
        }
        view.invalidateOverlay()
        surface.update(scroll.documentVisibleRect, prepared: view.preparedContentRect, prefetch: !resourcesPending)
        if !resourcesPending && displayed == generation { loadBar.painted(surface) }
        if let scheduler {
            scheduler.refresh()
            return
        }
        guard tileTask == nil, !motion.holds(surface) else { return }
        guard surface.needsTiles else { return keepMoving() }
        tileTask = Task {
            defer {
                if !Task.isCancelled {
                    tileTask = nil
                    keepMoving()
                }
            }
            do {
                // A scroll can arrive after the batch completes and before
                // this task resumes on the main actor.
                while !Task.isCancelled && surface.needsTiles {
                    try await paintDemand(on: surface)
                }
                guard !Task.isCancelled else { return }
                retryingLayout = false
                if metrics.navigation == nil {
                    let now = ProcessInfo.processInfo.systemUptime
                    recordNavigation(at: now)
                }
                if resourcesPending && displayed == generation && !inactive {
                    // The helper finishes deferred assets on the next layout of
                    // this generation. Keep the preview until both planes are ready.
                    render(force: true)
                    return
                }
            } catch {
                guard !Task.isCancelled, view.tiles === surface, let latest else { return }
                if error is StaleLayout, !retryingLayout {
                    retryingLayout = true
                    render(force: true)
                    return
                }
                present(.failure(error), for: latest)
                panel?.pageChanged()
            }
        }
    }
}
