import AppKit

@MainActor
struct Smoke {
    static func main() async throws {
        if CommandLine.arguments.count == 4, CommandLine.arguments[1] == "--outer-check" {
            guard #available(macOS 26, *) else { throw CocoaError(.featureUnsupported) }
            guard outboundDenied() else { throw SandboxFailure.unrestrictedPeer }
            print("PASS UI denied direct TCP connection")
            let engine = ProcessEngine()
            defer { engine.close() }
            try await checkVideoPage(engine, address: CommandLine.arguments[2])
            print("PASS supervised XPC video pixels, sharing and deferred loading")
            print("PASS image and movie helper TCP denial probes")
            try await checkSandbox(engine, outside: CommandLine.arguments[3])
            return
        }
        if CommandLine.arguments.count >= 3 && CommandLine.arguments[1] == "--denied-read" {
            for path in CommandLine.arguments.dropFirst(2) { try checkDeniedAccess(path) }
            return
        }
        // The test executable doubles as a controlled helper process.
        if CommandLine.arguments.count == 1 {
            try serveTestPipe()
            return
        }
        if CommandLine.arguments.dropFirst() == ["--report-data-check"] {
            try checkReportData()
            print("PASS report privacy, activity logging and saved files")
            return
        }
        _ = NSApplication.shared
        if CommandLine.arguments.dropFirst() == ["--site-scripts", "-no-js"] {
            try await checkSiteScripts()
            return
        }
        if CommandLine.arguments.dropFirst() == ["--tile-scheduler-check"] {
            try await checkScheduler(pipePeer)
            print("PASS tile scheduler")
            return
        }
        if CommandLine.arguments.dropFirst() == ["--common-checks"] {
            try await checkCommon()
            return
        }
        if CommandLine.arguments.dropFirst() == ["--bug-report-check"] {
            try checkBugReports()
            try await checkStartupReport()
            return
        }
        if CommandLine.arguments.dropFirst() == ["--tab-budget-check"] {
            try await checkTabUnloading()
            print("PASS tab budget and restoration")
            return
        }
        if CommandLine.arguments.dropFirst() == ["--navigation-check"] {
            try checkGeometry()
            try checkFavourites()
            try await checkFeedRefresh()
            try checkReminders()
            try checkAddressSuggestions()
            try await checkAddressBar()
            try await checkNavigationSwap()
            if pipePeer.lastPathComponent == "pipe-peer" { try await checkConcurrentPipe() }
            return
        }
        if CommandLine.arguments.count == 4, CommandLine.arguments[2] == "--motion-fixture" {
            try await checkMotion(URL(fileURLWithPath: CommandLine.arguments[1]), address: CommandLine.arguments[3])
            print("PASS supervised XPC --motion-fixture")
            return
        }
        if CommandLine.arguments.contains("--bench-scroll") {
            try await benchmarkScroll(URL(fileURLWithPath: CommandLine.arguments[1]), address: CommandLine.arguments.last!)
            return
        }
        if CommandLine.arguments.contains("--stress") {
            guard let cycles = Int(CommandLine.arguments.last!), cycles > 0 else {
                fatalError("Pass a positive number of cycles")
            }
            try await stressTabs(URL(fileURLWithPath: CommandLine.arguments[1]), cycles: cycles)
            return
        }
        let executable = URL(fileURLWithPath: CommandLine.arguments[1])
        if CommandLine.arguments.count == 4 {
            let fixture = CommandLine.arguments[2], address = CommandLine.arguments[3]
            switch fixture {
            case "--search-fixture": try await checkSearchReader(executable, archive: address)
            case "--script-assets-fixture": try await checkScriptAssets(executable, archive: address)
            case "--javascript-fixture":
                let browser = Browser(engine: ProcessEngine(executable: executable))
                defer { browser.window.close() }
                for (path, expected) in [("/classic", "classic result"), ("/module", "module result"), ("/csp", "static result")] {
                    browser.openAddress(address + path)
                    let page = try await ready(browser)
                    precondition(page.find(expected), "Missing " + expected + " on " + path)
                }
                try await checkButtons(browser, address: address + "/click")
                try await checkTabIsolation(executable, address: address + "/click")
            case "--session-fixture": try await checkSessionRestore(executable, origin: address)
            case "--download-fixture": try await checkDownloads(executable, address: address)
            case "--form-fixture": try await checkFormPage(executable, address: address)
            default: throw CocoaError(.fileReadCorruptFile)
            }
            if CommandLine.arguments[1] == "--supervised" {
                print("PASS supervised XPC " + fixture)
            }
            return
        }
        if CommandLine.arguments.contains("--bench-tiles") {
            try await benchmarkTiles(executable)
            return
        }
        if CommandLine.arguments.contains("--bench-transfer") {
            try await benchmarkTransfer(executable)
            return
        }
        try await checkCommon()
        try checkAddressSuggestions()
        try await checkNewTabFocus(executable)
        try await checkDomainSettings()
        try await checkCookieStore(executable)
        try await checkPreferences(executable)
        try await checkStartupReport()
        try await checkConcurrentPipe()
        try await checkScaleChange(executable)
        try checkGeometry()
        try checkTranslucentTile()
        try await checkTileGrid(executable)
        try await checkTileScroll(executable)
        try await checkTileResize(executable)
        try await checkNavigationSwap()
        try await checkScheduler(executable)
        try await checkWindow(executable, tiled: false)
        try await checkWindow(executable, tiled: true)
        let engine = ProcessEngine(executable: executable)
        defer { engine.close() }
        let a = ProcessSample(pid: 10, clock: 100, cpu: 25, resident: 0)
        let b = ProcessSample(pid: 10, clock: 200, cpu: 75, resident: 0)
        precondition(b.percent(since: a) == 50 && a.percent(since: a) == nil)
        precondition(ProcessSample.read(getpid()) != nil)
        var heights: [Int] = []
        for (address, width, density) in [
            ("else:welcome", 960, 2), ("bad\naddress", 480, 1),
            ("else:welcome", 480, 1), ("else:welcome", 480, 2),
        ] {
            let request = Request(generation: heights.count, url: address, width: width, scale: density)
            do {
                guard case .rgba(let data, let frame) = try await engine.load(request) else {
                    fatalError("Missing frame")
                }
                precondition(
                    address == "else:welcome" && frame.scale == density && frame.width == width * density)
                precondition(data.count == frame.width * frame.height * 4 && frame.runs?.isEmpty == false)
                let text = PageText(frame.runs ?? [])
                guard let title = text.find("else", after: 0) else {
                    fatalError("Missing title")
                }
                precondition(text.string.substring(with: title) == "Else")
                precondition(text.find("missing term", after: 0) == nil)
                let first = text.spans.first!
                precondition(text.position(at: first.run.rect.origin) == 0)
                precondition(first.highlight(first.range) == first.run.rect)
                precondition((frame.timing?.paint ?? 0) > 0 && frame.transfer != nil)
                var inspect = request
                inspect.type = "source"
                guard case .source(let source) = try await engine.load(inspect) else { fatalError("Missing source") }
                precondition(source.text.hasPrefix("<!doctype html>") && source.text.contains("<h1>Else"))
                precondition(source.spans.contains { $0.kind == .attribute })
                inspect.type = "dom"
                guard case .tree(let tree) = try await engine.load(inspect),
                    let heading = tree.firstIndex(where: { $0.label == "<h1>" })
                else { fatalError("Missing DOM") }
                inspect.type = "boxes"
                guard case .boxes(let boxes) = try await engine.load(inspect) else { fatalError("Missing boxes") }
                let titleLine = text.spans.first { NSLocationInRange(title.location, $0.range) }!.run.rect
                precondition(boxes.contains { $0.node == heading && $0.bounds.rect.contains(titleLine) })
                inspect.type = "styles"
                inspect.node = heading
                guard case .source(let css) = try await engine.load(inspect) else { fatalError("Missing styles") }
                precondition(css.text.contains("font-size: \(min(width / 10, 56))px;") && css.text.contains("line-height: 110%;"))
                precondition(css.text.contains("Matched rules") && css.spans.contains { $0.kind == .property })
                precondition(tree[heading].spans?.first?.kind == .tag)
                inspect.type = "network"
                guard case .network(let rows) = try await engine.load(inspect) else {
                    fatalError("Missing network")
                }
                precondition(rows.isEmpty)
                heights.append(frame.height / density)
                print(frame.width, frame.height)
            } catch {
                precondition(address != "else:welcome")
            }
        }
        // App Sandbox can deny proc_pid_rusage for a child even while
        // the helper is serving requests. Its PID and recovery are required.
        precondition(engine.processID != nil)
        if ProcessSample.read(engine.processID) == nil {
            print("Helper CPU and RSS unavailable under App Sandbox")
        }
        precondition(heights[1] > heights[0] && heights[1] == heights[2])
        try await checkDisconnect(engine)
        FileHandle.standardOutput.write(Data("PASS sandbox helper recovery\n".utf8))
        try await checkSandbox(engine, outside: CommandLine.arguments[2])
    }
}
