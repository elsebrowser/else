import CoreGraphics
import Foundation

// Swift side of internal/lib/ipc. Keep the spelling of synthesized JSON keys,
// including Run.Bounds, Run.Text and the coordinates of image.Rectangle.
struct Request: Encodable, Equatable, Sendable {
    // Where the mouse is on the page, and on the plane in front of it.
    struct Pointer: Encodable, Equatable, Sendable {
        let page, fixed: Run.Point
        let pressed: Bool
        var clicked: Bool? = nil
    }
    // A key that was pressed, by the name that the page's scripts have for it.
    struct Key: Encodable, Equatable, Sendable {
        let key: String
        var shift, control, alt, meta: Bool?
    }
    var cookieOptOut: Bool?
    var cookiePause: String?
    var motion: Bool?
    var reducedMotion: Bool?
    var time: TimeInterval?
    var pointer: Pointer?
    var keys: [Key]?
    // What was done with a form control: it has a new value, was clicked, or is
    // a menu that now has these options selected.
    struct Use: Encodable, Equatable, Sendable {
        let id: Int
        var value: String? = nil
        var clicked: Bool? = nil
        var selected: [Int]? = nil
    }
    var uses: [Use]?
    var layoutID: Int64?
    var snapshot: Data?
    var previewVideos: Bool?
    var preferredFormat: String?
    var format: String?
    var readerAI: Bool?
    var scrolled: [Int: Run.Point]?
    var action: String?
    var userActivated: Bool?
    var geometry: String?
    var scheduling: String?
    var native: Bool?
    var fixedLayers: Bool?
    var stickyLayers: Bool?
    var stickyBands: Bool?
    var backdropLayers: Bool?
    var staged: Bool?
    var cookies: Bool?
    var userAgent: String?
    var challengeHosts: [String]?
    var denyRules: [String]?
    var traceAPIs: Bool?
    var logResponses: Bool?
    struct Settings: Encodable, Equatable, Sendable {
        var saveSessions, restore, canForget, rememberHistory, canClearHistory: Bool
        var feedRefresh = 0
        var userAgent: String?
        var challengeHosts: [String]?
        var denyRules: [String]?
        var traceAPIs: Bool
        var javaScriptSites: [String: Bool]?
        var privateScripts = false
        var javaScriptLocked = false
        var section = "general"
        var styleMode: String = "all"
        var styleCSS: String?
        var styleSite: String?
        var styleSites: [String]?
        var libraryStats: LibraryStats?
        var cookies: CookiePage?
    }
    struct CookiePage: Encodable, Equatable, Sendable {
        struct Row: Encodable, Equatable, Sendable {
            let id, site, name, storage, domain, path: String
            let httpOnly, strict: Bool
        }
        let allowed, previous, next: Bool
        let query, status, issue: String
        let rows: [Row]
    }
    struct LibraryPage: Encodable, Equatable, Sendable {
        let query: String
        let previous, next, failed: Bool
        let rows: [SavedPages.Entry]
    }
    var rss: RSSPage?
    var history: LibraryPage?
    var favourites: LibraryPage?
    var settings: Settings?
    var readerCSS: String?
    var updateStyles: Bool?
    var webStyles: [String: String]?
    struct ScriptRestrictions: Encodable, Equatable, Sendable {
        var inlineHandlers: Bool
        var dynamicCode: Bool
    }
    var scriptRestrictions: ScriptRestrictions?
    var trustedFontsOnly: Bool?
    var disableDomainBlocking: Bool?
    var disableCrossSiteBlocking: Bool?
    var javaScriptSites: [String: Bool]?
    var disableJavaScript: Bool?
    var storedCookies: [StoredCookie]?
    var scopedCookies: Bool?
    var persistentFonts: Bool?
    var shareSource: Bool?
    var persistentScripts: Bool?
    var removeCookie: CookieInfo?
    var submission: Submission?
    var requiresFormContext: Bool?
    var progress: Bool?
    var requestID: Int64?
    var operationID: Int64?
    var tile: TileRequest?
    var node = 0
    var formatted = false
    var initial = false
    // Set only after the user agrees to save the file a navigation offered.
    var download: Bool?
    var pixelsOnly = false
    var previousTop = 0
    var top = 0
    var viewport = 0
    // Width, viewport, scroll offsets and run geometry are all CSS pixels.
    var zoom: CGFloat = 1
    var generation = 0
    var type = "load"
    var url: String
    let width: Int
    let scale: Int

    var pixelsPerCSSPixel: CGFloat { zoom * CGFloat(scale) }
    var pixelWidth: Int { Int((CGFloat(width) * pixelsPerCSSPixel).rounded()) }
}

struct Run: Decodable, Equatable, Sendable {
    struct Point: Codable, Equatable {
        let X, Y: Int
        static let zero = Point(X: 0, Y: 0)
    }
    struct Box: Decodable, Equatable {
        let Min, Max: Point
        var rect: CGRect { CGRect(x: Min.X, y: Min.Y, width: Max.X - Min.X, height: Max.Y - Min.Y) }
    }
    let Bounds: Box
    let Text: String
    var fixed: Bool?
    var group: Int?
    var inert: Bool? = nil  // text that can't be selected, or a link that ignores the mouse
    var paragraph: Bool? = nil  // first text in a new block
    var joined: Bool? = nil  // text that follows other text with no space between them
    var rtl: Bool? = nil  // text that runs right to left, with ends that go down
    let ends: [Int]?
    var rect: CGRect { Bounds.rect }
}

struct ElementBox: Decodable, Sendable {
    struct Model: Decodable, Sendable {
        let content, padding, margin: Run.Box
    }
    let model: Model?
    let fixed: Bool?
    let node: Int
    let bounds: Run.Box
}

struct Timings: Decodable, Sendable {
    // Go time.Duration values are nanoseconds.
    let fetch, parse, prepare, layout, geometry: Double
    var queue: Double?
    var paint: Double
}

struct SourceView: Decodable, Sendable {
    var mediaReady: Bool? = nil
    struct Span: Decodable {
        enum Kind: String, Decodable {
            case tag, attribute, value, comment, selector, property, keyword, function, literal
        }
        let start, length: Int
        let kind: Kind
    }
    let text: String
    let spans: [Span]
}

struct DOMEntry: Decodable, Sendable {
    let parent: Int
    let label: String
    let element: Bool
    let spans: [SourceView.Span]?
}

struct LocalResponse: Decodable, Sendable {
    let method, kind, `protocol`, media: String
    let cache, summary, body: String?
}

struct Exchange: Decodable, Sendable {
    var localResponse: LocalResponse?
    let url, kind, error: String
    var fromCache: Bool? = nil
    var blockedBy: String? = nil
    var cookiesSent, cookiesReceived, cookiesAccepted, cookiesBlocked: Int?
    var cookieRejection: String? = nil
    var library: String?
    var librarySavedBytes: Int?
    var scriptRevalidated: Bool?
    var libraryLabel: String {
        let outcome: String
        if !error.isEmpty { outcome = "Blocked" }
        else if scriptRevalidated == true { outcome = "Revalidated" }
        else if librarySavedBytes != nil { outcome = "Local" }
        else { outcome = "Verified" }
        if let library { return "\(outcome) · \(library)" }
        return librarySavedBytes == nil ? "" : outcome
    }
    var libraryDetail: String {
        if !error.isEmpty { return library ?? "" }
        var parts = [String]()
        if let library { parts.append("\(library) · SHA-384 verified") }
        if let saved = librarySavedBytes {
            parts.append(scriptRevalidated == true ? "304 Not Modified · Cached script reused" : "Local cache · No network request")
            if saved > 0 { parts.append("Estimated savings \(saved.formatted()) bytes") }
        }
        return parts.joined(separator: " · ")
    }
    var diagnostic: String {
        let reason = blockedBy.map { "Blocked by domain rule: \($0)" } ?? error
        var messages = [libraryDetail, reason]
        if let cookieRejection { messages.append("Cookie rejected: \(cookieRejection)") }
        return messages.filter { !$0.isEmpty }.joined(separator: " · ")
    }
    let status, bytes: Int
    let start, duration: Double  // Nanoseconds from navigation start and time spent on this exchange.
}

struct TileStats: Decodable, Sendable {
    let painted, cancelledQueued, interrupted, discarded, peakReservedBytes: Int
}

struct StickyBand: Decodable, Sendable {
    let start, top, height: Int

    // Translation from the packed texture to document coordinates.
    func offset(_ scroll: CGFloat) -> CGFloat { max(CGFloat(start - top), scroll) }
}

struct StickyRange: Decodable, Sendable {
    let start, end, top: Int

    func origin(scroll: CGFloat) -> CGFloat {
        min(CGFloat(end), max(CGFloat(start), scroll + CGFloat(top)))
    }
}

struct ScrollBox: Decodable, Sendable {
    let id: Int
    let min, max, offset: Run.Point
    let bounds: Run.Box
}

struct FixedLayer: Decodable, Sendable {
    var imageRegions: [Run.Box]?
    var scrollers: [ScrollBox]?
    let bands: [StickyBand]?
    let sticky: StickyRange?
    let layer: String
    let width, height, documentWidth, documentHeight: Int
    let grid: TileGrid
    let bytes: Int?
    let controls: [FormControl]?
    var runs, links, cursors: [Run]?
}

// How a frame of a page that moves differs from the one before.
struct FrameChange: Decodable, Sendable {
    var changed, fixed: [Run.Box]?
    var wake: TimeInterval?
    var cookieOutcome: String?
    var pointer, moved, relayout, prevented, scripted: Bool?
    var openTab: String?
    var scroll: Int?  // how far down the page's scripts have scrolled it
    var told: String?
}

struct RendererStartup: Codable, Equatable, Sendable {
    let engineProtocol: String
    let rendererProtocol: String?
    let failure: String?

    func installationAdvice(at bundle: URL) -> String? {
        guard failure == "unexpectedExit" || failure == "timeout" || failure == "launchFailed",
              bundle.pathComponents.contains("AppTranslocation") || bundle.pathComponents.contains("Downloads")
        else { return nil }
        return "Else couldn’t start its page renderer. Quit Else, move Else.app to Applications in Finder, then open it from there."
    }
}

struct PageCertificate: Decodable, Sendable {
    let subject, issuer, validFrom, validUntil, fingerprint: String
}

struct Prefetch: Decodable, Sendable {
    let maxInFlight, retainedBytes, flightBytes: Int
    let idleMS, sampleHz: Int
    struct Band: Decodable, Sendable {
        let above: Double
        let rows, bytes: Int
    }
    let bands: [Band]

    func band(at speed: Double) -> Band {
        bands.last { speed > $0.above } ?? bands[0]
    }
}

struct Frame: Decodable, Sendable {
    var javaScriptDisabled: Bool?
    let prefetch: Prefetch?
    var certificate: PageCertificate?
    var libraryStats: LibraryStats?
    var rendererStartup: RendererStartup?
    var layoutBytes, layoutBudget: UInt32?
    var motion: FrameChange?
    var feed: Feed?
    var feedURL: String?
    var formats: [String]?
    var selectedFormat, preferredFormat: String?
    var imageRegions: [Run.Box]?
    var scrollers: [ScrollBox]?
    var cookieChanges: [StoredCookie]?
    let fixedLayers: Bool?
    var backdrop: Bool?
    var scrollDependent: Bool?
    var stableScroll: [Int]?
    var reloadLayout: String?
    var reuseDocumentFrom: Int64?
    let resourcesPending: Bool?
    let layer: String?
    var fixedLayer: FixedLayer?
    let tileControls: Bool?
    let stats: TileStats?
    var cookieOutcome: String? = nil
    let fromForm: Bool?
    let forms: [PageForm]?
    let controls: [FormControl]?
    let completed: Int?
    let exchange: Exchange?
    let consoleLine: SourceView?
    let geometry: String?
    let scheduling: String?
    let code: String?
    let requestID, layoutID: Int64?
    let documentWidth: Int?
    let zoom: CGFloat?
    let grid: TileGrid?
    let background: [UInt8]?
    let tile: TileInfo?
    let timing: Timings?
    var transfer: TimeInterval?
    let type, title: String
    var url: String
    let text: String?
    let bytes, scale: Int?
    let size: Int?
    let target, width, height, top, documentHeight: Int
    let back, forward: Bool
    var runs, links, cursors: [Run]?
}

struct PageForm: Decodable, Sendable {
    let action, method: String
    let blocked: Bool?
    let encoding: String?
    let noValidate: Bool?
}

struct FormControl: Decodable, Sendable {
    struct ControlStyle: Decodable, Sendable {
        let size: Double
        let inset: Int
        let native: Bool?
        let top, end: Int?
        let rgb: UInt32
    }
    let selectStyle, textStyle: ControlStyle?
    let pageButton, inert, searchArea: Bool?
    struct Option: Decodable, Sendable {
        let label, value: String
        let disabled: Bool
        let selected: Bool?
    }
    let multiple, placeholderOption: Bool?
    let override: PageForm?
    let min, max, step, pattern, accept: String?
    let minLength, maxLength: Int?
    let id, form: Int
    let kind, name, label, value, placeholder: String
    let required, disabled, readOnly, checked: Bool
    let selected: Int
    let options: [Option]?
    let bounds: Run.Box
}

extension Frame {
    // Validate IDs and menu selections before using them as AppKit indices.
    var validForms: Bool {
        let formCount = forms?.count ?? 0
        guard formCount <= 256, (controls?.count ?? 0) <= 512 else { return false }
        if let pinned = fixedLayer?.controls {
            guard pinned.count == controls?.count else { return false }
            for (index, field) in pinned.enumerated() {
                let box = field.bounds
                guard field.id == index,
                    [box.Min.X, box.Min.Y, box.Max.X, box.Max.Y].allSatisfy({ Int32(exactly: $0) != nil }),
                    box.Max.X >= box.Min.X, box.Max.Y >= box.Min.Y else { return false }
            }
        }
        var options = 0
        for (index, field) in (controls ?? []).enumerated() {
            let count = field.options?.count ?? 0
            options += count
            let box = field.bounds
            guard field.id == index, (0...formCount).contains(field.form),
                options <= 4096, field.selected >= -1, field.selected < count,
                [box.Min.X, box.Min.Y, box.Max.X, box.Max.Y].allSatisfy({ Int32(exactly: $0) != nil }),
                box.Max.X >= box.Min.X, box.Max.Y >= box.Min.Y else { return false }
        }
        return true
    }
}

struct Submission: Encodable, Equatable, Sendable {
    struct Upload: Encodable, Equatable, Sendable {
        static let limit = 100 << 20
        static let chunkSize = 64 << 10
        // The selected URL stays in AppKit, outside the wire representation.
        let url: URL?
        let size: Int
        let type: String
        private enum CodingKeys: String, CodingKey { case size, type }
    }
    struct Field: Encodable, Equatable, Sendable {
        let name, value: String
        var file: Upload?
    }
    var submitter: Int?
    let form: Int
    let fields: [Field]
}

struct TileGrid: Decodable, Sendable {
    let tileSize, columns, rows: Int
}

struct TileInfo: Decodable, Sendable {
    let tileSize, column, row: Int
    let css, pixels: Run.Box
    let opaque: Bool
}

struct TileRequest: Encodable, Equatable, Sendable {
    let type = "tile"
    var layer: String?
    var requestID: Int64?
    var priority = 0
    let layoutID: Int64
    let scale, tileSize, column, row: Int
    // Keep the expected geometry and helper identity local to Swift.
    let session: Int
    let css, pixels: Run.Box
    enum CodingKeys: CodingKey {
        case type, layer, requestID, priority, layoutID, scale, tileSize, column, row
    }

    func validate(_ frame: Frame) throws {
        guard frame.type == type, frame.layer == layer, frame.layoutID == layoutID, frame.scale == scale,
            let info = frame.tile, info.tileSize == tileSize, info.column == column, info.row == row,
            info.css == css, info.pixels == pixels,
            frame.width == pixels.Max.X - pixels.Min.X, frame.height == pixels.Max.Y - pixels.Min.Y,
            (1...1024).contains(frame.width), (1...1024).contains(frame.height),
            frame.bytes == frame.width * frame.height * 4
        else { throw CocoaError(.fileReadCorruptFile) }
    }
}

struct TileControl: Encodable {
    let type: String
    let requestIDs: [Int64]
    var priority: Int?
}
