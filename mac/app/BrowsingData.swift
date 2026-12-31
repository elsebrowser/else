import AppKit

extension Application {
    var disableDomainBlocking: Bool {
        get { defaults.bool(forKey: "DisableDomainBlocking") }
        set { defaults.set(newValue, forKey: "DisableDomainBlocking") }
    }

    var disableCrossSiteBlocking: Bool {
        get { defaults.bool(forKey: "DisableCrossSiteBlocking") }
        set { defaults.set(newValue, forKey: "DisableCrossSiteBlocking") }
    }

    static let javaScriptLocked = CommandLine.arguments.contains("-no-js")

    var allowJavaScript: Bool {
        !Self.javaScriptLocked && !defaults.bool(forKey: "DisableJavaScript")
    }

    @objc func toggleJavaScript(_ sender: Any) {
        guard !Self.javaScriptLocked else { return }
        defaults.set(allowJavaScript, forKey: "DisableJavaScript")
        refreshSettings()
        guard let tab = currentBrowser, tab.displayed == tab.generation,
              tab.showingHTML, !tab.formNavigation,
              !tab.loading, !tab.resourcesPending, !tab.displayedURL.hasPrefix("else:") else { return }
        tab.reload(sender)
    }

    var allowCookies: Bool { !defaults.bool(forKey: "DisableCookies") }

    @objc func toggleCookies(_ sender: Any) {
        defaults.set(allowCookies, forKey: "DisableCookies")
        if !allowCookies { clearCookies(sender) } else { refreshSettings() }
    }

    @objc func clearCache(_ sender: Any) {
        clearData("clearCache", label: "HTTP cache")
    }

    @objc func clearCookies(_ sender: Any) {
        clearData("clearCookies", label: "Cookies")
    }

    @objc func clearBrowsingData(_ sender: Any) {
        defer { refreshSettings() }
        let alert = NSAlert()
        alert.messageText = "Clear browsing data in all tabs?"
        alert.informativeText = "This clears website settings, the saved session, crash recovery data, history, Back and Forward lists, saved and in-memory cookies, HTTP cache and JavaScript cache totals. Open windows, favourites and saved feeds will stay."
        alert.addButton(withTitle: "Cancel")
        alert.addButton(withTitle: "Clear Browsing Data")
        guard alert.runModal() == .alertSecondButtonReturn else { return }
        clearDomainSettings()
        do { try sessions.forget() } catch { NSAlert(error: error).runModal() }
        do { try history.clear(); refreshHistory() } catch { NSAlert(error: error).runModal() }
        clearData("clearData", label: "Browsing data")
    }

    func clearData(_ command: String, label: String) {
        if command == "clearData" { libraryTotals.clear() }
        if command != "clearCookies" {
            feeds.close()
            feedsChanged()
        }
        if command == "clearData" || command == "clearCookies" {
            do { try cookieStore.clear() }
            catch { NSAlert(error: error).runModal() }
        }
        if command != "clearCache" {
            for browser in browsers { browser.cookieList?.clear() }
            refreshSettings()
        }
        // Clearing disk fonts also needs a supervisor when all tabs are suspended.
        let active = browsers.filter { $0.engine.processID != nil }
        if active.isEmpty && command != "clearCookies" {
            let engine = makeEngine()
            Task {
                defer { engine.close() }
                do { _ = try await engine.load(Request(type: command, url: "", width: 0, scale: 1)) }
                catch { NSAlert(error: error).runModal() }
            }
        }
        for browser in active {
            Task {
                do {
                    _ = try await browser.engine.load(Request(type: command, url: "", width: 0, scale: 1))
                    if command == "clearData" {
                        browser.button("Back")?.isEnabled = false
                        browser.button("Forward")?.isEnabled = false
                        browser.panel?.pageChanged()
                    }
                    browser.status.stringValue = "\(label) cleared"
                } catch { browser.status.stringValue = error.localizedDescription }
            }
        }
    }

    var rememberHistory: Bool { !defaults.bool(forKey: "DisableHistory") }

    @objc func toggleHistory(_ sender: Any) {
        defer { refreshSettings() }
        defaults.set(rememberHistory, forKey: "DisableHistory")
    }

    func refreshHistory() {
        for tab in browsers where tab.displayedURL == "else:history" { tab.refreshLibrary() }
    }

    @objc func clearHistory(_ sender: Any) {
        defer { refreshSettings() }
        let alert = NSAlert()
        alert.messageText = "Clear saved browsing history?"
        alert.informativeText = "Favourites and the Back and Forward lists of open tabs will stay available."
        alert.addButton(withTitle: "Clear History")
        alert.addButton(withTitle: "Cancel")
        guard alert.runModal() == .alertFirstButtonReturn else { return }
        do { try history.clear(); refreshHistory() }
        catch { currentBrowser?.status.stringValue = "Couldn’t clear history · \(error.localizedDescription)" }
    }
}
