import AppKit
import ImageIO
import UniformTypeIdentifiers

struct BugReport: Codable, Equatable {
    var url: String?
    let note: String
    var pageError: String?
    var crash: Crash?
    var console: String? // what the page’s scripts said, with their errors
    var events: [ActivityEvent]?
    var activity: [String]? // detailed, may contain page data
    var uptimeSeconds: Int?
    var appMemoryMiB: UInt64?
    var javaScriptEnabled: Bool?
    var viewport: Viewport?
    var screenshot: String?
    var environment: Environment?
    var rendererStartup: RendererStartup?

    @MainActor
    static func standard(note: String, activity: ActivityLog, viewport: Viewport, startup: RendererStartup?, javaScriptDisabled: Bool = false) -> BugReport {
        BugReport(note: note, events: activity.events.isEmpty ? nil : activity.events,
                  uptimeSeconds: Int(ProcessInfo.processInfo.systemUptime - appStart),
                  appMemoryMiB: ProcessSample.read(getpid()).map { $0.resident / 1_048_576 },
                  javaScriptEnabled: !javaScriptDisabled && !Application.javaScriptLocked, viewport: viewport,
                  environment: appEnvironment, rendererStartup: startup)
    }

    struct Viewport: Codable, Equatable {
        let width, height, zoomPercent: Int
        let scale: CGFloat
    }

    struct Environment: Codable, Equatable {
        let appVersion: String?
        let buildNumber: String?
        let gitCommit: String?
        let gitDirty: Bool?
        let macOS: String
        let architecture: String

        var publicDetails: String {
            var version = "Else"
            if let appVersion { version += " \(appVersion)" }
            if let buildNumber { version += " (\(buildNumber))" }
            return "\(version)\nmacOS \(macOS)\n\(architecture)"
        }

        init(info: [String: Any]) {
            appVersion = info["CFBundleShortVersionString"] as? String
            buildNumber = info["CFBundleVersion"] as? String
            gitCommit = info["ElseGitCommit"] as? String
            gitDirty = info["ElseGitDirty"] as? Bool
            macOS = ProcessInfo.processInfo.operatingSystemVersionString
            #if arch(arm64)
            architecture = "arm64"
            #elseif arch(x86_64)
            architecture = "x86_64"
            #else
            architecture = "unknown"
            #endif
        }
    }

    struct Crash: Codable, Equatable {
        let text: String
        let date: Date
    }

    static let developerDirectory = (Bundle.main.object(forInfoDictionaryKey: "ElseBugReports") as? String)
        .map { URL(fileURLWithPath: $0, isDirectory: true) }

    struct Files {
        let name = UUID().uuidString
        let json: Data
        let picture: Data?

        init(_ report: BugReport, picture: Data? = nil) throws {
            self.picture = picture
            var copy = report
            copy.screenshot = picture == nil ? nil : name + ".png"
            let encoder = JSONEncoder()
            encoder.dateEncodingStrategy = .iso8601
            encoder.outputFormatting = [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes]
            json = try encoder.encode(copy)
        }

        func save(in directory: URL) throws {
            let files = FileManager.default
            try files.createDirectory(at: directory, withIntermediateDirectories: true,
                                      attributes: [.posixPermissions: 0o700])
            let image = directory.appendingPathComponent(name + ".png")
            try picture?.write(to: image, options: .atomic)
            do {
                try json.write(to: directory.appendingPathComponent(name + ".json"), options: .atomic)
            } catch {
                if picture != nil { try? files.removeItem(at: image) }
                throw error
            }
        }
    }
}

extension NSView {
    // What shows of a view, as a PNG file, without any window over it.
    func picture() throws -> Data {
        let area = visibleRect
        guard let image = bitmapImageRepForCachingDisplay(in: area) else { throw CocoaError(.fileWriteUnknown) }
        cacheDisplay(in: area, to: image)
        guard let source = image.cgImage else { throw CocoaError(.fileWriteUnknown) }
        return try BugReport.screenshotPNG(source)
    }
}

extension BugReport {
    // Draw into fresh sRGB pixels so the display profile and capture metadata
    // cannot follow the screenshot into the report.
    static func screenshotPNG(_ source: CGImage) throws -> Data {
        let data = NSMutableData()
        guard let space = CGColorSpace(name: CGColorSpace.sRGB),
              let context = CGContext(data: nil, width: source.width, height: source.height,
                                      bitsPerComponent: 8, bytesPerRow: 0, space: space,
                                      bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else {
            throw CocoaError(.fileWriteUnknown)
        }
        context.draw(source, in: CGRect(x: 0, y: 0, width: source.width, height: source.height))
        guard let image = context.makeImage(),
              let output = CGImageDestinationCreateWithData(data, UTType.png.identifier as CFString, 1, nil) else {
            throw CocoaError(.fileWriteUnknown)
        }
        CGImageDestinationAddImage(output, image, nil)
        guard CGImageDestinationFinalize(output) else { throw CocoaError(.fileWriteUnknown) }

        // ImageIO adds EXIF even for a fresh bitmap. Keep only the PNG image
        // and colour chunks, including their original checksums.
        let png = data as Data
        var result = Data(png.prefix(8))
        var offset = 8
        while offset < png.count {
            guard png.count - offset >= 12 else { throw CocoaError(.fileWriteUnknown) }
            let size = png[offset..<(offset + 4)].reduce(0) { $0 * 256 + Int($1) }
            let end = offset + 12 + size
            guard end <= png.count else { throw CocoaError(.fileWriteUnknown) }
            switch String(decoding: png[(offset + 4)..<(offset + 8)], as: UTF8.self) {
            case "IHDR", "PLTE", "IDAT", "IEND", "tRNS", "sRGB", "gAMA", "cHRM":
                result.append(png[offset..<end])
            default: break
            }
            offset = end
        }
        return result
    }
}

extension Browser {
    private func consoleText() async -> String? {
        guard !loading, displayed == generation,
            case .source(let console)? = try? await engine.load(Request(generation: generation, type: "console", url: "", width: 0, scale: 1)),
            !console.text.isEmpty else { return nil }
        return String(console.text.suffix(20_000))
    }

    private func standardReport(note: String) -> BugReport {
        let size = scroll.contentView.bounds.size
        let viewport = BugReport.Viewport(width: Int(size.width), height: Int(size.height),
                                          zoomPercent: Self.zoomLevels[zoomIndex], scale: window.backingScaleFactor)
        return .standard(note: note, activity: activity, viewport: viewport, startup: (engine as? ProcessEngine)?.rendererStartup,
                         javaScriptDisabled: displayedJavaScriptDisabled)
    }

    @objc func reportBug() {
        suggestions.dismiss()
        Task { @MainActor in
            guard let directory = BugReport.developerDirectory else {
                await showPublicBugReport()
                return
            }
            let source = generation
            let form = ReportForm(address: currentURL, isPrivate: isPrivate)
            while await form.edit(in: window) {
                do {
                    var report = standardReport(note: form.note.stringValue)
                    let options = form.options
                    if options.address {
                        let url = form.address.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
                        guard isBundledPage(url) || SavedPages.webPage(url) else {
                            form.error("Enter a page URL without a username or password.")
                            continue
                        }
                        report.url = url
                    }
                    if options.activity, !activity.lines.isEmpty { report.activity = activity.lines }
                    if options.console { report.console = await consoleText() }
                    if options.crash {
                        report.pageError = displayedError
                        report.crash = await (engine as? ProcessEngine)?.rendererDiagnostics().crash
                    }
                    guard generation == source, !motion.closed else {
                        status.stringValue = "Page changed. Open a new bug report."
                        return
                    }
                    if options.screenshot && scroll.holdingPage {
                        form.error("Wait for the new page to appear before including a screenshot.")
                        continue
                    }
                    let picture = options.screenshot ? try scroll.contentView.picture() : nil
                    try BugReport.Files(report, picture: picture).save(in: directory)
                    status.stringValue = "Bug report saved on this Mac"
                    return
                } catch {
                    form.error(error.localizedDescription)
                }
            }
        }
    }
}
