import AppKit

// Overlay the viewport so starting or finishing a load never causes reflow.
final class LoadBar: NSView {
    private var delay: Task<Void, Never>?
    private(set) var fraction: CGFloat = 0 {
        didSet {
            needsDisplay = true
            setAccessibilityValue(fraction)
        }
    }
    private(set) var active = false

    override init(frame: NSRect) {
        super.init(frame: frame)
        isHidden = true
        setAccessibilityElement(true)
        setAccessibilityRole(.progressIndicator)
        setAccessibilityLabel("Loading page")
        setAccessibilityMinValue(0)
        setAccessibilityMaxValue(1)
    }

    required init?(coder: NSCoder) { fatalError() }
    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    override func draw(_ dirtyRect: NSRect) {
        NSColor.controlAccentColor.withAlphaComponent(0.12).setFill()
        bounds.fill()
        NSColor.controlAccentColor.setFill()
        CGRect(x: 0, y: 0, width: bounds.width * fraction, height: bounds.height).fill()
    }

    func start() {
        cancel()
        active = true
        fraction = 0.08
        // Avoid flashing the bar for local pages and quick history changes.
        delay = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(120))
            if !Task.isCancelled { self?.isHidden = false }
        }
    }

    func uploading(_ percent: Int) {
        guard active else { return }
        fraction = max(fraction, 0.08 + 0.72 * CGFloat(percent) / 100)
    }

    func received(_ completed: Int) {
        guard active else { return }
        // CSS may discover further resources. Advance only on actual HTTP
        // completions, reserving the last stretch for layout and visible tiles.
        let n = CGFloat(completed)
        fraction = max(fraction, 0.08 + 0.8 * n / (n + 4))
    }

    func painted(_ surface: TileSurface) {
        guard active, !surface.visible.isEmpty else { return }
        let ready = surface.visible.count(where: surface.containsTile)
        if ready == surface.visible.count {
            finish()
        } else {
            fraction = max(fraction, 0.9 + 0.1 * CGFloat(ready) / CGFloat(surface.visible.count))
        }
    }

    func finish() {
        guard active else { return }
        delay?.cancel()
        active = false
        fraction = 1
        guard !isHidden else { return }
        delay = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(120))
            if !Task.isCancelled { self?.isHidden = true }
        }
    }

    func cancel() {
        delay?.cancel()
        active = false
        isHidden = true
    }
}
