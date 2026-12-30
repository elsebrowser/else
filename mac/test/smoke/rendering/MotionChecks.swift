import AppKit

extension Smoke {
    // The colour that the window has at a point of the page.
    private static func colour(_ view: PageView, x: CGFloat, y: CGFloat) -> [UInt8] {
        let surface = view.tiles!
        let context = CGContext(data: nil, width: 1, height: 1, bitsPerComponent: 8, bytesPerRow: 4,
            space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
        context.translateBy(x: -x, y: y + 1 - surface.bounds.height)
        surface.layer!.render(in: context)
        let bytes = context.data!.assumingMemoryBound(to: UInt8.self)
        return [bytes[0], bytes[1], bytes[2]]
    }

    static func clickBanner(_ page: PageView, _ title: String, _ expected: String) async throws {
        let button = page.forms.visible.compactMap { $0 as? NSButton }.first { $0.accessibilityLabel() == title }
        guard let button else { fatalError("No button " + title) }
        button.performClick(nil)
        let deadline = SuspendingClock.now + .seconds(5)
        while !page.find(expected) && SuspendingClock.now < deadline { try await Task.sleep(for: .milliseconds(20)) }
        precondition(page.find(expected), "Pressing " + title + " did nothing")
    }

    // Buttons that a page's scripts listen to, on a banner that each of them closes.
    static func checkButtons(_ browser: Browser, address: String) async throws {
        for (title, expected) in [("Reject", "submit closed"), ("Accept", "button closed"), ("Send", "form closed")] {
            browser.openAddress(address)
            let page = try await ready(browser)
            precondition(page.find("original"))
            try await clickBanner(page, title, expected)
            precondition(page.forms.visible.isEmpty, "The buttons of the banner are still there")
        }
        print("PASS page buttons tell scripts of a click")
    }

    // A box that goes from red to blue, a paragraph that turns green under the
    // pointer over a moment, and one that grows there.
    static func checkMotion(_ executable: URL, address: String) async throws {
        let browser = Browser(engine: ProcessEngine(executable: executable))
        defer { browser.window.close() }
        browser.openAddress(address)
        let view = try await ready(browser)
        guard !Browser.reducedMotion else {
            print("SKIP motion, as this Mac asks for less of it")
            return
        }
        var seen: Set<[UInt8]> = []
        let start = SuspendingClock.now
        while SuspendingClock.now < start + .seconds(1.5) {
            seen.insert(colour(view, x: 20, y: 20))
            try await Task.sleep(for: .milliseconds(20))
        }
        precondition(seen.count > 8, "The box had only \(seen.count) colours")
        precondition(colour(view, x: 20, y: 20) == [0, 0, 255], "The box ended as \(colour(view, x: 20, y: 20))")
        let frames = browser.motion.frames
        try await Task.sleep(for: .milliseconds(300))
        precondition(browser.motion.frames == frames, "A page at rest asked for frames")
        print("PASS \(frames) frames in a second, and none at rest")

        func point(_ y: CGFloat) -> NSPoint { view.convert(NSPoint(x: 20, y: y), to: nil) }
        browser.pointerMoved(to: point(150), pressed: false)
        try await Task.sleep(for: .milliseconds(150))
        let between = colour(view, x: 200, y: 180)
        try await Task.sleep(for: .milliseconds(600))
        precondition(colour(view, x: 200, y: 180) == [0, 255, 0], "Under the pointer it is \(colour(view, x: 200, y: 180))")
        precondition(between[0] > 0 && between[0] < 255, "The change was not gradual: \(between)")
        browser.pointerMoved(to: nil, pressed: false)
        try await Task.sleep(for: .milliseconds(700))
        precondition(colour(view, x: 200, y: 180) == [255, 255, 255])

        // This one makes the page longer, which takes a layout.
        let height = view.bounds.height
        browser.pointerMoved(to: point(250), pressed: false)
        try await Task.sleep(for: .milliseconds(400))
        _ = try await ready(browser)
        precondition(view.bounds.height == height + 500, "The page went from \(height) to \(view.bounds.height)")
        browser.pointerMoved(to: nil, pressed: false)
        try await Task.sleep(for: .milliseconds(400))
        precondition(view.bounds.height == height)
        print("PASS transitions and layout under the pointer")
    }
}
