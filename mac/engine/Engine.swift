import CoreGraphics
import Foundation

enum Page: Sendable {
    case feed(Feed)
    case snapshot(Data)
    case download(String)
    case downloadOffer(name: String, host: String, size: Int?)
    case text(String)
    case images(PageImages)
    case source(SourceView)
    case tree([DOMEntry])
    case boxes([ElementBox])
    case network([Exchange])
    case tileStats(TileStats)
    case rendererFailure(BugReport.Crash?)
    case sessionCookies([CookieInfo])
    case layout(Frame, TileLayout)
    case rgba(Data, Frame)
    case frame(Int64, FrameChange)
}

struct StaleLayout: Error {}
struct TileBusy: Error {}

enum LoadUpdate: Sendable {
    case received(Int)
    case exchange(Exchange)
    case consoleLine(SourceView)
    case uploading(Int)
}

typealias LoadProgress = @MainActor @Sendable (LoadUpdate) -> Void

protocol Engine: Sendable {
    var processID: pid_t? { get }
    func load(_ request: Request, progress: LoadProgress?) async throws -> Page
    @MainActor func prioritize(_ tile: TileRequest, priority: Int)
    func trim()
    func discardLayout(generation: Int)
    func stopLoading()
    func close()
}

extension Engine {
    func trim() {}
    func discardLayout(generation: Int) { trim() }
    func load(_ request: Request) async throws -> Page {
        try await load(request, progress: nil)
    }
    @MainActor func prioritize(_ tile: TileRequest, priority: Int) {}
}
