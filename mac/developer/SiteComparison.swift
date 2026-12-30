import AppKit

// One fresh tab per invocation. The caller owns the archive. The app only
// accepts a viewport and URL, and never opens the user's saved session.
struct SiteComparison: Decodable {
    let url: String
    let width, height, scale: Int
    let blockAds: Bool
    let typography: Bool?
    let snapshotMode: String?
    let snapshotBytes: Int?

    // Identify which part of a signed startup check stalled without logging
    // any URL, page content or profile data.
    private static func trace(_ stage: String) {
        if ProcessInfo.processInfo.environment["ELSE_TEST_STARTUP"] == "1" {
            FileHandle.standardError.write(Data("Site comparison • \(stage)\n".utf8))
        }
    }

    private struct Header: Encodable {
        let finalURL, html, media: String
        let mediaReady: Bool
        let height, blocked: Int
        let failures: [String]
        let tiles: [[Int]]
        let snapshotBytes: Int
        let textBytes: Int
        let snapshotVersion = 1
    }

    // AppKit control drawing needs the main thread to keep servicing its run loop.
    @MainActor static func start() -> Never {
        trace("starting")
        Task { await run() }
        CFRunLoopRun()
        exit(1)
    }

    // The JSON line can be followed by a raw replay archive. Keep filesystem
    // access in the CLI, outside the tab and its sandboxed XPC service.
    private static func run() async -> Never {
        do {
            var data = Data()
            while !data.contains(10) && data.count <= 65536 {
                let chunk = FileHandle.standardInput.availableData
                if chunk.isEmpty { break }
                data.append(chunk)
            }
            let end = data.firstIndex(of: 10) ?? data.endIndex
            guard end <= 65536 else { throw URLError(.badURL) }
            let input = try JSONDecoder().decode(Self.self, from: data.prefix(end))
            try await input.capture(buffered: data.dropFirst(end + 1))
            exit(0)
        } catch {
            FileHandle.standardError.write(Data("Native comparison failed: \(error)\n".utf8))
            exit(1)
        }
    }

    @MainActor private func capture(buffered: Data) async throws {
        guard (1...16384).contains(width), (1...16384).contains(height),
              (1...4).contains(scale), width * height * scale * scale <= 32 << 20,
              let address = URLComponents(string: url), address.user == nil, address.password == nil,
              url == "about:welcome" || address.scheme == "https" || address.scheme == "http"
        else { throw URLError(.badURL) }
        let engine = ProcessEngine()
        defer {
            Self.trace("closing engine")
            engine.close()
        }
        if let mode = snapshotMode {
            let size = snapshotBytes ?? 0
            guard (mode == "record" && size == 0) || (mode == "replay" && (1...(48 << 20)).contains(size)),
                  buffered.count <= size else { throw CocoaError(.fileReadCorruptFile) }
            var chunk = buffered
            var remaining = size
            // Each request must fit the engine's 4 MiB JSON line limit after base64.
            while remaining > 0 {
                let count = min(remaining, 1 << 20)
                while chunk.count < count {
                    let more = FileHandle.standardInput.readData(ofLength: count - chunk.count)
                    guard !more.isEmpty else { throw CocoaError(.fileReadCorruptFile) }
                    chunk.append(more)
                }
                _ = try await engine.load(Request(snapshot: chunk, type: "snapshotChunk", url: "", width: 0, scale: 1))
                remaining -= chunk.count
                chunk = Data()
            }
            _ = try await engine.load(Request(action: mode, type: "snapshotStart", url: "", width: 0, scale: 1))
        }
        // Match the script-free Chrome baseline and existing recordings.
        var request = Request(scheduling: TileLayout.scheduling, native: true, fixedLayers: true,
                              staged: true, cookies: false, disableDomainBlocking: !blockAds, disableJavaScript: true,
                              viewport: height, generation: 1, type: "layout", url: url, width: width, scale: scale)
        Self.trace("loading layout")
        var page = try await engine.load(request)
        request.previewVideos = true
        for _ in 0..<3 {
            guard case .layout(let frame, _) = page, frame.resourcesPending == true else { break }
            page = try await engine.load(request)
        }
        guard case .layout(let frame, let layout) = page, frame.resourcesPending != true else {
            throw URLError(.cannotLoadFromNetwork)
        }
        func inspect(_ type: String) async throws -> Page {
            Self.trace(type)
            return try await engine.load(Request(generation: 1, type: type, url: "", width: 0, scale: 1))
        }
        guard case .source(let digest) = try await inspect("digest"),
              case .source(let media) = try await inspect("media"),
              case .network(let rows) = try await inspect("network") else { throw URLError(.cannotParseResponse) }
        let visible = layout.visible(in: CGRect(x: 0, y: 0, width: width, height: height))
        let tiles = (visible + layout.fixedKeys).map(layout.tile)
        var archive = Data()
        if snapshotMode != nil {
            guard case .snapshot(let bytes) = try await inspect("snapshotFinish") else { throw URLError(.cannotParseResponse) }
            archive = bytes
        }
        var text = Data()
        if typography == true {
            guard case .source(let metrics) = try await inspect("typography") else { throw CocoaError(.fileReadCorruptFile) }
            text = Data(metrics.text.utf8)
        }
        let header = Header(finalURL: frame.url, html: digest.text, media: media.text,
                            mediaReady: media.mediaReady == true, height: frame.documentHeight, blocked: rows.filter { $0.blockedBy?.isEmpty == false }.count,
                            failures: rows.compactMap {
                                $0.error.isEmpty || $0.blockedBy?.isEmpty == false ? nil : "\($0.kind) · \($0.error) · \($0.url)"
                            }, tiles: tiles.map {
                                let p = $0.pixels
                                return [p.Min.X, p.Min.Y, p.Max.X, p.Max.Y]
                            }, snapshotBytes: archive.count, textBytes: text.count)
        let output = FileHandle.standardOutput
        Self.trace("writing capture and tiles")
        try output.write(contentsOf: JSONEncoder().encode(header) + Data([10]))
        try output.write(contentsOf: archive)
        try output.write(contentsOf: text)
        let forms = FormViews()
        for tile in tiles {
            let fetch = Request(tile: tile, type: "tile", url: "", width: 0, scale: scale)
            guard case .rgba(var data, _) = try await engine.load(fetch) else { throw URLError(.cannotDecodeContentData) }
            try forms.paintControls(frame, tile: tile, data: &data)
            try output.write(contentsOf: data)
        }
    }
}
