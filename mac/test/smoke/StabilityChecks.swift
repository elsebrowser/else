import AppKit

extension Smoke {
    // Run the actual AppKit event loop so scroll animations and deferred
    // teardown get the same opportunity to finish as in the desktop app.
    static func runVisible() {
        let app = NSApplication.shared
        guard !NSScreen.screens.isEmpty else {
            FileHandle.standardError.write(Data("A logged-in Mac display is required.\n".utf8))
            exit(1)
        }
        NSWindow.allowsAutomaticWindowTabbing = false
        app.setActivationPolicy(.regular)
        Task { @MainActor in
            do {
                let executable = URL(fileURLWithPath: CommandLine.arguments[1])
                if CommandLine.arguments.contains("--manual") {
                    try await checkDisplays(executable)
                } else {
                    guard let cycles = Int(CommandLine.arguments.last!), cycles > 0 else { exit(2) }
                    try await stressTabs(executable, cycles: cycles, visible: true)
                }
                exit(0)
            } catch {
                FileHandle.standardError.write(Data("Visible check failed: \(error)\n".utf8))
                exit(1)
            }
        }
        app.run()
    }

    static func checkDisplays(_ executable: URL) async throws {
        let tab = Browser(engine: ProcessEngine(executable: executable))
        defer { tab.engine.close() }
        tab.window.center()
        tab.window.makeKeyAndOrderFront(nil)
        NSApp.activate()
        tab.submit(self)
        let view = try await welcomeReady(tab)
        let labels = view.accessibilityChildren() as! [NSAccessibilityElement]
        precondition(labels.last?.accessibilityLabel() == "Join us on GitHub")
        print("Welcome article ready. Close the window to finish.")
        var lastScale: CGFloat = 0
        var voiceOver = false
        while tab.window.isVisible {
            if NSWorkspace.shared.isVoiceOverEnabled != voiceOver {
                voiceOver.toggle()
                print("VoiceOver enabled:", voiceOver)
            }
            let scale = tab.window.backingScaleFactor
            if scale != lastScale, !tab.loading, tab.tileTask == nil,
               view.tiles?.layoutInfo.scale == Int(scale) {
                lastScale = scale
                print("Window and tiles agree at scale", scale)
            }
            try await Task.sleep(for: .milliseconds(200))
        }
    }

    // All stress windows use a synthetic session independent of saved data.
    static func stressTabs(_ executable: URL, cycles: Int, visible: Bool = false) async throws {
        let start = ProcessInfo.processInfo.systemUptime
        let persistent = Browser(engine: ProcessEngine(executable: executable))
        defer { persistent.window.close() }
        if visible {
            persistent.window.center()
            persistent.window.makeKeyAndOrderFront(nil)
        }
        persistent.submit(self)
        try await ready(persistent)
        let original = persistent.engine.processID!
        print("First window ready (ms)", Int((ProcessInfo.processInfo.systemUptime - start) * 1000))

        var firstFrames: [Double] = []
        var peakHelpers: UInt64 = 0
        let transient = NSHashTable<Browser>.weakObjects()
        let helpers = NSHashTable<AnyObject>.weakObjects()
        let scrollers = NSHashTable<NSScroller>.weakObjects()
        func runCycle(_ cycle: Int) async throws {
            let timeout = DispatchWorkItem { fatalError("Tab stress cycle timed out") }
            DispatchQueue.global().asyncAfter(deadline: .now() + 20, execute: timeout)
            defer { timeout.cancel() }
            var tabs: [Browser] = []
            defer {
                for tab in tabs {
                    tab.window.close()
                    precondition(tab.engine.processID == nil)
                }
            }
            for _ in 1..<8 {
                let tab = Browser(engine: ProcessEngine(executable: executable))
                tabs.append(tab)
                transient.add(tab)
                if visible {
                    tab.window.center()
                    tab.window.orderFront(nil)
                }
                if let scroller = tab.scroll.verticalScroller { scrollers.add(scroller) }
                tab.submit(self)
            }
            for tab in tabs {
                try await ready(tab)
                let engine = tab.engine as! ProcessEngine
                helpers.add(engine.testProcess!)
                firstFrames.append(tab.metrics.navigation! * 1000)
            }
            let open = [persistent] + tabs
            let pids = open.compactMap { $0.engine.processID }
            precondition(pids.count == open.count && Set(pids).count == 1)
            for (index, tab) in open.enumerated() {
                let width = 500 + (cycle + index) % 5 * 100
                tab.window.setContentSize(NSSize(width: width, height: 300))
                tab.window.contentView?.layoutSubtreeIfNeeded()
                let view = try await ready(tab)
                view.scroll(NSPoint(x: 0, y: view.frame.height))
                view.scroll(.zero)
                try await ready(tab)
                tab.openAddress("else:welcome")
                try await ready(tab)
                tab.back(self)
                try await ready(tab)
                tab.reload(self)
                try await ready(tab)
                precondition(tab.displayedURL == "else:welcome" && tab.window.isVisible == visible)
            }
            // App Sandbox can deny sampling another process, even a live supervisor.
            let samples = Set(pids).compactMap { ProcessSample.read($0)?.resident }
            if samples.count == 1 {
                peakHelpers = max(peakHelpers, samples.reduce(0, +))
            }
            let restarted = tabs[0].engine as! ProcessEngine
            try await checkDisconnect(restarted)
            helpers.add(restarted.testProcess!)
            precondition(persistent.engine.processID == original)
        }
        for cycle in 1...cycles {
            try await runCycle(cycle)
            CATransaction.flush()
            try await Task.sleep(for: .milliseconds(50))
            let deadline = SuspendingClock.now + .seconds(2)
            while !helpers.allObjects.isEmpty && SuspendingClock.now < deadline {
                try await Task.sleep(for: .milliseconds(10))
            }
            precondition(helpers.allObjects.isEmpty, "Exited process still retained")
            precondition(transient.allObjects.isEmpty, "Closed tab still retained")
            precondition(TileMemory.shared.inFlight == 0)
            precondition(TileMemory.shared.retained <= TileMemory.shared.retainedLimit)
            let rss = ProcessSample.read(getpid())!.resident >> 20
            let retained = TileMemory.shared.retained >> 10
            var heap = malloc_statistics_t()
            malloc_zone_statistics(nil, &heap)
            let line = "Cycle \(cycle) one tab remaining, UI RSS (MiB) \(rss) retained tiles (KiB) \(retained)"
                + " heap (KiB) \(heap.size_in_use >> 10) blocks \(heap.blocks_in_use) temporary scrollers \(scrollers.allObjects.count)\n"
            FileHandle.standardOutput.write(Data(line.utf8))
        }
        try await Task.sleep(for: .seconds(3))
        print("Temporary scrollers after idle", scrollers.allObjects.count)
        print("New tab median to first frame (ms)", firstFrames.sorted()[firstFrames.count / 2])
        if peakHelpers > 0 {
            print("Largest eight-helper RSS sample (MiB)", peakHelpers >> 20)
        } else {
            print("Helper RSS unavailable")
        }
    }
}
