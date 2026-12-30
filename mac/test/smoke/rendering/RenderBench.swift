import AppKit

extension Smoke {
    // Exercise the native scroll notifications, scheduler, Go pipe and tile installation.
    // This measures settled updates, not display refreshes or dropped frames.
    static func benchmarkScroll(_ executable: URL, address: String) async throws {
        let engine = ProcessEngine(executable: executable)
        let browser = Browser(engine: engine, tiled: true)
        defer { browser.window.close() }
        browser.window.setContentSize(CGSize(width: 960, height: 640))
        browser.window.contentView?.layoutSubtreeIfNeeded()
        browser.openAddress(address)
        let view = try await ready(browser)
        let steps = 50
        let stride = 48
        precondition(view.bounds.height >= view.visibleRect.height + CGFloat(steps * stride),
                     "Benchmark page too short: \(view.bounds)")
        func stats() async throws -> TileStats {
            let request = Request(type: "tileStats", url: "", width: 0, scale: 1)
            guard case .tileStats(let stats) = try await browser.engine.load(request) else { fatalError() }
            return stats
        }
        func move(_ step: Int) async throws {
            let y = CGFloat(step * stride)
            view.scroll(CGPoint(x: 0, y: y))
            let deadline = SuspendingClock.now + .seconds(10)
            while browser.loading {
                precondition(SuspendingClock.now < deadline, "Scroll timeout")
                try await Task.sleep(for: .microseconds(100))
            }
            await browser.tileTask?.value
            guard let tiles = view.tiles, tiles.missing == nil, abs(view.visibleRect.minY - y) < 1,
                  !tiles.layoutInfo.needsSnapshot(at: Int(y)) else { fatalError("Incomplete scroll") }
        }
        // Warm the pipe and font caches without priming the whole route.
        try await move(1)
        try await move(0)
        let before = try await stats()
        let initialBytes = engine.testTileBytes
        let ui = ProcessSample.read(getpid())
        let go = ProcessSample.read(browser.engine.processID)
        var samples: [Double] = []
        var surface = view.tiles!
        var hits = -surface.cacheHits, misses = -surface.cacheMisses
        var peak = surface.retainedBytes
        let start = ProcessInfo.processInfo.systemUptime
        for i in 1...(steps * 2) {
            let tick = ProcessInfo.processInfo.systemUptime
            try await move(steps - abs(steps - i))
            samples.append((ProcessInfo.processInfo.systemUptime - tick) * 1000)
            if surface !== view.tiles {
                hits += surface.cacheHits
                misses += surface.cacheMisses
                surface = view.tiles!
            }
            peak = max(peak, surface.retainedBytes)
        }
        let elapsed = ProcessInfo.processInfo.systemUptime - start
        let appCPU = ProcessSample.read(getpid())?.percent(since: ui) ?? -1
        let goCPU = ProcessSample.read(browser.engine.processID)?.percent(since: go) ?? -1
        let painted = try await stats().painted - before.painted
        hits += surface.cacheHits
        misses += surface.cacheMisses
        samples.sort()
        print(String(format: "Scroll %dx%.0f @%dx | p50 %.3f p95 %.3f p99 %.3f ms | >16.67ms %d/100 | %d paints %.1f/s | %d hits %d misses | %.1f MiB RGBA | peak tiles %.1f MiB | CPU Swift %.1f%% Go %.1f%%",
                     surface.layoutInfo.width, view.visibleRect.height, surface.layoutInfo.scale,
                     samples[49], samples[94], samples[98], samples.filter { $0 > 1000 / 60 }.count,
                     painted, Double(painted) / elapsed, hits, misses,
                     Double(engine.testTileBytes - initialBytes) / 1048576, Double(peak) / 1048576, appCPU, goCPU))

        // Capture settled native layers outside the timed route.
        if ProcessInfo.processInfo.environment["ELSE_STICKY_RENDERS"] != nil,
           view.tiles?.foreground != nil {
            for step in [17, 24] {
                try await move(step)
                let frame = view.visibleRect
                let ctx = CGContext(data: nil, width: Int(frame.width), height: Int(frame.height),
                    bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpaceCreateDeviceRGB(),
                    bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
                let tiles = view.tiles!
                func draw(_ layer: CALayer, bottom: CGFloat) {
                    ctx.saveGState()
                    ctx.translateBy(x: 0, y: frame.maxY - bottom)
                    layer.render(in: ctx)
                    ctx.restoreGState()
                }
                draw(tiles.layer!, bottom: tiles.frame.maxY)
                let plane = tiles.foreground!
                draw(plane.pixels.layer!, bottom: plane.frame.maxY)
                let bitmap = NSBitmapImageRep(cgImage: ctx.makeImage()!)
                // The test driver owns the checkout outside the app sandbox.
                let png = bitmap.representation(using: .png, properties: [:])!
                print("Capture \(step * stride) \(png.base64EncodedString())")
            }
        }
    }
}
