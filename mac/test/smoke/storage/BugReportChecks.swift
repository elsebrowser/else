import AppKit
import ImageIO

extension Smoke {
    static func checkResponseLog(in directory: URL) throws {
        let files = FileManager.default
        let file = directory.appendingPathComponent("trace.log")
        let folder = directory.appendingPathComponent("responses")
        let trace = LocalResponse(method: "GET", kind: "Frame", protocol: "HTTP/2.0", media: "text/html",
                                  cache: nil, summary: "inline=1", body: "<script>_</script>")
        var row = Exchange(url: "https://example.org/frame?secret", kind: "text/html", error: "",
                           cookiesSent: 1, cookiesReceived: 2, cookiesAccepted: 1, status: 401,
                           bytes: 21, start: 0, duration: 0)
        ActivityLog(file: file, isPrivate: true).add(response: trace, for: row)
        ActivityLog(file: nil).add(response: trace, for: row)
        precondition(!files.fileExists(atPath: file.path) && !files.fileExists(atPath: folder.path))
        let log = ActivityLog(file: file)
        for i in 0...ActivityLog.responseSlots {
            row.cookiesSent = i
            log.add(response: trace, for: row)
        }
        let text = try String(contentsOf: file, encoding: .utf8)
        precondition(!text.contains("secret") && text.contains("HTTP/2.0 401 text/html"))
        precondition(text.contains("received=2 accepted=1 rejected=1") && text.contains("inline=1"))
        precondition(log.lines.isEmpty && log.events.isEmpty)
        let paths = try files.contentsOfDirectory(at: folder, includingPropertiesForKeys: nil)
        precondition(paths.count == ActivityLog.responseSlots)
        for path in paths {
            let body = try String(contentsOf: path, encoding: .utf8)
            precondition(!body.contains("secret") && !body.contains("sent=0 ") && body.hasSuffix("<script>_</script>"))
            precondition(text.contains("responses/" + path.lastPathComponent))
        }
    }

    static func checkBugReports() throws {
        let browser = Browser(engine: ProcessEngine())
        defer { browser.window.close() }
        let request = Request(type: "load", url: "https://example.invalid/", width: 800, scale: 1)
        browser.present(.failure(EngineDisconnected()), for: request)
        precondition(browser.displayedError == browser.page.string && !browser.page.string.isEmpty)
        browser.present(.success(.text("Private page contents")), for: request)
        precondition(browser.displayedError == nil)

        browser.activity.add(.click, "private button")
        browser.generation += 1
        precondition(browser.activity.lines.isEmpty && browser.activity.events.isEmpty)
        let form = ReportForm(address: request.url, isPrivate: false)
        precondition(form.mode.selectedSegment == 0 && form.address.isHidden)
        form.mode.selectedSegment = 1
        form.update()
        precondition(form.options.address && form.options.activity && !form.address.isHidden)
        precondition(form.options.console && form.options.crash && !form.options.screenshot)
        form.console.state = .off
        form.includeAddress.state = .off
        form.screenshot.state = .on
        form.update()
        precondition(!form.options.console && !form.options.address && form.address.isHidden && form.options.screenshot)
        form.mode.selectedSegment = 0
        form.update()
        precondition(!form.options.address && !form.options.activity && form.address.isHidden)
        form.mode.selectedSegment = 1
        form.update()
        precondition(form.options.address && form.options.console && !form.options.screenshot)
        let privateForm = ReportForm(address: request.url, isPrivate: true)
        privateForm.mode.selectedSegment = 1
        privateForm.update()
        precondition(!privateForm.activity.isEnabled && !privateForm.options.activity)

        // A picture has what shows of a scrolled page, the right way up.
        let page = NSView(frame: NSRect(x: 0, y: 0, width: 8, height: 40))
        page.wantsLayer = true
        for (y, color) in [(0, NSColor.black), (20, .red), (24, .blue)] {
            let part = CALayer()
            part.frame = CGRect(x: 0, y: y, width: 8, height: y == 0 ? 20 : 4)
            part.backgroundColor = color.usingColorSpace(.deviceRGB)!.cgColor
            page.layer!.addSublayer(part)
        }
        let clip = NSClipView(frame: NSRect(x: 0, y: 0, width: 8, height: 8))
        clip.documentView = page
        clip.scroll(to: NSPoint(x: 0, y: 20))
        let picture = try clip.picture()
        let image = NSBitmapImageRep(data: picture)!
        precondition(image.pixelsWide == image.pixelsHigh)
        let top = image.colorAt(x: 1, y: 1)!, bottom = image.colorAt(x: 1, y: image.pixelsHigh - 2)!
        precondition(top.blueComponent > 0.8 && top.redComponent < 0.3 && bottom.redComponent > 0.8 && bottom.blueComponent < 0.3)
        try checkReportData(picture: picture)
    }

    static func checkReportData(picture captured: Data? = nil) throws {
        let space = CGColorSpace(name: CGColorSpace.displayP3)!
        let context = CGContext(data: nil, width: 4, height: 2, bitsPerComponent: 8, bytesPerRow: 0,
                                space: space, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
        context.setFillColor(red: 1, green: 0, blue: 0, alpha: 1)
        context.fill(CGRect(x: 0, y: 0, width: 4, height: 2))
        let picture = try captured ?? BugReport.screenshotPNG(context.makeImage()!)
        guard let source = CGImageSourceCreateWithData(picture as CFData, nil),
              let image = CGImageSourceCreateImageAtIndex(source, 0, nil),
              image.colorSpace?.name == CGColorSpace.sRGB,
              captured != nil || (image.width == 4 && image.height == 2),
              let properties = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [String: Any],
              properties[kCGImagePropertyExifDictionary as String] == nil,
              properties[kCGImagePropertyGPSDictionary as String] == nil,
              properties[kCGImagePropertyTIFFDictionary as String] == nil else {
            throw NSError(domain: "BugReportChecks", code: 1, userInfo: [
                NSLocalizedDescriptionKey: "Expected an sRGB screenshot without capture metadata."
            ])
        }

        let files = FileManager.default
        let directory = files.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? files.removeItem(at: directory) }
        let info: [String: Any] = ["CFBundleShortVersionString": "0.2", "CFBundleVersion": "17",
                                   "ElseGitCommit": "abcd1234", "ElseGitDirty": true]
        let environment = BugReport.Environment(info: info)
        precondition(environment.publicDetails == "Else 0.2 (17)\nmacOS \(environment.macOS)\n\(environment.architecture)")
        precondition(environment.appVersion == "0.2" && environment.buildNumber == "17")
        precondition(environment.gitCommit == "abcd1234" && environment.gitDirty == true)
        precondition(!environment.macOS.isEmpty && !environment.architecture.isEmpty)
        let startup = RendererStartup(engineProtocol: "renderer-v11", rendererProtocol: "renderer-v10", failure: "versionMismatch")
        let report = BugReport(url: "https://example.invalid/article?id=7#section", note: "Café “menu”",
                               crash: .init(text: "fatal error: out of memory\n", date: Date(timeIntervalSince1970: 1234567800)),
                               environment: environment, rendererStartup: startup)
        try BugReport.Files(report).save(in: directory)
        try BugReport.Files(report).save(in: directory)
        let entries = try files.contentsOfDirectory(at: directory, includingPropertiesForKeys: nil)
        precondition(entries.count == 2)
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        let legacy = Data(#"{"url":"else:welcome","note":"","createdAt":"2026-12-27T12:34:56Z"}"#.utf8)
        let old = try decoder.decode(BugReport.self, from: legacy)
        precondition(old.environment == nil && old.rendererStartup == nil)
        for entry in entries {
            let saved = try decoder.decode(BugReport.self, from: Data(contentsOf: entry))
            precondition(saved == report)
        }

        let file = directory.appendingPathComponent("log/activity.log")
        let activity = ActivityLog(file: file)
        for i in 0...ActivityLog.limit { activity.add(.click, "click \(i)\nnext") }
        precondition(activity.lines.count == ActivityLog.limit && activity.lines[0].hasSuffix("  click 1 next"))
        let logged = try String(contentsOf: file, encoding: .utf8).split(separator: "\n")
        precondition(logged.count == ActivityLog.limit + 1 && logged[0] == "+0 ms  click 0 next")
        for (page, text) in [(1, "a\n"), (1, "a\nb\n"), (1, "a\nb\n"), (2, "a\n"), (2, "c\n")] { activity.add(console: text, page: page) }
        let consoleLog = try String(contentsOf: file, encoding: .utf8)
        precondition(consoleLog.hasSuffix("  click \(ActivityLog.limit) next\na\nb\na\nc\n"))
        precondition(activity.lines.count == ActivityLog.limit && activity.lines.last!.hasSuffix(" next"))

        precondition(activity.events.count == ActivityLog.limit)
        activity.reset()
        activity.add(.frame, "secret.example #delete-account", durationMs: 342, waitMs: 12)
        let viewport = BugReport.Viewport(width: 800, height: 600, zoomPercent: 100, scale: 2)
        let standard = BugReport.standard(note: "slow", activity: activity, viewport: viewport, startup: startup)
        let clean = try BugReport.Files(standard)
        precondition(clean.picture == nil && !String(decoding: clean.json, as: UTF8.self).contains("secret"))
        let decoded = try decoder.decode(BugReport.self, from: clean.json)
        precondition(decoded.events == [ActivityEvent(event: .frame, elapsedMs: 0, durationMs: 342, waitMs: 12)])
        precondition(decoded.viewport == viewport && decoded.uptimeSeconds != nil && decoded.rendererStartup == startup)
        precondition(decoded.url == nil && decoded.pageError == nil && decoded.activity == nil && decoded.console == nil && decoded.crash == nil)
        var detailed = standard
        detailed.activity = activity.lines
        detailed.console = "secret console"
        let full = try BugReport.Files(detailed)
        for payload in [clean, full] {
            let fields = try JSONSerialization.jsonObject(with: payload.json) as! [String: Any]
            precondition(fields["createdAt"] == nil)
        }
        activity.reset()
        let frozen = try decoder.decode(BugReport.self, from: full.json)
        precondition(frozen.activity == ["+0 ms  secret.example #delete-account"] && frozen.console == "secret console")
        precondition(activity.events.isEmpty && activity.lines.isEmpty)

        try checkResponseLog(in: directory)
        let privateFile = directory.appendingPathComponent("private.log")
        let hidden = ActivityLog(file: privateFile, isPrivate: true)
        hidden.add(.click, "secret click")
        hidden.add(console: "secret console", page: 1)
        precondition(!hidden.isKept && hidden.lines.isEmpty && hidden.events.isEmpty && !files.fileExists(atPath: privateFile.path))
        let memory = ActivityLog(file: nil)
        memory.add(.click, "only in memory")
        precondition(!memory.isKept && memory.events.count == 1 && memory.lines.count == 1)

        let shots = directory.appendingPathComponent("shots")
        let payload = try BugReport.Files(report, picture: picture)
        try payload.save(in: shots)
        let names = try files.contentsOfDirectory(at: shots, includingPropertiesForKeys: nil)
        let json = names.first { $0.pathExtension == "json" }!
        let jsonBytes = try Data(contentsOf: json)
        precondition(jsonBytes == payload.json)
        let saved = try decoder.decode(BugReport.self, from: jsonBytes)
        precondition(names.count == 2 && saved.screenshot == json.deletingPathExtension().lastPathComponent + ".png")
        let kept = try Data(contentsOf: shots.appendingPathComponent(saved.screenshot!))
        precondition(kept == picture)
    }
}
