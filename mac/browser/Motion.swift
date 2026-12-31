import AppKit

// What the browser knows of a page that moves. It asks the helper for a frame
// only when something is due to look different.
@MainActor
final class PageMotion {
    fileprivate(set) var framing = false
    fileprivate var timer: Task<Void, Never>?
    fileprivate weak var surface: TileSurface?
    fileprivate var started: TimeInterval = 0
    fileprivate var wake: TimeInterval?
    fileprivate var followsPointer = false
    fileprivate var asked: Request.Pointer?
    // The page has scripts that hear of keys and of scrolling.
    fileprivate var scripted = false
    // Keys that they haven't heard of, and how far down they know the page to be.
    fileprivate var keys: [Request.Key] = []
    fileprivate var top = 0
    // What was done with form controls that they haven't heard of, and what
    // waits to know whether they stopped a click.
    fileprivate var uses: [Request.Use] = []
    fileprivate var answers: [(id: UUID, then: @MainActor (Bool) -> Void)] = []
    // A click that the page's scripts haven't heard of, and what it does if they
    // let it.
    fileprivate var click: (id: UUID, page: Int, pointer: Request.Pointer, time: TimeInterval, action: (() -> Void)?)?
    // When links or text first moved from where the last layout had them.
    fileprivate var moved: TimeInterval?
    fileprivate(set) var frames = 0
    // The place of the mouse in the window, if it is over the page.
    var mouse: NSPoint?
    var pressed = false
    // The next layout has to replace the geometry, though the size is the same.
    var refreshing = false

    var closed = false

    // Whether a frame is changing the tiles of a surface, so that others have to wait.
    func holds(_ surface: TileSurface) -> Bool { framing && self.surface === surface }

    // The first frame of a new page must never receive the previous page's input.
    func changePage() {
        stop()
        scripted = false
        followsPointer = false
        keys = []
        uses = []
        answers = []
        click = nil
        asked = nil
    }

    // A frame that is being painted goes on to its end.
    func stop() {
        if !framing { timer?.cancel() }
        timer = nil
    }
}

extension Browser {
    private var uptime: TimeInterval { ProcessInfo.processInfo.systemUptime }

    static var reducedMotion: Bool { NSWorkspace.shared.accessibilityDisplayShouldReduceMotion }

    func pointerMoved(to point: NSPoint?, pressed: Bool) {
        motion.mouse = point
        motion.pressed = pressed
        if motion.followsPointer { keepMoving() }
    }

    // The page's scripts can deal with a click, so what it does otherwise, such
    // as following a link, waits for the next frame. That is done anyway if there
    // isn't one soon. The scripts hear of the click however long they take.
    func clicked(at place: NSPoint? = nil, then action: (() -> Void)? = nil) {
        guard motion.followsPointer || action == nil, let view = scroll.documentView as? PageView,
            var pointer = pointer(on: view, at: place ?? motion.mouse) else {
            activity.add(.clickSkipped, "click: not sent, as the page doesn’t follow the pointer or wasn’t under it")
            action?()
            return
        }
        pointer.clicked = true
        let id = UUID()
        let page = generation
        if motion.click != nil { activity.add(.clickReplaced, "click: dropped for a newer one") }
        motion.click = (id, page, pointer, uptime, action)
        activity.add(.click, "click at \(pointer.page.X), \(pointer.page.Y)" + (canMove ? "" : ": waits for \(busy)"))
        keepMoving()
        guard let action else { return }
        Task { [weak self] in
            // A frame that is under way holds up the one with the click.
            repeat { try? await Task.sleep(for: .seconds(1)) } while self?.motion.framing == true && self?.motion.click?.id == id
            guard let self, motion.click?.id == id else { return }
            motion.click = nil
            guard page == generation else { return }
            activity.add(.clickTimeout, "click: not sent within a second, waiting for \(busy)")
            if !motion.closed { action() }
        }
    }

    // The page's scripts hear of a key at the next frame. The view still does
    // what it does with the key. This says whether there are scripts to hear it.
    func keyPressed(_ event: NSEvent) -> Bool {
        let flags = event.modifierFlags
        guard motion.scripted, !flags.contains(.command), motion.keys.count < 16 else { return false }
        let named: [UInt16: String] = [
            36: "Enter", 76: "Enter", 48: "Tab", 49: " ", 51: "Backspace", 53: "Escape", 117: "Delete",
            123: "ArrowLeft", 124: "ArrowRight", 125: "ArrowDown", 126: "ArrowUp",
            115: "Home", 119: "End", 116: "PageUp", 121: "PageDown",
        ]
        guard let key = named[event.keyCode] ?? event.characters, !key.isEmpty, key.utf8.count <= 32 else { return false }
        func held(_ flag: NSEvent.ModifierFlags) -> Bool? { flags.contains(flag) ? true : nil }
        motion.keys.append(Request.Key(key: key, shift: held(.shift), control: held(.control), alt: held(.option)))
        keepMoving()
        return true
    }

    // The page's scripts hear what has been typed into one of its fields.
    // AppKit has already applied the edit, including password pastes. Only
    // report the resulting value. Scripts never arbitrate clipboard commands.
    func controlTyped(_ id: Int, _ value: String) {
        guard motion.scripted, value.utf8.count <= 4096 else { return }
        motion.uses.removeAll { $0.id == id && $0.clicked == nil }
        guard motion.uses.count < 8 else { return }
        motion.uses.append(Request.Use(id: id, value: value))
        keepMoving()
    }

    // The page's scripts hear which options of a menu are now selected. This
    // says whether there are scripts to hear it.
    func controlChosen(_ id: Int, _ selected: [Int]) -> Bool {
        guard motion.scripted else { return false }
        motion.uses.removeAll { $0.id == id && $0.selected != nil }
        guard motion.uses.count < 8 else { return false }
        motion.uses.append(Request.Use(id: id, selected: selected))
        activity.add(.menuChoice, "choice in a menu" + (canMove ? "" : ": waits for \(busy)"))
        keepMoving()
        return true
    }

    func choiceWaits(_ id: Int) -> Bool { motion.uses.contains { $0.id == id && $0.selected != nil } }

    // Without scripts, the renderer still needs checkbox changes for
    // :checked and for subsequent clicks on labels.
    func nativeFormClick(_ id: Int) {
        if motion.scripted { return controlClicked(id) { _ in } }
        guard motion.uses.count < 8 else { return }
        motion.uses.append(Request.Use(id: id, clicked: true))
        keepMoving()
    }

    // Scripts have reset the form already. Otherwise tell the renderer.
    func formReset(_ id: Int) {
        guard motion.scripted else { return nativeFormClick(id) }
        motion.refreshing = true
        render(force: true)
    }

    // The page's scripts can deal with a click on a control, or with Return in
    // a field. What the control does itself waits to hear whether they
    // stopped it, though not for long.
    func controlClicked(_ id: Int, then: @escaping @MainActor (Bool) -> Void) {
        guard motion.scripted, motion.uses.count < 8 else { return then(false) }
        motion.uses.append(Request.Use(id: id, clicked: true))
        let token = UUID()
        motion.answers.append((token, then))
        activity.add(.controlClick, "click on a control" + (canMove ? "" : ": waits for \(busy)"))
        keepMoving()
        Task { [weak self] in
            try? await Task.sleep(for: .seconds(1))
            guard let self, let at = motion.answers.firstIndex(where: { $0.id == token }) else { return }
            activity.add(.controlTimeout, "click on a control: no answer within a second, waiting for \(busy)")
            motion.answers.remove(at: at).then(false)
        }
    }

    // A press of one of the page's buttons, which can come from the keyboard.
    func clicked(_ control: NSView, then action: (() -> Void)? = nil) {
        let box = control.convert(control.bounds.intersection(control.visibleRect), to: nil)
        let mouse = motion.mouse.flatMap { box.contains($0) ? $0 : nil }
        clicked(at: mouse ?? NSPoint(x: box.midX, y: box.midY), then: action)
    }

    private func pointer(on view: PageView) -> Request.Pointer? { pointer(on: view, at: motion.mouse) }

    func pointer(on view: PageView, at place: NSPoint?) -> Request.Pointer? {
        guard let place else { return nil }
        let point = view.convert(place, from: nil)
        guard view.visibleRect.contains(point) else { return nil }
        func whole(_ point: CGPoint) -> Run.Point { .init(X: Int(point.x.rounded(.down)), Y: Int(point.y.rounded(.down))) }
        let fixed = view.tiles?.foreground == nil ? CGPoint(x: 0, y: -1) : view.foregroundPoint(point)
        return Request.Pointer(page: whole(point), fixed: whole(fixed), pressed: motion.pressed)
    }

    // What a click has to wait for, when the page can't move.
    private var busy: String {
        let reasons = [(motion.framing, "a frame"), (loading, "a layout"), (resourcesPending, "resources"),
                       (scheduler != nil || tileTask != nil, "tiles"), (window.occlusionState.contains(.visible) == false, "the window to show"),
                       (displayed != generation, "a page")]
        return reasons.filter(\.0).map(\.1).joined(separator: " and ")
    }

    private func shows(_ surface: TileSurface) -> Bool {
        !motion.closed && !loading && displayed == generation && (scroll.documentView as? PageView)?.tiles === surface
    }

    // Go on with what had to wait for a layout or a frame.
    func settle() {
        guard !motion.closed, !loading, displayed == generation, let view = scroll.documentView as? PageView, view.tiles != nil else { return }
        updateTiles(view)
    }

    // Set a timer for the next frame, if there is to be one. This is called
    // whenever the page has settled or the pointer has moved.
    func keepMoving() {
        guard canMove else { return }
        motion.stop()
        guard let view = scroll.documentView as? PageView, let surface = view.tiles else { return }
        let now = uptime
        var due = motion.wake
        if motion.surface !== surface {
            motion.surface = surface
            motion.moved = nil
            due = now
        } else if motion.click != nil || motion.followsPointer && pointer(on: view) != motion.asked {
            due = now
        } else if !motion.uses.isEmpty || motion.scripted && (!motion.keys.isEmpty || max(0, Int(view.visibleRect.minY)) != motion.top) {
            due = now
        }
        // Text and links catch up when the page is at rest, and otherwise once a second.
        if let moved = motion.moved, now - moved > 1 || (due ?? .infinity) > now + 0.2 {
            motion.moved = nil
            motion.refreshing = true
            render(force: true)
            return
        }
        guard let due else { return }
        let delay = max(due, motion.started + 1.0 / 60) - now
        motion.timer = Task { [weak self] in
            if delay > 0 { try? await Task.sleep(for: .seconds(delay)) }
            guard !Task.isCancelled, let self, canMove, shows(surface) else { return }
            motion.framing = true
            await showFrame(of: view, on: surface)
            motion.framing = false
            settle()
        }
    }

    private func showFrame(of view: PageView, on surface: TileSurface) async {
        motion.started = uptime
        let wasPressed = motion.asked?.pressed == true
        motion.asked = pointer(on: view)
        motion.wake = nil
        let click = motion.click.flatMap { $0.page == generation ? $0 : nil }
        motion.click = nil
        let keys = motion.keys
        motion.keys = []
        let uses = motion.uses
        motion.uses = []
        let answers = motion.answers
        motion.answers = []
        motion.top = max(0, Int(view.visibleRect.minY))
        let layout = surface.layoutInfo
        let request = Request(
            cookieOptOut: owner?.cookieOptOut, cookiePause: cookiePause,
            reducedMotion: Browser.reducedMotion ? true : nil, time: motion.started, pointer: click?.pointer ?? motion.asked,
            keys: keys.isEmpty ? nil : keys, uses: uses.isEmpty ? nil : uses, layoutID: layout.id, top: motion.top, generation: generation, type: "frame", url: "", width: 0, scale: layout.scale)
        var reply: Page?
        var failure = "unexpected reply"
        do {
            reply = try await engine.load(request)
        } catch is StaleLayout {
            failure = "stale layout"
        } catch is TileBusy {
            failure = "engine busy"
        } catch is CancellationError {
            failure = "cancelled"
        } catch is EngineDisconnected {
            failure = "engine disconnected"
        } catch {
            // Keep arbitrary engine messages, URLs and page data out of the activity log.
            failure = String(describing: type(of: error))
        }
        if generation == request.generation, !answers.isEmpty {
            var stopped = false
            if case .frame(_, let change)? = reply { stopped = change.prevented == true }
            for answer in answers { answer.then(stopped) }
        }
        if generation == request.generation {
            let elapsed = uptime - motion.started
            let duration = Int(elapsed * 1000)
            let wait = click.map { Int((motion.started - $0.time) * 1000) }
            let input: String
            if request.pointer?.pressed == true {
                input = wasPressed ? "drag" : "press"
            } else if wasPressed {
                input = click == nil ? "release" : "release and click"
            } else {
                input = click != nil ? "click" : !keys.isEmpty ? "keyboard" : request.pointer != nil ? "move" : "tick"
            }
            if case .frame(_, let change)? = reply {
                let tracing = owner?.traceAPIs == true && (wasPressed || request.pointer?.pressed == true)
                if tracing || click != nil || elapsed > 0.25 || change.told != nil {
                    let detail = tracing ? " [\(input)]" : ""
                    let told = change.told ?? (click == nil ? "nothing told" : "the page has no scripts to tell")
                    let delay = wait.map { " after \($0) ms" } ?? ""
                    activity.add(.frame, "frame\(delay)\(detail): \(told) (\(duration) ms in all)", durationMs: duration, waitMs: wait)
                }
            } else {
                activity.add(.frameFailed, "frame: \(failure) (\(input), layout \(layout.id), \(duration) ms in all)", durationMs: duration, waitMs: wait)
            }
        }
        if click != nil, !motion.closed, !loading, generation == request.generation, shows(surface),
           case .frame(_, let change)? = reply, let address = change.openTab, let owner {
            let tab = owner.makeBrowser(isPrivate: isPrivate)
            tab.address.stringValue = address
            tab.show(tabOf: window)
        }
        if let action = click?.action, !motion.closed, !loading, generation == request.generation {
            var prevented = false
            if case .frame(_, let change)? = reply { prevented = change.prevented == true }
            if !prevented {
                action()
                return
            }
        }
        guard case .frame(let id, let change)? = reply else {
            motion.followsPointer = false
            motion.scripted = false
            return
        }
        // A layout that was asked for meanwhile has all of this in it.
        guard shows(surface) else { return }
        cookieOutcome = change.cookieOutcome
        motion.scripted = change.scripted == true && !isBundledPage(displayedURL)
        if let top = change.scroll {
            motion.top = top
            view.scroll(NSPoint(x: view.visibleRect.minX, y: CGFloat(top)))
        }
        motion.frames += 1
        motion.wake = change.wake
        motion.followsPointer = change.pointer == true
        if change.relayout == true {
            motion.refreshing = true
            render(force: true)
            return
        }
        guard id != layout.id else { return }
        if change.moved == true && motion.moved == nil { motion.moved = motion.started }
        let stale = surface.stale(change)
        let next = layout.moved(to: id)
        let demand = surface.demand.filter { stale.contains($0) }
        do {
            let fresh = try await paint(demand, of: next, on: surface)
            guard shows(surface) else { return }
            try surface.show(next, replacing: stale, with: fresh)
        } catch {
            // The helper has moved on, so the tiles need a whole new layout.
            guard shows(surface) else { return }
            motion.refreshing = true
            render(force: true)
            return
        }
        // What nobody can see is only worth following now and then.
        if surface.visible.allSatisfy({ !stale.contains($0) }), let wake = motion.wake {
            motion.wake = max(wake, motion.started + 0.25)
        }
    }

    // Get the new pixels of some tiles, to be put on screen together.
    private func paint(_ keys: [TileIndex], of layout: TileLayout, on surface: TileSurface) async throws -> [TileIndex: (Data, Frame)] {
        let tiles = keys.map { layout.tile($0) }
        if tiles.isEmpty { return [:] }
        // A big window can need more than all other work may hold at once.
        let bytes = min(surface.memory.flightLimit, tiles.reduce(0) { $0 + Int($1.pixels.rect.width * $1.pixels.rect.height) * 4 })
        await surface.memory.reserve(bytes)
        defer { surface.memory.release(bytes) }
        let engine = engine
        return try await withThrowingTaskGroup(of: (TileIndex, Data, Frame).self) { group in
            for (key, tile) in zip(keys, tiles) {
                group.addTask {
                    let page = try await engine.load(Request(tile: tile, type: "tile", url: "", width: 0, scale: tile.scale))
                    guard case .rgba(let data, let frame) = page else { throw CocoaError(.fileReadCorruptFile) }
                    return (key, data, frame)
                }
            }
            var fresh: [TileIndex: (Data, Frame)] = [:]
            for try await (key, data, frame) in group { fresh[key] = (data, frame) }
            return fresh
        }
    }
}
