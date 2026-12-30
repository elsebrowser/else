import AppKit

@MainActor
final class BrowserSessions {
    weak var app: Application?
    private let defaults: UserDefaults
    let store: SessionStore
    var enabled: Bool { defaults.bool(forKey: "SaveWindows") }
    var automatic: Bool { enabled && defaults.bool(forKey: "RestoreWindows") }
    private weak var active: Browser?
    private var pending: Task<Void, Never>?
    private var awaiting = Set<ObjectIdentifier>()
    private var protected = true
    private var clearedGenerations: [ObjectIdentifier: Int] = [:]
    private(set) var finished = false
    private(set) var assembling = false
    private(set) var reopened = false

    init(directory: URL, defaults: UserDefaults) {
        self.defaults = defaults
        store = SessionStore(directory: directory)
        store.onError = { [weak self] in self?.report($0) }
    }

    private func report(_ error: Error) {
        let text = "Couldn’t save session · \(error.localizedDescription)"
        (app?.currentBrowser ?? app?.browsers.first)?.status.stringValue = text
    }

    func setEnabled(_ value: Bool) throws {
        if value {
            if let error = store.readError { throw error }
            defaults.set(true, forKey: "SaveWindows")
            protected = false
            changed()
        } else {
            try forget()
            defaults.set(false, forKey: "RestoreWindows")
            defaults.set(false, forKey: "SaveWindows")
        }
    }

    func setAutomatic(_ value: Bool) {
        defaults.set(value && enabled, forKey: "RestoreWindows")
    }

    func forget() throws {
        pending?.cancel()
        protected = true
        awaiting.removeAll()
        for browser in app?.browsers ?? [] { clearedGenerations[ObjectIdentifier(browser)] = browser.serial }
        try store.clear()
    }

    func focused(_ browser: Browser) {
        guard !browser.isPrivate else { return }
        active = browser
        changed()
    }

    func committed(_ browser: Browser) {
        guard !browser.isPrivate else { return }
        // Bundled pages and skipped addresses must not displace a recoverable session.
        if let address = browser.sessionTab.address, !isBundledPage(address),
            browser.generation > (clearedGenerations[ObjectIdentifier(browser)] ?? -1) {
            protected = false
            clearedGenerations.removeAll()
        }
        settled(browser)
    }

    func settled(_ browser: Browser) {
        awaiting.remove(ObjectIdentifier(browser))
        changed()
    }

    func closing(_ browser: Browser) {
        clearedGenerations[ObjectIdentifier(browser)] = nil
        if app?.browsers.count == 1 { finish() }
        else if !browser.isPrivate, app?.browsers.allSatisfy({ $0 === browser || $0.isPrivate }) == true {
            // Preserve the last regular window when private windows outlive it.
            save(clean: true)
        }
        else { settled(browser) }
    }

    func changed() {
        guard enabled, !protected, !finished, !assembling, awaiting.isEmpty, store.readError == nil else { return }
        pending?.cancel()
        pending = Task { [weak self] in
            do { try await Task.sleep(for: .milliseconds(450)) } catch { return }
            self?.save(clean: false)
        }
    }

    func finish() {
        guard !finished else { return }
        finished = true
        pending?.cancel()
        save(clean: true)
    }

    private func save(clean: Bool) {
        guard enabled, !protected, !assembling, (clean || awaiting.isEmpty),
              store.readError == nil, var snapshot = capture() else { return }
        snapshot.state = clean ? .clean : .running
        do { try store.write(snapshot, wait: clean) } catch { report(error) }
    }

    func capture() -> SessionSnapshot? {
        guard let app, !app.browsers.isEmpty else { return nil }
        var byWindow = Dictionary(uniqueKeysWithValues: app.browsers.filter { !$0.isPrivate }.map { ($0.window, $0) })
        var windows: [SessionWindow] = []
        var current = 0
        for browser in app.browsers where byWindow[browser.window] != nil {
            let group = browser.window.tabGroup
            let order = group?.windows ?? []
            let members = order.contains(browser.window) ? order : [browser.window]
            let tabs = members.compactMap { byWindow.removeValue(forKey: $0) }
            let selected = tabs.firstIndex { $0.window === group?.selectedWindow } ?? 0
            if tabs.contains(where: { $0 === active }) { current = windows.count }
            windows.append(SessionWindow(frame: tabs[selected].window.frame, selected: selected,
                tabs: tabs.map(\.sessionTab)))
        }
        guard !windows.isEmpty else { return nil }
        return SessionSnapshot(active: current, windows: windows)
    }

    var previous: SessionSnapshot? { enabled && !reopened ? store.previous : nil }

    func launch(present: Bool = true) -> Bool {
        guard let snapshot = previous else { return false }
        if snapshot.state == .clean {
            guard automatic else { return false }
        } else {
            let alert = NSAlert()
            alert.messageText = snapshot.state == .restoring
                ? "Else Browser quit while reopening windows. Start fresh?"
                : "Else Browser quit unexpectedly. Reopen your windows?"
            alert.informativeText = "Saved session · \(snapshot.summary). Reopening selected pages contacts their sites. You can also reopen these windows later from History."
            alert.addButton(withTitle: "Start Fresh")
            alert.addButton(withTitle: "Reopen Windows")
            guard alert.runModal() == .alertSecondButtonReturn else {
                // A clean start must not retry a failing session on every launch.
                setAutomatic(false)
                var saved = snapshot
                saved.state = .clean
                do { try store.write(saved, wait: true) } catch { report(error) }
                return false
            }
        }
        return reopen(present: present)
    }

    @discardableResult
    func reopen(present: Bool = true) -> Bool {
        guard let app, var snapshot = previous else { return false }
        snapshot.state = .restoring
        pending?.cancel()
        do { try store.write(snapshot, wait: true) }
        catch { report(error); return false }
        // Keep the recovery snapshot intact until the initially visible pages settle.
        reopened = true
        protected = false
        assembling = true
        let welcome = app.browsers.count == 1 && !app.browsers[0].isPrivate && app.browsers[0].serial == 1 && app.browsers[0].currentURL == "about:welcome"
            && app.browsers[0].address.stringValue == "about:welcome" ? app.browsers[0] : nil
        var selected: [Browser] = []
        let screens = NSScreen.screens.map(\.visibleFrame)
        for group in snapshot.windows {
            let frame = group.fitted(to: screens)
            var tabs: [Browser] = []
            for saved in group.tabs {
                let tab = app.makeBrowser()
                tab.prepareSessionTab(saved)
                tab.window.setFrame(frame, display: false)
                if let last = tabs.last { last.window.addTabbedWindow(tab.window, ordered: .above) }
                tabs.append(tab)
            }
            let tab = tabs[group.selected]
            tab.window.tabGroup?.selectedWindow = tab.window
            if present { tab.window.orderFront(nil) }
            selected.append(tab)
            awaiting.insert(ObjectIdentifier(tab))
        }
        active = selected[snapshot.active]
        if present { active?.window.makeKeyAndOrderFront(nil) }
        welcome?.window.close()
        assembling = false
        for tab in selected { tab.activateSessionTab() }
        changed()
        return true
    }
}

extension Application {
    func addSessionItems(to menu: NSMenu) {
        let previous = sessions.previous
        let title = previous.map { "Reopen Previous Windows (\($0.summary))" } ?? "Reopen Previous Windows"
        let reopen = menu.addItem(withTitle: title, action: #selector(reopenWindows), keyEquivalent: "")
        reopen.target = self
        reopen.isEnabled = previous != nil
        let save = menu.addItem(withTitle: "Save Window Sessions", action: #selector(toggleSaving), keyEquivalent: "")
        save.target = self
        save.state = sessions.enabled ? .on : .off
        let launch = menu.addItem(withTitle: "Restore on Launch", action: #selector(toggleRestore), keyEquivalent: "")
        launch.target = self
        launch.state = sessions.automatic ? .on : .off
        launch.isEnabled = sessions.enabled
        if sessions.store.readError != nil {
            menu.addItem(withTitle: "Couldn’t read saved session", action: nil, keyEquivalent: "").isEnabled = false
        }
        let forget = menu.addItem(withTitle: "Forget Saved Session…", action: #selector(forgetSession), keyEquivalent: "")
        forget.target = self
        forget.isEnabled = sessions.enabled || sessions.store.hasFile
        menu.addItem(.separator())
    }

    @objc private func reopenWindows(_ sender: Any) { sessions.reopen() }

    @objc func toggleRestore(_ sender: Any) {
        defer { refreshSettings() }
        sessions.setAutomatic(!sessions.automatic)
    }

    @objc func toggleSaving(_ sender: Any) {
        defer { refreshSettings() }
        let enable = !sessions.enabled
        let alert = NSAlert()
        alert.messageText = enable ? "Save your window sessions?" : "Stop saving window sessions?"
        alert.informativeText = enable
            ? "Else Browser will save eligible page addresses, tabs, zoom and reading positions on this Mac. Full addresses, including queries and fragments, can contain search terms or access tokens. Reopening selected pages contacts those sites. Other tabs load when selected. Private tabs and form results are excluded."
            : "This deletes the saved session and turns off Restore on Launch. Open windows stay open."
        alert.addButton(withTitle: "Cancel")
        alert.addButton(withTitle: enable ? "Save Sessions" : "Stop Saving")
        guard alert.runModal() == .alertSecondButtonReturn else { return }
        do { try sessions.setEnabled(enable) } catch { NSAlert(error: error).runModal() }
    }

    @objc func forgetSession(_ sender: Any) {
        defer { refreshSettings() }
        let alert = NSAlert()
        alert.messageText = "Forget the saved session?"
        alert.informativeText = "This removes saved windows and crash recovery data. Open windows stay open. Saving resumes after a new eligible page loads."
        alert.addButton(withTitle: "Cancel")
        alert.addButton(withTitle: "Forget Session")
        guard alert.runModal() == .alertSecondButtonReturn else { return }
        do { try sessions.forget() } catch { NSAlert(error: error).runModal() }
    }
}
