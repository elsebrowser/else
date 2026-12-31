import AppKit
import UserNotifications

@MainActor
final class Application: NSObject, NSApplicationDelegate {
    let feeds: FeedReader
    let bookmarks: SavedPages
    let history: SavedPages
    let sessions: BrowserSessions
    var userAgentOverride: String? {
        get { defaults.string(forKey: "UserAgentOverride") }
        set { defaults.set(newValue, forKey: "UserAgentOverride") }
    }
    // The empty key holds global CSS. Other keys are exact hosts or host/path pairs.
    var webStyles: [String: String] {
        get { defaults.dictionary(forKey: "WebStyles") as? [String: String] ?? [:] }
        set { defaults.set(newValue, forKey: "WebStyles") }
    }
    var readerCSS: String? {
        get { defaults.string(forKey: "ReaderCSS") }
        set { defaults.set(newValue, forKey: "ReaderCSS") }
    }
    var cookieOptOut: Bool {
        get { defaults.bool(forKey: "CookieOptOut") }
        set { defaults.set(newValue, forKey: "CookieOptOut") }
    }
    var scriptRestrictions: Request.ScriptRestrictions {
        get {
            .init(inlineHandlers: !defaults.bool(forKey: "AllowInlineHandlers"),
                  dynamicCode: defaults.bool(forKey: "BlockDynamicCode"))
        }
        set {
            defaults.set(!newValue.inlineHandlers, forKey: "AllowInlineHandlers")
            defaults.set(newValue.dynamicCode, forKey: "BlockDynamicCode")
        }
    }
    var trustedFontsOnly: Bool {
        get { defaults.bool(forKey: "TrustedFontsOnly") }
        set { defaults.set(newValue, forKey: "TrustedFontsOnly") }
    }
    // Supplied by the supervisor from the same bundled list as Security settings.
    var defaultDenyRules: [String]?
    var denyRules: [String]? {
        get { defaults.stringArray(forKey: "DenyRules") }
        set { defaults.set(newValue, forKey: "DenyRules") }
    }
    var challengeHosts: [String]? {
        get { defaults.stringArray(forKey: "ChallengeHosts") }
        set { defaults.set(newValue, forKey: "ChallengeHosts") }
    }
    var traceAPIs: Bool {
        get { defaults.bool(forKey: "TraceAPIs") }
        set { defaults.set(newValue, forKey: "TraceAPIs") }
    }
    let libraryTotals: LibraryTotals
    let defaults: UserDefaults
    let cookieStore: CookieStore
    let makeEngine: @MainActor () -> Engine

    init(directory: URL = URL.applicationSupportDirectory.appendingPathComponent("Else"),
         defaults: UserDefaults = .standard, cookieStore: CookieStore = .shared,
         makeEngine: (@MainActor () -> Engine)? = nil) {
        self.defaults = defaults
        let totals = LibraryTotals(defaults)
        libraryTotals = totals
        bookmarks = SavedPages("Bookmarks", directory: directory)
        history = SavedPages("History", directory: directory)
        sessions = BrowserSessions(directory: directory.appendingPathComponent("Sessions"), defaults: defaults)
        self.cookieStore = cookieStore
        self.makeEngine = makeEngine ?? { Application.defaultEngine(cookieStore, totals: totals) }
        feeds = FeedReader(directory: directory, defaults: defaults, makeEngine: self.makeEngine)
        super.init()
        feeds.app = self
        sessions.app = self
    }

    private static func defaultEngine(_ store: CookieStore?, totals: LibraryTotals? = nil) -> Engine {
        #if DEMO
            DemoEngine()
        #else
            ProcessEngine(cookieStore: store, libraryTotals: totals)
        #endif
    }
    private var launchEngine: Engine?

    // While AppKit builds the first window, the engine can already start
    // its services and check the renderer. Restored tabs start on selection.
    func prepareLaunch() {
        if let previous = sessions.previous, previous.state != .clean || sessions.automatic { return }
        let engine = makeEngine()
        (engine as? ProcessEngine)?.prepare()
        launchEngine = engine
    }

    var startup: TimeInterval?
    static let tabsChanged = Notification.Name("ElseTabsChanged")

    func updateTabLists() {
        NotificationCenter.default.post(name: Self.tabsChanged, object: self)
    }

    var browsers: [Browser] = [] {
        didSet { updateTabLists() }
    }
    var privateJavaScript: [String: Bool] = [:]
    var privateScriptDefault: Bool?
    var privateZoom: [String: Int] = [:]
    var commands: [NSMenuItem] = []

    private lazy var pressure = DispatchSource.makeMemoryPressureSource(eventMask: [.warning, .critical], queue: .main)

    private lazy var idleCheck = DispatchSource.makeTimerSource(queue: .main)

    // The supervisor has already evicted shared displays and parked layouts
    // before reporting these charges. Only the host knows which tabs are hidden.
    var layoutBudget = 0

    func enforceLayoutBudget() {
        guard layoutBudget > 0 else { return }
        let loaded = browsers.filter { !$0.motion.closed && $0.deferredTab == nil && $0.layoutBytes > 0 }
        var remaining = layoutBudget
        for tab in loaded {
            remaining -= tab.layoutBytes
        }
        guard remaining < 0 else { return }
        let candidates = loaded.filter {
            $0.inactive && !$0.window.isKeyWindow && $0.canDiscardLayout
        }.sorted { $0.inactiveSince < $1.inactiveSince }
        for tab in candidates {
            remaining += tab.layoutBytes
            tab.unload(keepingHistory: true)
            if remaining >= 0 { break }
        }
        if !candidates.isEmpty { updateTabLists() }
    }

    // Normal housekeeping keeps ten pages warm. Under pressure, reclaim
    // the oldest pages first even when they were used in the last hour.
    func unloadTabs(pressure level: DispatchSource.MemoryPressureEvent = .normal,
                    now: ContinuousClock.Instant = .now) {
        let loaded = browsers.filter { $0.deferredTab == nil && !$0.motion.closed }
        let normal = !level.contains(.critical) && !level.contains(.warning)
        let limit = normal ? loaded.count - 10 : (level.contains(.critical) ? loaded.count : 3)
        guard limit > 0 else { return }
        let candidates = loaded.filter {
            $0.inactive && !$0.window.isKeyWindow && (!normal || $0.inactiveSince.duration(to: now) >= .seconds(3600))
        }.sorted { $0.inactiveSince < $1.inactiveSince }
        for tab in candidates.prefix(limit) {
            tab.unload(keepingHistory: tab.canDiscardLayout)
        }
        if !candidates.isEmpty { updateTabLists() }
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        if Bundle.main.bundleIdentifier != nil {
            UNUserNotificationCenter.current().delegate = self
        }
        pressure.setEventHandler { [weak self] in
            MainActor.assumeIsolated {
                guard let self else { return }
                for tab in self.browsers {
                    if (tab.engine as? ProcessEngine)?.trimSharedLayouts() == true { break }
                }
                self.unloadTabs(pressure: self.pressure.data)
                for tab in self.browsers where tab.deferredTab == nil {
                    tab.trimTiles()
                    tab.engine.trim()
                }
            }
        }
        pressure.resume()
        idleCheck.schedule(deadline: .now() + .seconds(300), repeating: .seconds(300), leeway: .seconds(30))
        idleCheck.setEventHandler { [weak self] in
            MainActor.assumeIsolated {
                self?.unloadTabs()
                self?.feeds.refreshIfDue()
            }
        }
        idleCheck.resume()
        feeds.refreshIfDue()
        installMenus()
        NSWindow.allowsAutomaticWindowTabbing = false
        if !sessions.launch() { newWindow(self) }
    }

    func makeBrowser(isPrivate: Bool = false) -> Browser {
        // A private helper never receives the shared archive, even on restart.
        let engine = isPrivate ? Application.defaultEngine(nil) : (launchEngine ?? makeEngine())
        if !isPrivate { launchEngine = nil }
        let browser = Browser(engine: engine, isPrivate: isPrivate)
        browser.owner = self
        browsers.append(browser)
        browser.observeTabs()
        return browser
    }

    private func makeNewTab(isPrivate: Bool = false) -> Browser {
        let hasOpenTab = !browsers.isEmpty
        let tab = makeBrowser(isPrivate: isPrivate)
        if hasOpenTab { tab.address.stringValue = "else:favourites" }
        return tab
    }

    @objc func newWindow(_ sender: Any) { makeNewTab().show(tabOf: nil) }
    @objc func newPrivateWindow(_ sender: Any) { makeNewTab(isPrivate: true).show(tabOf: nil) }

    @objc func newTab(_ sender: Any) {
        let parent = (sender as? Browser) ?? currentBrowser ?? browsers.first
        let tab = makeNewTab(isPrivate: parent?.isPrivate ?? false)
        tab.show(tabOf: parent?.window)
        tab.focus(sender)
    }

    @objc func showAbout(_ sender: Any) { openBuiltInPage("else:about") }

    @objc func showPrivacyPolicy() { openBuiltInPage("else:privacy") }

    func openBuiltInPage(_ address: String) {
        let parent = currentBrowser ?? browsers.first
        let tab = makeBrowser(isPrivate: parent?.isPrivate ?? false)
        tab.address.stringValue = address
        tab.show(tabOf: parent?.window)
    }

    @objc func showPreferences(_ sender: Any) {
        openSettings(from: (sender as? Browser) ?? currentBrowser ?? browsers.first, cookies: false)
    }

    func openSettings(from parent: Browser?, cookies: Bool) {
        let tab = makeBrowser(isPrivate: parent?.isPrivate ?? false)
        if cookies { tab.loadCookieList(self) }
        tab.address.stringValue = "else:settings"
        tab.show(tabOf: parent?.window)
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { true }
    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        sessions.finish()
        return .terminateNow
    }

    func applicationWillTerminate(_ notification: Notification) {
        sessions.finish()
        feeds.close()
        for browser in browsers { browser.engine.close() }
    }
}
