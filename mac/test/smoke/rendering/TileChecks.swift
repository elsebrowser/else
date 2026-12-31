import AppKit

// Exercise the real pipe and control when a painted tile reaches the window.
@MainActor
private final class DelayedTiles: Engine {
    let helper: ProcessEngine
    nonisolated var processID: pid_t? { helper.processID }
    nonisolated func stopLoading() { helper.stopLoading() }
    nonisolated func close() { helper.close() }
    var requests = 0
    var priorities: [Int] = []
    func prioritize(_ tile: TileRequest, priority: Int) { priorities.append(priority) }
    var pause = false
    var pauseColumn = 0
    var delayed: CheckedContinuation<Void, Never>?
    var stale = false

    init(_ executable: URL) { helper = ProcessEngine(executable: executable) }

    func load(_ request: Request, progress: LoadProgress?) async throws -> Page {
        requests += 1
        let reply = try await helper.load(request, progress: progress)
        guard let tile = request.tile, case .rgba(var pixels, let frame) = reply else { return reply }
        if stale {
            stale = false
            throw StaleLayout()
        }
        if pause && tile.column == pauseColumn {
            pause = false
            await withCheckedContinuation { delayed = $0 }
        }
        // Each row has a distinct solid colour. Replace the pixels after receipt.
        _ = pixels.withUnsafeMutableBytes { buffer in
            buffer.initializeMemory(as: UInt32.self, repeating: tile.row == 0 ? 0xff0000ff : 0xff00ff00)
        }
        return .rgba(pixels, frame)
    }
}

extension Smoke {
    static func checkGeometry() throws {
        let sticky = StickyRange(start: 90, end: 690, top: 8)
        precondition(sticky.origin(scroll: 0) == 90)
        precondition(sticky.origin(scroll: 82) == 90)
        precondition(sticky.origin(scroll: 120.5) == 128.5)
        precondition(sticky.origin(scroll: 900) == 690)

        // Keep this byte-for-byte identical to TestGeometryWireBytes in Go.
        let hex = "010000000100000001000000" +
            "fdffffff040000000500000006000000000000000b0000000500000003000000" +
            "ffffffff050000000500000061f09f9982" +
            "030000000400000005000000060000000700000000000000030000000000000075726c" +
            "010000000200000003000000040000000000000000000000040000000000000067726162"
        let bytes = Data(stride(from: 0, to: hex.count, by: 2).map {
            UInt8(hex.dropFirst($0).prefix(2), radix: 16)!
        })
        let (runs, links, cursors) = try Run.decodeGeometry(bytes)
        precondition(runs.count == 1 && runs[0].Text == "a🙂" && runs[0].ends == [-1, 5, 5])
        precondition(runs[0].rect == CGRect(x: -3, y: 4, width: 8, height: 2) && runs[0].group == nil && runs[0].inert == true && runs[0].joined == true && runs[0].paragraph == true)
        precondition(links.count == 1 && links[0].group == 7 && links[0].Text == "url" && links[0].ends == nil && links[0].inert == nil && links[0].joined == nil)
        precondition(cursors.map(\.Text) == ["grab"] && cursors[0].rect == CGRect(x: 1, y: 2, width: 2, height: 2))
        let empty = try Run.decodeGeometry(Data(count: 12))
        precondition(empty.runs.isEmpty && empty.links.isEmpty)
        for length in 0..<bytes.count {
            precondition((try? Run.decodeGeometry(bytes.prefix(length))) == nil)
        }
        for offset in [0, 4, 8, 36, 40, 56, 95] {
            var invalid = bytes
            invalid[offset] = 255
            precondition((try? Run.decodeGeometry(invalid)) == nil)
        }
        precondition((try? Run.decodeGeometry(bytes + Data([0]))) == nil)
    }

    static func checkTranslucentTile() throws {
        // A tile already includes the background. Leaving a placeholder underneath
        // would composite the alpha twice and make this canvas too dark.
        func frame(_ fields: String) throws -> Frame {
            let json = """
            {"width":1,"height":1,"scale":1,"layoutID":1,"documentHeight":1,"target":0,"top":0,
             "back":false,"forward":false,"url":"","title":"",\(fields)}
            """
            return try JSONDecoder().decode(Frame.self, from: Data(json.utf8))
        }
        let header = try frame("""
            "type":"layout","zoom":1,"documentWidth":1,"background":[10,20,30,128],
            "grid":{"tileSize":512,"columns":1,"rows":1}
            """)
        let request = Request(type: "layout", url: "", width: 1, scale: 1)
        let layout = try TileLayout(header, request: request, session: 1)
        precondition(!layout.needsSnapshot(at: 100))
        var moving = header
        moving.scrollDependent = true
        let scrolled = try TileLayout(moving, request: request, session: 1)
        precondition(!scrolled.needsSnapshot(at: request.top) && scrolled.needsSnapshot(at: 1))
        moving.stableScroll = [0, 100]
        moving.reuseDocumentFrom = layout.id
        let pinned = try TileLayout(moving, request: request, session: 1)
        precondition(!pinned.needsSnapshot(at: 100) && pinned.needsSnapshot(at: 101))
        let surface = TileSurface(layout: layout)
        surface.update(surface.bounds)
        func alpha() -> UInt8 {
            let context = CGContext(data: nil, width: 1, height: 1, bitsPerComponent: 8,
                bytesPerRow: 4, space: CGColorSpaceCreateDeviceRGB(),
                bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
            surface.layer!.render(in: context)
            return context.data!.load(fromByteOffset: 3, as: UInt8.self)
        }
        precondition(alpha() == 128)
        let box = #"{"Min":{"X":0,"Y":0},"Max":{"X":1,"Y":1}}"#
        let tile = try frame("""
            "type":"tile","bytes":4,"tile":{"column":0,"row":0,"tileSize":512,"opaque":false,
            "css":\(box),"pixels":\(box)}
            """)
        try surface.install(Data([10, 20, 30, 128]), frame: tile, at: surface.missing!)
        precondition(alpha() == 128)
        let replacement = TileSurface(layout: pinned)
        replacement.reuseDocument(from: surface)
        replacement.update(replacement.bounds)
        precondition(replacement.missing == nil && replacement.cacheHits == 1 && replacement.retainedBytes == 4)
        precondition(surface.retainedBytes == 4 && alpha() == 128)
        let restarted = TileSurface(layout: try TileLayout(moving, request: request, session: 2))
        restarted.reuseDocument(from: surface)
        precondition(restarted.retainedBytes == 0)
        moving.reuseDocumentFrom = 999
        let stale = TileSurface(layout: try TileLayout(moving, request: request, session: 1))
        stale.reuseDocument(from: surface)
        precondition(stale.retainedBytes == 0)
    }

    static func checkTileGrid(_ executable: URL) async throws {
        let engine = ProcessEngine(executable: executable)
        defer { engine.close() }
        let pool = TileMemory(retained: 1, inFlight: 8)
        await pool.reserve(6)
        let waiting = Task { await pool.reserve(4) }
        await Task.yield()
        precondition(pool.inFlight == 6)
        pool.release(6)
        await waiting.value
        precondition(pool.inFlight == 4 && pool.peakFlight == 6)
        pool.release(4)
        for (scale, zoom) in [(1, 1.0), (2, 1.0), (1, 0.67), (2, 1.25)] {
            var request = Request(action: "load", geometry: "binary-v2", scheduling: TileLayout.scheduling, initial: true,
                viewport: 400, zoom: zoom, generation: 1, type: "layout",
                url: "else:welcome", width: 960, scale: scale)
            guard case .layout(let frame, let layout) = try await engine.load(request)
            else { fatalError("Missing binary layout") }
            request.geometry = nil
            guard case .layout(let json, _) = try await engine.load(request)
            else { fatalError("Missing JSON layout") }
            precondition(frame.geometry == "binary-v2" && json.geometry == nil)
            precondition(frame.runs == json.runs && frame.links == json.links && json.layoutID == layout.id)
            precondition(frame.requestID != json.requestID)
            let surface = TileSurface(layout: layout, memory: pool)
            surface.update(surface.bounds)
            var count = 0
            let scheduler = TileScheduler(surface: surface, engine: engine) { tile, key in
                let req = Request(tile: tile, type: "tile", url: "", width: 0, scale: scale)
                guard case .rgba(let pixels, let reply) = try await engine.load(req)
                else { fatalError("Missing tile") }
                try surface.install(pixels, frame: reply, at: key)
                count += pixels.count
                let layer = surface.layer!.sublayers!.last!
                precondition(layer.isOpaque && layer.contentsScale == layout.density)
                precondition(layer.animationKeys()?.isEmpty != false)
                let rect = tile.pixels.rect
                precondition(abs(layer.frame.minX * layout.density - rect.minX) < 0.001)
                precondition(abs((surface.bounds.height - layer.frame.maxY) * layout.density - rect.minY) < 0.001)
                precondition(abs(layer.frame.width * layout.density - rect.width) < 0.001)
                precondition(abs(layer.frame.height * layout.density - rect.height) < 0.001)
                if key.column == 0 && key.row == 0 {
                    do {
                        try surface.install(pixels.dropLast(), frame: reply, at: key)
                        fatalError("Accepted short payload")
                    } catch is CocoaError {}
                }
            }
            try await scheduler.run()
            engine.trim()
            let statsRequest = Request(type: "tileStats", url: "", width: 0, scale: 1)
            guard case .tileStats(let stats) = try await engine.load(statsRequest) else { fatalError() }
            precondition(stats.painted >= surface.visible.count && stats.peakReservedBytes > 0)
            precondition(count == frame.width * frame.height * 4 && count == surface.retainedBytes)
            // Compare Core Animation's composited output to the original full RGBA image.
            request.type = "load"
            request.viewport = 0
            guard case .rgba(let reference, _) = try await engine.load(request) else { fatalError("Missing frame") }
            let context = CGContext(
                data: nil, width: frame.width, height: frame.height, bitsPerComponent: 8,
                bytesPerRow: 4 * frame.width, space: CGColorSpaceCreateDeviceRGB(),
                bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
            context.translateBy(x: 0, y: CGFloat(frame.height) - surface.bounds.height * layout.density)
            context.scaleBy(x: layout.density, y: layout.density)
            surface.layer!.render(in: context)
            let composite = Data(bytes: context.data!, count: count)
            precondition(composite == reference, "Tile composite mismatch at scale \(scale) and zoom \(zoom)")
            surface.update(CGRect(x: 0, y: 0, width: 1, height: 1))
            precondition(surface.layer?.sublayers?.count == 1)
            let side = Int((CGFloat(layout.grid.tileSize) * layout.density).rounded())
            precondition(surface.retainedBytes == side * side * 4)
            precondition(pool.retained == surface.retainedBytes)
            surface.discard(hidden: true)
            precondition(pool.retained == 0)
        }
    }

    static func checkTileResize(_ executable: URL) async throws {
        let engine = DelayedTiles(executable)
        let browser = Browser(engine: engine, tiled: true)
        defer { browser.window.close() }
        func resize(_ width: CGFloat) {
            browser.window.setContentSize(CGSize(width: width, height: 350))
            browser.window.contentView!.layoutSubtreeIfNeeded()
        }
        resize(680)
        browser.submit(self)
        let view = try await ready(browser)
        view.scroll(CGPoint(x: 0, y: 80))
        try await ready(browser)
        let original = view.tiles!
        let links = view.links
        let offset = view.visibleRect.minY

        // Stall the second column after the first has painted. The old layout
        // should remain attached with its matching hit and accessibility geometry.
        func holdResize(_ width: CGFloat) async throws -> CheckedContinuation<Void, Never> {
            engine.pauseColumn = 1
            engine.pause = true
            engine.delayed = nil
            resize(width)
            let deadline = SuspendingClock.now + .seconds(5)
            while engine.delayed == nil && SuspendingClock.now < deadline {
                try await Task.sleep(for: .milliseconds(5))
            }
            guard let reply = engine.delayed else { fatalError("No pending resize tile") }
            CATransaction.flush()
            precondition(view.tiles === original && original.superview === view && !view.isHidden,
                "Partial resize replaced the displayed tiles")
            precondition(original.missing == nil && view.links == links && view.visibleRect.minY == offset)
            return reply
        }

        let obsolete = try await holdResize(740)
        precondition(original.memory.inFlight > 0)
        resize(990)
        obsolete.resume()
        let current = try await holdResize(900)
        current.resume()
        try await ready(browser)
        precondition(view.tiles !== original && original.superview == nil)
        precondition(view.tiles!.layoutInfo.width == Int(browser.scroll.contentSize.width))
        precondition(view.links != links && view.visibleRect.minY == offset)
        precondition(view.subviews.compactMap { $0 as? TileSurface }.count == 1)
        browser.setInactive(true)
        precondition(view.tiles!.retainedBytes == 0)
        browser.setInactive(false)
        try await ready(browser)
        precondition(view.tiles!.retainedBytes > 0 && view.tiles!.missing == nil)
        precondition(original.memory.inFlight == 0)
    }

    static func checkStickyScroll(_ browser: Browser, address: String, backdrop: Bool = false) async throws {
        browser.openAddress(address)
        let view = try await ready(browser)
        let first = view.tiles!
        precondition((first.backdrop != nil) == backdrop)
        func scroll(_ y: Int, menu: Int) async throws -> TileSurface {
            view.scroll(CGPoint(x: 0, y: y))
            try await ready(browser)
            precondition(view.linkIndex(at: CGPoint(x: 5, y: y + menu + 10)) != nil)
            if backdrop {
                let surface = view.tiles!
                let background = surface.backdrop!
                precondition(background.frame.minY == view.visibleRect.minY)
                precondition(view.subviews.firstIndex(of: background)! < view.subviews.firstIndex(of: surface)!)
                precondition(background.pixels.layer?.sublayers?.count ==
                    surface.layoutInfo.fixedKeys.filter { $0.plane == .backdrop }.count)
            }
            return view.tiles!
        }
        let moving = try await scroll(40, menu: 92)
        precondition(moving === first && first.layoutInfo.bands.count == 2)
        precondition(view.linkIndex(at: CGPoint(x: 5, y: 40 + 32 + 10)) == nil)
        let pinned = try await scroll(100, menu: 32)
        let further = try await scroll(190, menu: 32)
        precondition(pinned === first && pinned === further)
        let back = try await scroll(20, menu: 112)
        precondition(back === first)
    }

    static func checkTileScroll(_ executable: URL) async throws {
        let engine = DelayedTiles(executable)
        let browser = Browser(engine: engine, tiled: true)
        defer { browser.window.close() }
        browser.window.setContentSize(CGSize(width: 480, height: 300))
        browser.submit(self)
        let view = try await ready(browser)
        func key(_ code: UInt16) {
            view.keyDown(with: NSEvent.keyEvent(
                with: .keyDown, location: .zero, modifierFlags: [], timestamp: 0,
                windowNumber: browser.window.windowNumber, context: nil, characters: "",
                charactersIgnoringModifiers: "", isARepeat: false, keyCode: code)!)
        }
        let first = view.tiles!
        let start = engine.requests
        precondition(first.visible.count == 1 && first.layer?.sublayers?.count == 1)
        let top = first.layer!.sublayers![0]
        precondition(abs(first.convert(top.frame, to: view).minY) < 0.001)
        view.scroll(CGPoint(x: 0, y: 64))
        precondition(browser.tileTask == nil && engine.requests == start)
        key(119)
        try await ready(browser)
        precondition(engine.requests == start + 1 && first.layer?.sublayers?.count == 2)
        let bottom = first.layer!.sublayers![1]
        precondition(abs(first.convert(bottom.frame, to: view).minY - 512) < 0.001)
        func color(_ layer: CALayer) -> UInt32 {
            let image = layer.contents as! CGImage
            return (image.dataProvider!.data! as Data).withUnsafeBytes { $0.loadUnaligned(as: UInt32.self) }
        }
        precondition(color(top) == 0xff0000ff && color(bottom) == 0xff00ff00)
        key(115)
        precondition(view.visibleRect.minY == 0)
        key(121)
        precondition(view.visibleRect.minY > 0)
        key(116)
        precondition(view.visibleRect.minY == 0)
        key(119)
        try await ready(browser)
        precondition(engine.requests == start + 1 && view.tiles === first)
        view.selectAll(self)
        let overlay = view.subviews.last as! PageOverlay
        precondition(!overlay.isHidden && overlay.bounds == view.visibleRect)
        precondition(view.hitTest(view.convert(view.visibleRect.origin, to: view.superview)) !== overlay)

        engine.pause = true
        browser.reload(self)
        let deadline = SuspendingClock.now + .seconds(5)
        while engine.delayed == nil && SuspendingClock.now < deadline {
            try await Task.sleep(for: .milliseconds(5))
        }
        guard let delayed = engine.delayed else { fatalError("No delayed tile") }
        try await Task.sleep(for: .milliseconds(160))
        let bar = browser.loadBar
        precondition(bar.active && !bar.isHidden && bar.fraction >= 0.9 && bar.fraction < 1)
        precondition(bar.frame.maxY == browser.scroll.frame.maxY && bar.frame.width == browser.scroll.frame.width)
        precondition(bar.hitTest(.zero) == nil)
        let obsolete = view.tiles!
        precondition(obsolete !== first && obsolete.retainedBytes == 0)
        browser.zoomIn(self)
        delayed.resume()
        try await ready(browser)
        precondition(obsolete.retainedBytes == 0 && view.tiles !== obsolete)
        precondition(!bar.active && bar.fraction == 1)
        engine.stale = true
        browser.reload(self)
        try await ready(browser)
        precondition(!engine.stale && view.tiles!.retainedBytes > 0)
    }
}

extension Smoke {
    static func checkScheduler(_ executable: URL) async throws {
        let json = """
        {"type":"layout","layoutID":1,"zoom":1,"scale":1,"width":192,"height":448,
         "url":"","title":"","top":0,"target":0,"back":false,"forward":false,
         "documentHeight":448,"documentWidth":192,"background":[255,255,255,255],
         "scheduling":"concurrent-v1","grid":{"tileSize":64,"columns":3,"rows":7}}
        """
        let frame = try JSONDecoder().decode(Frame.self, from: Data(json.utf8))
        let request = Request(scheduling: TileLayout.scheduling, type: "layout", url: "", width: 192, scale: 1)
        let layout = try TileLayout(frame, request: request, session: 1)
        let pool = TileMemory(retained: 6 * 16384)
        let surface = TileSurface(layout: layout, memory: pool)
        let engine = DelayedTiles(executable)
        var started: [TileRequest] = []
        var active = 0
        var cancelled = 0
        var paused = true
        var busy = true
        let second = TileSurface(layout: layout, memory: pool)
        func paint(_ tile: TileRequest, _ key: TileIndex, on target: TileSurface) async throws {
            started.append(tile)
            active += 1
            precondition(active <= 4)
            defer { active -= 1 }
            while paused && !Task.isCancelled { await Task.yield() }
            if Task.isCancelled {
                cancelled += 1
                throw CancellationError()
            }
            if busy {
                busy = false
                throw TileBusy()
            }
            func box(_ rect: Run.Box) -> String {
                """
                {"Min":{"X":\(rect.Min.X),"Y":\(rect.Min.Y)},"Max":{"X":\(rect.Max.X),"Y":\(rect.Max.Y)}}
                """
            }
            let width = tile.pixels.Max.X - tile.pixels.Min.X, height = tile.pixels.Max.Y - tile.pixels.Min.Y
            let bytes = width * height * 4
            let json = """
            {"width":\(width),"height":\(height),"scale":\(tile.scale),"layoutID":1,"documentHeight":0,"target":0,"top":0,
             "back":false,"forward":false,"url":"","title":"","type":"tile","bytes":\(bytes),
             "tile":{"column":\(key.column),"row":\(key.row),"tileSize":\(tile.tileSize),"opaque":false,
             "css":\(box(tile.css)),"pixels":\(box(tile.pixels))}}
            """
            let reply = try JSONDecoder().decode(Frame.self, from: Data(json.utf8))
            try target.install(Data(count: bytes), frame: reply, at: key)
        }
        let scheduler = TileScheduler(surface: surface, engine: engine) { tile, key in
            try await paint(tile, key, on: surface)
        }
        func move(_ y: CGFloat, prepared: CGFloat = 0) {
            surface.update(CGRect(x: 0, y: y, width: 192, height: 48),
                prepared: CGRect(x: 0, y: 0, width: 192, height: prepared), prefetch: true)
            scheduler.refresh()
        }
        func waitFor(_ count: Int) async throws {
            let deadline = SuspendingClock.now + .seconds(2)
            while started.count < count && SuspendingClock.now < deadline {
                try await Task.sleep(for: .milliseconds(2))
            }
            precondition(started.count == count && active == 4)
        }
        move(0)
        precondition(surface.demand.map(\.row) == [0, 0, 0, 1, 1, 1])
        move(12)
        let operation = Task { try await scheduler.run() }
        try await waitFor(4)
        precondition(started.filter { $0.priority == 0 }.count == 3)
        precondition(started.filter { $0.priority == 2 }.count == 1)
        move(12, prepared: 128)
        move(64, prepared: 192)
        try await waitFor(7)
        precondition(cancelled == 3 && engine.priorities == [1, 0])
        precondition(started.last!.priority == 1)
        // A reversal promotes no duplicate work. The obsolete row is cancelled.
        move(54)
        try await waitFor(8)
        precondition(cancelled == 4 && started.last!.row == 0)
        paused = false
        try await operation.value
        precondition(!surface.needsTiles && active == 0 && !busy)
        precondition(surface.retainedBytes == 6 * 16384)
        // One tab's offscreen row must yield to another viewport. Reuse
        // the mock painter so both tabs receive identical synthetic tiles.
        surface.update(CGRect(x: 0, y: 0, width: 192, height: 48))
        precondition(surface.retainedBytes == pool.retainedLimit)
        second.update(CGRect(x: 0, y: 0, width: 192, height: 48))
        let other = TileScheduler(surface: second, engine: engine) { tile, key in
            try await paint(tile, key, on: second)
        }
        try await other.run()
        precondition(surface.retainedBytes == 3 * 16384 && second.retainedBytes == 3 * 16384)
        precondition(pool.retained == pool.retainedLimit && surface.missing == nil && second.missing == nil)
        second.discard(hidden: true)
        precondition(pool.retained == surface.retainedBytes)
        // A quick first gesture can cross two tile boundaries before a reply.
        let warm = TileSurface(layout: layout, memory: TileMemory())
        let viewport = CGRect(x: 0, y: 0, width: 192, height: 120)
        warm.update(viewport, prefetch: true, now: 1)
        let warmup = TileScheduler(surface: warm, engine: engine) { tile, key in
            try await paint(tile, key, on: warm)
        }
        try await warmup.run()
        warm.update(viewport.offsetBy(dx: 0, dy: 128), prefetch: true, now: 2)
        precondition(warm.hasViewport && warm.cacheHits == 6 && warm.cacheMisses == 6)
        precondition(warm.demand.suffix(6).map(\.row) == [4, 4, 4, 5, 5, 5])
        warm.update(viewport.offsetBy(dx: 0, dy: 64), prefetch: true, now: 2.01)
        precondition(warm.demand.suffix(3).allSatisfy { $0.row == 0 })
        // Scroll beyond the cache, then reverse two screens without a single reply.
        let article = """
        {"type":"layout","layoutID":1,"zoom":1,"scale":2,"width":2560,"height":16384,
         "url":"","title":"","top":0,"target":0,"back":false,"forward":false,
         "documentHeight":8192,"documentWidth":1280,"background":[255,255,255,255],
         "prefetch":{"maxInFlight":4,"retainedBytes":167772160,"flightBytes":33554432,
                     "idleMS":160,"sampleHz":120,"bands":[
                       {"above":0,"rows":2,"bytes":100663296},{"above":5625,"rows":2,"bytes":134217728},
                       {"above":6400,"rows":3,"bytes":134217728},{"above":9600,"rows":4,"bytes":134217728},
                       {"above":12800,"rows":5,"bytes":134217728}]},
         "scheduling":"concurrent-v1","grid":{"tileSize":512,"columns":3,"rows":16}}
        """
        let header = try JSONDecoder().decode(Frame.self, from: Data(article.utf8))
        let load = Request(scheduling: TileLayout.scheduling, type: "layout", url: "", width: 1280, scale: 2)
        guard let plan = header.prefetch else { throw CocoaError(.fileReadCorruptFile) }
        precondition(plan.band(at: 5625).bytes == 96 << 20)
        precondition(plan.band(at: 5626).bytes == 128 << 20)
        precondition(plan.band(at: 6400).rows == 2 && plan.band(at: 6401).rows == 3)
        let long = TileSurface(layout: try TileLayout(header, request: load, session: 1), memory: TileMemory())
        let screen = CGRect(x: 0, y: 160, width: 1280, height: 900)
        for row in 0...8 {
            long.update(screen.offsetBy(dx: 0, dy: CGFloat(row * 512)), prefetch: true, now: Double(row))
            try await TileScheduler(surface: long, engine: engine) { tile, key in
                try await paint(tile, key, on: long)
            }.run()
            precondition(long.retainedBytes <= 96 << 20)
        }
        let misses = long.cacheMisses
        for row in (4...7).reversed() {
            long.update(screen.offsetBy(dx: 0, dy: CGFloat(row * 512)), prefetch: true, now: 8 + Double(8 - row) * 0.03)
            precondition(long.hasViewport && long.cacheMisses == misses)
        }
        long.discard(hidden: true)
        precondition(long.retainedBytes == 0)
        // Accelerate, then cross five rows before any more paint replies arrive.
        for row in 0...6 {
            let rect = screen.offsetBy(dx: 0, dy: CGFloat(row * 512))
            long.update(rect, prefetch: true, now: 10 + Double(row) * 0.03)
            precondition(long.demand.count == long.visible.count + (row == 0 ? 6 : 15))
            try await TileScheduler(surface: long, engine: engine) { tile, key in
                try await paint(tile, key, on: long)
            }.run()
            precondition(long.retainedBytes <= 128 << 20)
        }
        let fastMisses = long.cacheMisses
        for row in 7...11 {
            long.update(screen.offsetBy(dx: 0, dy: CGFloat(row * 512)), prefetch: true, now: 10 + Double(row) * 0.03)
            precondition(long.hasViewport && long.cacheMisses == fastMisses)
        }
        long.update(screen.offsetBy(dx: 0, dy: 11 * 512 - 10), prefetch: true, now: 11)
        precondition(long.demand.count == long.visible.count + 6 && long.retainedBytes <= 96 << 20)
        long.discard(hidden: true)
        let limited = TileSurface(layout: layout, budget: 3 * 16384)
        limited.update(CGRect(x: 0, y: 0, width: 192, height: 48))
        limited.update(CGRect(x: 0, y: 12, width: 192, height: 48), prefetch: true)
        precondition(limited.demand == limited.visible)
    }
}

extension Smoke {
    // Measure elapsed time for the same warm four-tile viewport in each mode.
    // Summing individual request times would double-count overlapping work.
    static func benchmarkTiles(_ executable: URL) async throws {
        let modes = [false, true]
        for concurrent in modes {
            let engine = ProcessEngine(executable: executable)
            defer { engine.close() }
            let request = Request(geometry: "binary-v2", scheduling: concurrent ? TileLayout.scheduling : nil,
                generation: 1, type: "layout", url: "else:welcome", width: 960, scale: 2)
            guard case .layout(let frame, let layout) = try await engine.load(request),
                layout.concurrent == concurrent else { fatalError("Scheduling negotiation failed") }
            var first: [Double] = [], all: [Double] = []
            for trial in 0..<34 {
                let surface = TileSurface(layout: layout)
                surface.update(surface.bounds)
                let start = ProcessInfo.processInfo.systemUptime
                var firstTile: Double?
                let batch = TileScheduler(surface: surface, engine: engine) { tile, key in
                    let command = Request(tile: tile, type: "tile", url: "", width: 0, scale: layout.scale)
                    guard case .rgba(let data, let header) = try await engine.load(command)
                    else { fatalError("Missing tile") }
                    try surface.install(data, frame: header, at: key)
                    if firstTile == nil { firstTile = ProcessInfo.processInfo.systemUptime - start }
                }
                try await batch.run()
                let elapsed = ProcessInfo.processInfo.systemUptime - start
                precondition(surface.retainedBytes == frame.width * frame.height * 4)
                if trial >= 3 {
                    first.append(firstTile! * 1000)
                    all.append(elapsed * 1000)
                }
                CATransaction.flush()
            }
            print(concurrent ? "Concurrent" : "Serial", String(format:
                "first %.2f ms, complete %.2f ms, p95 %.2f ms", first.sorted()[15], all.sorted()[15], all.sorted()[29]))
        }
    }
}
