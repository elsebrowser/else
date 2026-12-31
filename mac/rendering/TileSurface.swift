import AppKit

func rgbaImage(_ data: Data, width: Int, height: Int) throws -> CGImage {
    guard let provider = CGDataProvider(data: data as CFData),
        let image = CGImage(
            width: width, height: height, bitsPerComponent: 8, bitsPerPixel: 32,
            bytesPerRow: width * 4, space: CGColorSpaceCreateDeviceRGB(),
            bitmapInfo: CGBitmapInfo(rawValue: CGImageAlphaInfo.premultipliedLast.rawValue),
            provider: provider, decode: nil, shouldInterpolate: false, intent: .defaultIntent)
    else { throw CocoaError(.fileReadCorruptFile) }
    return image
}

// A transparent sibling of the document tiles, above ordinary form controls.
final class FixedPlane: NSView {
    override var isFlipped: Bool { true }
    let pixels = NSView()
    override func hitTest(_ point: NSPoint) -> NSView? {
        let hit = super.hitTest(point)
        return hit === self || hit === pixels ? nil : hit
    }
}

// The layer tree is the cache. Its root has no document-sized bitmap.
final class TileSurface: NSView {
    private(set) var layoutInfo: TileLayout
    private(set) var backdrop: FixedPlane?
    private(set) var foreground: FixedPlane?
    private var scrollTop: CGFloat = 0
    private var strips: [TileIndex: [(StickyBand, CALayer)]] = [:]
    private var fixedData: [TileIndex: Data] = [:]

    // Ignore transparent space between fixed boxes, including holes inside tiles.
    func painted(at point: CGPoint) -> Bool {
        guard foreground != nil else { return false }
        let x = Int(floor(point.x * layoutInfo.density))
        let y = Int(floor(point.y * layoutInfo.density))
        for (key, pixels) in fixedData {
            let box = layoutInfo.tile(key).pixels
            guard x >= box.Min.X, y >= box.Min.Y, x < box.Max.X, y < box.Max.Y else { continue }
            let index = (y - box.Min.Y) * (box.Max.X - box.Min.X) + x - box.Min.X
            return pixels[pixels.startIndex + index * 4 + 3] != 0
        }
        return false
    }
    private let customBudget: Int?
    private var lastMovement: TimeInterval = 0
    private var projectedTravel: CGFloat = 0
    private var budget: Int {
        if let customBudget { return customBudget }
        guard let plan = layoutInfo.prefetch else { return 96 << 20 }
        return projectedTravel > viewport.height ? plan.fastBytes : plan.normalBytes
    }
    let memory: TileMemory
    private(set) var lastUse: TimeInterval = 0
    private(set) var cacheHits = 0
    private(set) var cacheMisses = 0
    private var layers: [TileIndex: CALayer] = [:]
    private(set) var retainedBytes = 0
    private(set) var visible: [TileIndex] = []
    private var viewport = CGRect.zero
    private var direction = 1
    private var ahead: [TileIndex] = []
    private var preparedArea = CGRect.zero
    var demand: [TileIndex] { visible + ahead }
    var needsTiles: Bool { demand.contains { layers[$0] == nil } }
    func containsTile(_ key: TileIndex) -> Bool { layers[key] != nil }
    func priority(of key: TileIndex) -> Int? {
        if visible.contains(key) { return 0 }
        guard ahead.contains(key) else { return nil }
        return preparedArea.intersects(layoutInfo.tile(key).css.rect) ? 1 : 2
    }
    var hasViewport: Bool { !visible.isEmpty && missing == nil }
    var missing: TileIndex? { visible.first { layers[$0] == nil } }

    init(layout: TileLayout, budget: Int? = nil, memory: TileMemory = .shared) {
        self.memory = memory
        layoutInfo = layout
        customBudget = budget
        super.init(frame: CGRect(x: 0, y: 0, width: layout.width, height: layout.height))
        let root = CAShapeLayer()
        let rgba = layout.background
        let alpha = CGFloat(rgba[3])
        if alpha > 0 {
            let color = CGColor(
                red: CGFloat(rgba[0]) / alpha, green: CGFloat(rgba[1]) / alpha,
                blue: CGFloat(rgba[2]) / alpha, alpha: alpha / 255)
            if alpha == 255 { root.backgroundColor = color } else { root.fillColor = color }
        }
        layer = root
        wantsLayer = true
        setAccessibilityElement(false)
        func makePlane(_ height: Int) -> FixedPlane {
            let plane = FixedPlane(frame: CGRect(x: 0, y: 0, width: layout.width, height: height))
            plane.pixels.frame = plane.bounds
            plane.pixels.wantsLayer = true
            plane.addSubview(plane.pixels)
            plane.setAccessibilityElement(false)
            return plane
        }
        if let height = layout.viewport {
            if layout.fixedKeys.contains(where: { $0.plane == .fixed }) { foreground = makePlane(height) }
            if layout.fixedKeys.contains(where: { $0.plane == .backdrop }) { backdrop = makePlane(height) }
        }
        memory.register(self)
    }

    required init?(coder: NSCoder) { fatalError() }
    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    // Share immutable images, leaving the displayed layers intact until the
    // new foreground and its hit geometry are ready to swap together.
    func reuseDocument(from old: TileSurface) {
        let source = old.layoutInfo
        guard layoutInfo.reuseDocumentFrom == source.id, layoutInfo.session == source.session,
              layoutInfo.width == source.width, layoutInfo.height == source.height,
              layoutInfo.scale == source.scale, layoutInfo.density == source.density,
              layoutInfo.grid.tileSize == source.grid.tileSize, layers.isEmpty else { return }
        for (key, original) in old.layers where key.plane != .fixed {
            if key.plane == .backdrop && (backdrop == nil || source.viewport != layoutInfo.viewport) { continue }
            let child = CALayer()
            child.frame = original.frame
            child.contentsScale = original.contentsScale
            child.isOpaque = original.isOpaque
            child.contents = original.contents
            host(key)?.addSublayer(child)
            layers[key] = child
            let pixels = layoutInfo.tile(key).pixels.rect
            retainedBytes += Int(pixels.width * pixels.height) * 4
        }
    }

    func update(_ rect: CGRect, prepared: CGRect = .zero, prefetch: Bool = false,
                now: TimeInterval = ProcessInfo.processInfo.systemUptime) {
        let previousBudget = budget
        let delta = rect.minY - viewport.minY
        let horizon = Double(layoutInfo.prefetch?.horizonMS ?? 0) / 1000
        if viewport.isEmpty || rect.size != viewport.size || !prefetch {
            projectedTravel = 0
            lastMovement = now
        } else if delta != 0 {
            let elapsed = max(now - lastMovement, 1.0 / 120)
            projectedTravel = abs(delta) * horizon / elapsed
            lastMovement = now
        } else if now - lastMovement > horizon {
            projectedTravel = 0
        }
        if !viewport.isEmpty && delta != 0 { direction = delta > 0 ? 1 : -1 }
        viewport = rect
        let document = layoutInfo.visible(in: rect)
        let keys = document + layoutInfo.fixedKeys
        preparedArea = prepared
        let newAhead = prefetch && layoutInfo.concurrent ? nextRows(document) : []
        guard keys != visible || ahead != newAhead || budget < previousBudget else { return }
        lastUse = now
        for key in keys where !visible.contains(key) {
            if layers[key] == nil { cacheMisses += 1 } else { cacheHits += 1 }
        }
        visible = keys
        ahead = newAhead
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        trim()
        updatePlaceholder()
        CATransaction.commit()
    }

    // Warm the first downward scroll before a gesture establishes direction.
    // Prefetch in the direction of travel, nearest row first, after reserving all
    // visible pixels in both the tab and shared budgets.
    private func nextRows(_ keys: [TileIndex]) -> [TileIndex] {
        guard let edge = direction > 0 ? keys.last : keys.first else { return [] }
        func cost(_ key: TileIndex) -> Int {
            let rect = layoutInfo.tile(key).pixels.rect
            return Int(rect.width * rect.height) * 4
        }
        let pinned = (keys + layoutInfo.fixedKeys).reduce(0) { $0 + cost($1) }
        var free = min(budget, max(0, memory.retainedLimit - memory.retained + retainedBytes)) - pinned
        var result: [TileIndex] = []
        let columns = keys.filter { $0.row == edge.row }
        let size = CGFloat(layoutInfo.grid.tileSize)
        let rows: Int
        if let plan = layoutInfo.prefetch {
            rows = min(plan.fastRows, max(plan.normalRows, Int(ceil(projectedTravel / size))))
        } else {
            rows = Int(ceil(viewport.height / size))
        }
        for offset in 0..<rows {
            let row = edge.row + (offset + 1) * direction
            guard (0..<layoutInfo.grid.rows).contains(row) else { break }
            for key in columns {
                let next = TileIndex(column: key.column, row: row)
                let bytes = cost(next)
                guard free >= bytes else { return result }
                result.append(next)
                free -= bytes
            }
        }
        return result
    }

    private func host(_ key: TileIndex) -> CALayer? {
        switch key.plane {
        case .fixed: return foreground?.pixels.layer
        case .backdrop: return backdrop?.pixels.layer
        case nil: return layer
        }
    }

    private func layerFrame(_ tile: TileRequest) -> CGRect {
        let density = layoutInfo.density
        let rect = tile.pixels.rect
        // The host is unflipped. PageView maps CSS units to points once, including zoom.
        return CGRect(
            x: rect.minX / density, y: (tile.layer == nil ? bounds.height : CGFloat(layoutInfo.viewport!)) - rect.maxY / density,
            width: rect.width / density, height: rect.height / density)
    }

    private func updatePlaceholder() {
        // Translucent tiles already include the canvas colour. Only fill uncovered cells.
        guard (1..<255).contains(layoutInfo.background[3]), let root = layer as? CAShapeLayer else { return }
        let gaps = CGMutablePath()
        for key in visible where key.plane == nil && layers[key] == nil {
            gaps.addRect(layerFrame(layoutInfo.tile(key)))
        }
        root.path = gaps
    }

    // A bar may cross tile boundaries. Use immutable slices of the received
    // image and translate each slice by the same amount in the unflipped host.
    private func split(_ image: CGImage, tile: TileRequest, key: TileIndex, parent: CALayer) throws {
        let scale = layoutInfo.density
        let pixels = tile.pixels.rect
        var parts: [(StickyBand, CALayer)] = []
        for band in layoutInfo.bands {
            let y = (CGFloat(band.top) * scale).rounded()
            let end = (CGFloat(band.top + band.height) * scale).rounded()
            let crop = CGRect(x: 0, y: y - pixels.minY, width: pixels.width, height: end - y)
                .intersection(CGRect(origin: .zero, size: pixels.size))
            if crop.isEmpty { continue }
            guard let slice = image.cropping(to: crop) else { throw CocoaError(.fileReadCorruptFile) }
            let part = CALayer()
            part.contents = slice
            part.contentsScale = scale
            part.frame = CGRect(x: 0, y: (pixels.height - crop.maxY) / scale,
                                width: crop.width / scale, height: crop.height / scale)
            part.setAffineTransform(CGAffineTransform(translationX: 0, y: scrollTop - band.offset(scrollTop)))
            parent.addSublayer(part)
            parts.append((band, part))
        }
        strips[key] = parts
    }

    func moveBands(to top: CGFloat) {
        guard !layoutInfo.bands.isEmpty, scrollTop != top else { return }
        scrollTop = top
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        for parts in strips.values {
            for (band, layer) in parts {
                layer.setAffineTransform(CGAffineTransform(translationX: 0, y: top - band.offset(top)))
            }
        }
        CATransaction.commit()
    }

    func install(_ data: Data, frame: Frame, at key: TileIndex) throws {
        let tile = layoutInfo.tile(key)
        try tile.validate(frame)
        guard frame.bytes == data.count else { throw CocoaError(.fileReadCorruptFile) }
        // An intervening scroll can make an outstanding request obsolete.
        guard priority(of: key) != nil, layers[key] == nil else { return }
        let child = CALayer()
        child.frame = layerFrame(tile)
        child.contentsScale = layoutInfo.density
        child.isOpaque = frame.tile?.opaque == true
        let pixels = try rgbaImage(data, width: frame.width, height: frame.height)
        if key.plane == .fixed && !layoutInfo.bands.isEmpty {
            child.isOpaque = false
            try split(pixels, tile: tile, key: key, parent: child)
        } else {
            child.contents = pixels
        }
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        if key.plane == .fixed { fixedData[key] = data }
        host(key)?.addSublayer(child)
        layers[key] = child
        retainedBytes += data.count
        trim()
        updatePlaceholder()
        CATransaction.commit()
    }

    // The tiles that a frame paints differently.
    func stale(_ change: FrameChange) -> Set<TileIndex> {
        func touched(_ areas: [Run.Box]?) -> [CGRect] { (areas ?? []).map { $0.rect.insetBy(dx: -1, dy: -1) } }
        let document = touched(change.changed), fixed = touched(change.fixed)
        return Set(layers.keys.filter { key in
            let box = layoutInfo.tile(key).css.rect
            switch key.plane {
            case .backdrop: return false
            case .fixed: return fixed.contains { $0.intersects(box) }
            case nil: return document.contains { $0.intersects(box) }
            }
        })
    }

    // Swap the whole of a frame at once. Tiles out of sight wait until they are needed.
    func show(_ layout: TileLayout, replacing stale: Set<TileIndex>, with fresh: [TileIndex: (Data, Frame)]) throws {
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        defer { CATransaction.commit() }
        layoutInfo = layout
        for key in stale { drop(key) }
        for (key, (data, frame)) in fresh { try install(data, frame: frame, at: key) }
        updatePlaceholder()
    }

    private func drop(_ key: TileIndex) {
        guard let layer = layers.removeValue(forKey: key) else { return }
        let pixels = layoutInfo.tile(key).pixels.rect
        retainedBytes -= Int(pixels.width * pixels.height) * 4
        strips[key] = nil
        fixedData[key] = nil
        layer.removeFromSuperlayer()
    }

    func discard(hidden: Bool) {
        ahead = []
        if hidden {
            visible = []
            viewport = .zero
            direction = 1
        }
        trim(to: 0)
        updatePlaceholder()
    }

    private func trim() {
        trim(to: budget)
        memory.rebalance()
    }

    func trim(to target: Int) {
        // Visible tiles are pinned, even if a large window alone exceeds the target.
        guard retainedBytes > target else { return }
        if target < budget { ahead = [] }
        let pinned = Set(demand)
        func distance(_ key: TileIndex) -> CGFloat {
            abs(layoutInfo.tile(key).css.rect.midY - viewport.midY)
        }
        for key in layers.keys.filter({ !pinned.contains($0) }).sorted(by: { distance($0) > distance($1) }) {
            guard retainedBytes > target else { break }
            drop(key)
        }
    }
}

// Keep the transparent drawing surface viewport-sized, even on very long documents.
final class PageOverlay: NSView {
    override var isFlipped: Bool { true }
    override func hitTest(_ point: NSPoint) -> NSView? { nil }
    override func draw(_ dirtyRect: NSRect) {
        (superview as? PageView)?.drawOverlay(dirtyRect)
    }
}
