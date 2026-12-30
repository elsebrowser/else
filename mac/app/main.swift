import AppKit

let appStart = ProcessInfo.processInfo.systemUptime
// Snapshot the running build before another build can replace the bundle.
let appEnvironment = BugReport.Environment(info: Bundle.main.infoDictionary ?? [:])
if CommandLine.arguments.dropFirst() == ["--sitecompare"] {
    SiteComparison.start()
}

#if SMOKE_TEST
    if CommandLine.arguments.contains("--visible") {
        Smoke.runVisible()
    } else {
        do {
            try await Smoke.main()
        } catch {
            FileHandle.standardError.write(Data("Smoke test failed: \(error)\n".utf8))
            exit(1)
        }
    }
#else
    let app = NSApplication.shared
    let delegate = Application()
    delegate.prepareLaunch()
    app.delegate = delegate
    app.setActivationPolicy(.regular)
    app.run()
#endif
