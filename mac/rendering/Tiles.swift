import CoreGraphics
import Foundation

struct TileIndex: Hashable, Sendable {
    let column, row: Int
    enum Plane: String { case fixed, backdrop }
    var plane: Plane? = nil
}

// A previous layout can share document pixels only within the same helper session.
struct TileLayout: Sendable {
    static let scheduling = "concurrent-v1"
    static let maxInFlight = 4  // Each validated tile is at most 4 MiB.
    var flightLimit: Int { concurrent ? (prefetch?.maxInFlight ?? Self.maxInFlight) : 1 }
    let concurrent: Bool
    let prefetch: Prefetch?
    private(set) var id: Int64
    let session, width, height, scale: Int
    let density: CGFloat
    let grid: TileGrid
    let background: [UInt8]
    let viewport: Int?
    private let scrollRange: ClosedRange<Int>?
    let reuseDocumentFrom: Int64?

    func needsSnapshot(at top: Int) -> Bool {
        guard let scrollRange else { return false }
        return !scrollRange.contains(top)
    }
    let bands: [StickyBand]
    let fixedKeys: [TileIndex]
    private let viewportGrid: TileGrid?

    init(_ frame: Frame, request: Request, session: Int) throws {
        let factor = request.pixelsPerCSSPixel
        guard frame.type == "layout", let id = frame.layoutID, id > 0,
            let grid = frame.grid, [64, 128, 256, 512].contains(grid.tileSize),
            CGFloat(grid.tileSize) * factor <= 1024, frame.scale == request.scale,
            frame.zoom == request.zoom, frame.documentWidth == request.width,
            frame.width == request.pixelWidth, frame.documentHeight > 0,
            CGFloat(frame.height) == (CGFloat(frame.documentHeight) * factor).rounded(),
            let background = frame.background, background.count == 4
        else { throw CocoaError(.fileReadCorruptFile) }
        // A final sliver at low zoom can snap to the preceding edge.
        func cells(_ length: Int, _ pixels: Int) -> Int {
            let last = (length - 1) / grid.tileSize
            return last + ((CGFloat(last * grid.tileSize) * factor).rounded() == CGFloat(pixels) ? 0 : 1)
        }
        guard grid.columns == cells(request.width, frame.width),
            grid.rows == cells(frame.documentHeight, frame.height)
        else { throw CocoaError(.fileReadCorruptFile) }
        viewport = frame.fixedLayers == true ? request.viewport : nil
        if frame.scrollDependent == true {
            if let range = frame.stableScroll {
                guard range.count == 2, range[0] >= 0, range[0] <= request.top, request.top <= range[1]
                else { throw CocoaError(.fileReadCorruptFile) }
                scrollRange = range[0]...range[1]
            } else {
                scrollRange = request.top...request.top
            }
        } else {
            scrollRange = nil
        }
        reuseDocumentFrom = frame.reuseDocumentFrom
        bands = frame.fixedLayer?.bands ?? []
        var keys: [TileIndex] = []
        if frame.backdrop == true || frame.fixedLayer != nil {
            guard let viewport, (1...16384).contains(viewport) else { throw CocoaError(.fileReadCorruptFile) }
            let rows = cells(viewport, Int((CGFloat(viewport) * factor).rounded()))
            viewportGrid = TileGrid(tileSize: grid.tileSize, columns: grid.columns, rows: rows)
            if frame.backdrop == true {
                guard request.backdropLayers == true, request.fixedLayers == true, background[3] == 0
                else { throw CocoaError(.fileReadCorruptFile) }
                for row in 0..<rows {
                    for column in 0..<grid.columns {
                        keys.append(TileIndex(column: column, row: row, plane: .backdrop))
                    }
                }
            }
        } else { viewportGrid = nil }
        if let fg = frame.fixedLayer {
            guard request.fixedLayers == true, viewport != nil, (1...16384).contains(request.viewport),
                fg.layer == "fixed", fg.documentHeight == request.viewport,
                fg.documentWidth == request.width, fg.width == frame.width,
                CGFloat(fg.height) == (CGFloat(request.viewport) * factor).rounded(),
                fg.grid.tileSize == grid.tileSize, fg.grid.columns == grid.columns,
                fg.grid.rows == cells(request.viewport, fg.height)
            else { throw CocoaError(.fileReadCorruptFile) }
            var start = 0, top = 0
            for band in bands {
                guard request.stickyLayers == true, request.stickyBands == true, fg.sticky == nil,
                      band.height > 0, band.height <= request.viewport,
                      band.start >= start, band.start <= frame.documentHeight - band.height,
                      band.top >= top, band.top <= request.viewport - band.height
                else { throw CocoaError(.fileReadCorruptFile) }
                start = band.start + band.height
                top = band.top + band.height
            }
            if let sticky = fg.sticky {
                guard request.stickyLayers == true, sticky.start >= 0,
                    sticky.start <= sticky.end, sticky.end <= frame.documentHeight,
                    Int32(exactly: sticky.top) != nil
                else { throw CocoaError(.fileReadCorruptFile) }
            }
            for row in 0..<fg.grid.rows {
                for column in 0..<grid.columns {
                    keys.append(TileIndex(column: column, row: row, plane: .fixed))
                }
            }
        }
        fixedKeys = keys
        if let plan = frame.prefetch {
            guard (1...1000).contains(plan.idleMS), (1...1000).contains(plan.sampleHz),
                  plan.bands.first?.above == 0,
                  plan.bands.allSatisfy({ $0.rows > 0 && $0.rows < grid.rows && $0.bytes > 0 && $0.bytes <= plan.retainedBytes }),
                  zip(plan.bands, plan.bands.dropFirst()).allSatisfy({ $0.above < $1.above }),
                  plan.retainedBytes <= 160 << 20, (1...Self.maxInFlight).contains(plan.maxInFlight),
                  ((4 << 20)...(32 << 20)).contains(plan.flightBytes)
            else { throw CocoaError(.fileReadCorruptFile) }
        }
        prefetch = frame.prefetch
        concurrent = request.scheduling == Self.scheduling && frame.scheduling == Self.scheduling
        self.session = session
        self.id = id
        width = request.width
        height = frame.documentHeight
        scale = request.scale
        density = factor
        self.grid = grid
        self.background = background
    }

    // The next frame of a page that moves has the same tiles with other pixels.
    func moved(to id: Int64) -> TileLayout {
        var next = self
        next.id = id
        return next
    }

    func tile(_ index: TileIndex) -> TileRequest {
        let grid = index.plane != nil ? viewportGrid! : self.grid
        let height = index.plane != nil ? viewport! : self.height
        let side = grid.tileSize
        let x = index.column * side, y = index.row * side
        let css = Run.Box(
            Min: .init(X: x, Y: y),
            Max: .init(X: index.column + 1 == grid.columns ? width : x + side,
                       Y: index.row + 1 == grid.rows ? height : y + side))
        func snap(_ point: Run.Point) -> Run.Point {
            .init(X: Int((CGFloat(point.X) * density).rounded()), Y: Int((CGFloat(point.Y) * density).rounded()))
        }
        return TileRequest(
            layer: index.plane?.rawValue, layoutID: id, scale: scale, tileSize: side, column: index.column, row: index.row,
            session: session, css: css, pixels: .init(Min: snap(css.Min), Max: snap(css.Max)))
    }

    func visible(in viewport: CGRect) -> [TileIndex] {
        let rect = viewport.intersection(CGRect(x: 0, y: 0, width: width, height: height))
        guard !rect.isEmpty else { return [] }
        let side = CGFloat(grid.tileSize)
        // Include neighbours whose snapped edges move across the viewport boundary.
        let columns = max(0, Int(rect.minX / side) - 1)..<min(grid.columns, Int(rect.maxX / side) + 2)
        let rows = max(0, Int(rect.minY / side) - 1)..<min(grid.rows, Int(rect.maxY / side) + 2)
        let pixels = rect.applying(CGAffineTransform(scaleX: density, y: density))
        var result: [TileIndex] = []
        for row in rows {
            for column in columns {
                let key = TileIndex(column: column, row: row)
                if !tile(key).pixels.rect.intersection(pixels).isEmpty { result.append(key) }
            }
        }
        return result
    }
}
