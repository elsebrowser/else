import Foundation

extension Smoke {
    @available(macOS 26, *)
    static func checkVideoPage(_ engine: ProcessEngine, address: String) async throws {
        var request = Request(scheduling: TileLayout.scheduling, native: true, fixedLayers: true, staged: true,
                              initial: true, viewport: 320, generation: 1, type: "layout", url: address, width: 480, scale: 1)
        guard case .layout(let initial, let before) = try await engine.load(request) else { fatalError("Missing page") }
        request.initial = false
        precondition(initial.resourcesPending == true)
        request.previewVideos = initial.resourcesPending
        guard case .layout(let frame, let after) = try await engine.load(request) else { fatalError("Missing preview") }
        precondition(frame.resourcesPending != true && after.id != before.id && after.height == before.height)
        let tile = after.tile(TileIndex(column: 0, row: 0))
        guard case .rgba(let pixels, let info) = try await engine.load(Request(tile: tile, url: "", width: 480, scale: 1))
        else { fatalError("Missing tile") }
        // Sample near the top. The control gradient darkens row 30 even
        // when the decoded frame is solid red.
        for x in [70, 300] {
            let pixel = pixels.startIndex + 4 * (info.width * 4 + x)
            precondition(pixels[pixel] > 220 && pixels[pixel + 1] < 30 && pixels[pixel + 2] < 30)
        }
        precondition(!after.needsSnapshot(at: 980) && after.needsSnapshot(at: 981))
        request.top = 981
        request.previewVideos = nil
        request.pixelsOnly = true
        guard case .layout(let scroll, let placeholder) = try await engine.load(request) else { fatalError("Missing scroll layout") }
        precondition(scroll.resourcesPending == true && placeholder.id == after.id)
        request.previewVideos = scroll.resourcesPending
        request.pixelsOnly = false
        guard case .layout(let loaded, let lower) = try await engine.load(request) else { fatalError("Missing lower preview") }
        precondition(loaded.resourcesPending != true && lower.id != after.id && !lower.needsSnapshot(at: 0))
        request.previewVideos = nil
        request.top = 0
        guard case .layout(let back, let repeated) = try await engine.load(request) else { fatalError("Missing layout") }
        precondition(back.resourcesPending != true && repeated.id == lower.id)
        let check = Request(generation: 1, type: "media", url: "", width: 0, scale: 1)
        guard case .source(let report) = try await engine.load(check) else { fatalError("Missing media report") }
        precondition(report.text.contains("GIF  ·  ready"))
        precondition(report.text.contains("3 loaded from 3 eligible videos"))
        precondition(report.text.contains("2 decoder calls, 0 failed"))
    }
}
