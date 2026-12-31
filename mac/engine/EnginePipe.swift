import Foundation

private struct NavigationError: LocalizedError {
    let errorDescription: String?
    init(_ message: String) { errorDescription = message }
}

// Each read drains interim progress headers, then one complete response,
// including any payload that raced a cancellation.
final class ReplyReader: @unchecked Sendable {
    let output: FileHandle
    let session: Int
    private var download: Download?
    private var pending = Data()

    init(_ output: FileHandle, session: Int) {
        self.output = output
        self.session = session
    }

    func read(query: (Int64, String) throws -> Void, cookies: (Int64, [StoredCookie]) -> Void,
              libraries: (LibraryStats) -> Void = { _ in }, startup: (RendererStartup) -> Void, lookup: (Int64) -> (Request, LoadProgress?)?) throws -> (Int64, Result<Page, Error>) {
        var firstByte: TimeInterval? = pending.isEmpty ? nil : ProcessInfo.processInfo.systemUptime
        func receive() throws {
            let chunk = output.availableData
            guard !chunk.isEmpty else { throw EngineDisconnected() }
            if firstByte == nil { firstByte = ProcessInfo.processInfo.systemUptime }
            pending.append(chunk)
        }
        let decoder = JSONDecoder()
        var reply: Frame
        let request: Request
        while true {
            let headerLimit = 16 << 20
            var offset = pending.startIndex
            while pending[offset...].firstIndex(of: 10) == nil {
                guard pending.count < headerLimit else { throw CocoaError(.fileReadCorruptFile) }
                offset = pending.endIndex
                try receive()
            }
            guard let end = pending[offset...].firstIndex(of: 10), end - pending.startIndex < headerLimit
            else { throw CocoaError(.fileReadCorruptFile) }
            reply = try decoder.decode(Frame.self, from: pending[..<end])
            // Sizes and positions are added and multiplied, which stops the app
            // if the result is too large for a number.
            let sane = -(1 << 30)...(1 << 30)
            guard [reply.target, reply.width, reply.height, reply.top, reply.documentHeight,
                   reply.documentWidth ?? 0, reply.scale ?? 0].allSatisfy(sane.contains)
            else { throw CocoaError(.fileReadCorruptFile) }
            pending.removeSubrange(...end)
            guard let (command, progress) = lookup(reply.requestID ?? 0) else {
                throw CocoaError(.fileReadCorruptFile)
            }
            let id = reply.requestID ?? 0
            if reply.type == "cookieQuery" {
                guard download == nil, (reply.bytes ?? 0) == 0, reply.cookieChanges == nil else {
                    throw CocoaError(.fileReadCorruptFile)
                }
                try query(id, reply.url)
                continue
            }
            if reply.type == "download" {
                guard command.native == true, command.initial, command.tile == nil, command.download == true,
                    download == nil, (reply.bytes ?? 0) == 0 else { throw CocoaError(.fileReadCorruptFile) }
                download = Download(id: id, suggestion: reply.title)
                continue
            }
            if reply.type == "chunk" {
                guard let download, download.id == id, let size = reply.bytes, (1...(128 << 10)).contains(size)
                else { throw CocoaError(.fileReadCorruptFile) }
                while pending.count < size { try receive() }
                download.append(pending.prefix(size))
                pending.removeFirst(size)
                continue
            }
            if reply.type != "progress" {
                request = command
                break
            }
            guard let progress, (reply.bytes ?? 0) == 0,
                  (reply.completed ?? 0) > 0 || reply.exchange != nil || reply.consoleLine != nil
            else { throw CocoaError(.fileReadCorruptFile) }
            DispatchQueue.main.async { [completed = reply.completed, exchange = reply.exchange, line = reply.consoleLine] in
                if let completed, completed > 0 { progress(.received(completed)) }
                if let exchange { progress(.exchange(exchange)) }
                if let line { progress(.consoleLine(line)) }
            }
            // Delivery timing starts with the final header, excluding network waits.
            firstByte = pending.isEmpty ? nil : ProcessInfo.processInfo.systemUptime
        }
        let id = reply.requestID ?? 0
        let count = reply.bytes ?? 0
        guard (0...(128 << 20)).contains(count), reply.validForms else { throw CocoaError(.fileReadCorruptFile) }
        if let delta = reply.libraryStats {
            libraries(delta)
            reply.libraryStats = nil
        }
        if let info = reply.rendererStartup { startup(info) }
        if let changes = reply.cookieChanges {
            cookies(id, changes)
            reply.cookieChanges = nil
        }
        if let download, download.id == id {
            self.download = nil
            guard count == 0 else { throw CocoaError(.fileReadCorruptFile) }
            if reply.type == "error" {
                return (id, .success(.download("Download failed · " + (reply.text ?? "Interrupted"))))
            }
            guard reply.type == "downloaded" else { throw CocoaError(.fileReadCorruptFile) }
            do {
                let url = try download.finish()
                return (id, .success(.download("Saved to Downloads · " + url.lastPathComponent)))
            } catch {
                return (id, .success(.download("Download failed · " + error.localizedDescription)))
            }
        }
        if reply.type == "downloadOffer" {
            guard request.native == true, request.initial, request.tile == nil, request.download != true,
                  count == 0, let host = Download.source(reply.url) else { throw CocoaError(.fileReadCorruptFile) }
            let size = reply.size.flatMap { (1...Download.limit).contains($0) ? $0 : nil }
            return (id, .success(.downloadOffer(name: Download.clean(reply.title), host: host, size: size)))
        }
        if reply.type == "error" {
            guard count == 0 else { throw CocoaError(.fileReadCorruptFile) }
            if request.tile != nil || request.type == "frame" {
                switch reply.code {
                case "staleLayout": return (id, .failure(StaleLayout()))
                case "cancelled": return (id, .failure(CancellationError()))
                case "busy": return (id, .failure(TileBusy()))
                default: break
                }
            }
            let advice = reply.rendererStartup?.installationAdvice(at: Bundle.main.bundleURL)
            return (id, .failure(NavigationError(advice ?? reply.text ?? "Page failed to load")))
        }
        var layout: TileLayout?
        if let tile = request.tile {
            try tile.validate(reply)
            pending.reserveCapacity(count)
        } else if request.type == "layout" {
            layout = try TileLayout(reply, request: request, session: session)
            if let geometry = reply.geometry {
                guard geometry == "binary-v2", geometry == request.geometry,
                    reply.links == nil, reply.runs == nil, reply.cursors == nil, (12...(64 << 20)).contains(count)
                else { throw CocoaError(.fileReadCorruptFile) }
            } else if count != 0 || reply.fixedLayer?.bytes != nil {
                throw CocoaError(.fileReadCorruptFile)
            }
        } else if request.type == "imagePixels" {
            guard reply.type == request.type, (1...8192).contains(reply.width), (1...8192).contains(reply.height),
                reply.width <= 8_000_000 / reply.height, count == 4 * reply.width * reply.height
            else { throw CocoaError(.fileReadCorruptFile) }
            pending.reserveCapacity(count)
        } else if reply.type == "rgba" {
            guard reply.scale == request.scale, reply.width > 0, count <= 4 * (32 << 20),
                reply.width == request.pixelWidth, reply.height > 0,
                count / 4 / reply.width == reply.height, count % (4 * reply.width) == 0
            else { throw CocoaError(.fileReadCorruptFile) }
            pending.reserveCapacity(count)
        } else if reply.type != request.type || request.type == "tile" {
            throw CocoaError(.fileReadCorruptFile)
        }
        while pending.count < count { try receive() }
        let payload = pending.prefix(count)
        pending.removeFirst(count)
        if let layout {
            if count > 0 {
                var suffix = 0
                if var fg = reply.fixedLayer {
                    guard let bytes = fg.bytes, bytes >= 12, bytes <= count - 12,
                        fg.runs == nil, fg.links == nil, fg.cursors == nil else { throw CocoaError(.fileReadCorruptFile) }
                    suffix = bytes
                    (fg.runs, fg.links, fg.cursors) = try Run.decodeGeometry(payload.suffix(bytes))
                    reply.fixedLayer = fg
                }
                (reply.runs, reply.links, reply.cursors) = try Run.decodeGeometry(payload.dropLast(suffix))
            }
            if let firstByte { reply.transfer = ProcessInfo.processInfo.systemUptime - firstByte }
            return (id, .success(.layout(reply, layout)))
        }
        if let firstByte { reply.transfer = ProcessInfo.processInfo.systemUptime - firstByte }
        let page: Page
        switch reply.type {
        case "rss":
            guard count == 0, let feed = reply.feed else { throw CocoaError(.fileReadCorruptFile) }
            page = .feed(feed)
        case "snapshotFinish":
            guard count <= 48 << 20 else { throw CocoaError(.fileReadCorruptFile) }
            page = .snapshot(payload)
        case "snapshotStart", "snapshotChunk", "clearData", "clearCookies", "clearCache":
            guard count == 0 else { throw CocoaError(.fileReadCorruptFile) }
            page = .text("")
        case "tileStats":
            guard count == 0, let stats = reply.stats else { throw CocoaError(.fileReadCorruptFile) }
            page = .tileStats(stats)
        case "typography", "digest", "source", "styles", "media", "console": page = .source(try decoder.decode(SourceView.self, from: payload))
        case "images": page = .images(try decoder.decode(PageImages.self, from: payload))
        case "dom": page = .tree(try decoder.decode([DOMEntry].self, from: payload))
        case "boxes": page = .boxes(try decoder.decode([ElementBox].self, from: payload))
        case "rendererFailure":
            decoder.dateDecodingStrategy = .millisecondsSince1970
            page = .rendererFailure(try decoder.decode(BugReport.Crash?.self, from: payload))
        case "sessionCookies": page = .sessionCookies(try decoder.decode([CookieInfo].self, from: payload))
        case "defaultDenyRules": page = .text(try decoder.decode(String.self, from: payload))
        case "network": page = .network(try decoder.decode([Exchange].self, from: payload))
        case "frame":
            guard count == 0, let id = reply.layoutID, id > 0, let change = reply.motion else { throw CocoaError(.fileReadCorruptFile) }
            page = .frame(id, change)
        case "rgba", "tile", "imagePixels": page = .rgba(payload, reply)
        default: throw CocoaError(.fileReadCorruptFile)
        }
        return (id, .success(page))
    }
}


func encodeCommand(_ command: some Encodable) throws -> Data {
    let encoder = JSONEncoder()
    var data = try encoder.encode(command)
    guard data.count < (4 << 20) else { throw NavigationError("Request exceeds the 4 MiB limit") }
    data.append(10)
    return data
}
