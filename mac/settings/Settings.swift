import AppKit

extension Application {
    var settings: Request.Settings {
        Request.Settings(saveSessions: sessions.enabled, restore: sessions.automatic,
                         canForget: sessions.enabled || sessions.store.hasFile,
                         rememberHistory: rememberHistory, canClearHistory: !history.entries.isEmpty,
                         userAgent: userAgentOverride, challengeHosts: challengeHosts, denyRules: denyRules, traceAPIs: traceAPIs,
                         readerCSS: readerCSS)
    }

    func refreshSettings() {
        for browser in browsers { browser.refreshSettings() }
    }
}

extension Browser {
    var pageSettings: Request.Settings? {
        guard let owner else { return nil }
        var settings = owner.settings
        if !isPrivate { settings.libraryStats = owner.libraryTotals.snapshot }
        settings.cookies = cookieList?.page(allowed: owner.allowCookies)
        return settings
    }

    func loadCookieList(_ app: Application) {
        cookieList = CookieList()
        cookieList?.load(app, in: self)
    }

    func filterCookies(_ query: String) {
        guard displayed == generation, displayedURL == "about:settings", let cookieList else { return }
        cookieList.filter(query)
        navigate("reload")
    }

    func refreshSettings() {
        guard displayed == generation, displayedURL == "about:settings", let owner,
              displayedSettings != pageSettings || displayedTrustedFontsOnly != owner.trustedFontsOnly
                || displayedBlockingDisabled != owner.disableDomainBlocking
                || displayedCrossSiteBlockingDisabled != owner.disableCrossSiteBlocking else { return }
        navigate("reload", restore: sessionTab)
    }

    func applyUserAgent(_ input: NSTextField, reset: Bool) {
        guard displayed == generation, displayedURL == "about:settings", let owner else { return }
        let value = reset ? "" : input.stringValue.trimmingCharacters(in: .whitespaces)
        guard value.utf8.count <= 1024, value.utf8.allSatisfy({ (32...126).contains($0) }) else {
            status.stringValue = "Use up to 1,024 printable ASCII characters."
            return
        }
        input.stringValue = value
        owner.userAgentOverride = value.isEmpty ? nil : value
        displayedSettings?.userAgent = owner.userAgentOverride
        owner.refreshSettings()
        status.stringValue = value.isEmpty ? "Using Else’s default User-Agent" : "User-Agent saved. Reload the page."
    }

    func applyReaderCSS(_ editor: NSTextView, reset: Bool) {
        guard displayed == generation, displayedURL == "about:settings", let owner else { return }
        // History requests can carry two copies within a 4 MiB message.
        if !reset {
            guard let encoded = try? JSONEncoder().encode(editor.string), encoded.count <= 1 << 20 else {
                status.stringValue = "Stylesheet too large to save. Reduce it to 1 MiB or less when encoded."
                return
            }
        }
        owner.readerCSS = reset ? nil : editor.string
        if reset {
            navigate("reload", restore: sessionTab)
        } else {
            displayedSettings?.readerCSS = editor.string
            status.stringValue = "Stylesheet saved. Reopen the Markdown view to see changes."
        }
        owner.refreshSettings()
    }

    func applyRules(deny: NSTextView, allow: NSTextView, reset: Bool) {
        guard displayed == generation, displayedURL == "about:settings", let owner else { return }
        if reset {
            owner.denyRules = nil
            owner.challengeHosts = nil
            navigate("reload", restore: sessionTab)
            owner.refreshSettings()
            return
        }
        func rules(_ text: String, paths: Bool) -> [String]? {
            var result: [String] = []
            var seen = Set<String>()
            for line in text.split(whereSeparator: { $0.isNewline }) {
                let rule = line.trimmingCharacters(in: .whitespaces)
                if rule.isEmpty { continue }
                let path = rule.drop(while: { $0 != "/" })
                let host = rule.dropLast(path.count).lowercased()
                let labels = host.split(separator: ".", omittingEmptySubsequences: false)
                guard host.utf8.count <= 253, labels.count > 1,
                      labels.allSatisfy({ label in
                          (1...63).contains(label.utf8.count) && label.first != "-" && label.last != "-" &&
                          label.allSatisfy { $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "-") }
                      }), path.isEmpty || (paths && !path.contains(where: { $0.isWhitespace || "?#[]\\".contains($0) }))
                else { return nil }
                let normalized = host + path
                if seen.insert(normalized).inserted { result.append(normalized) }
            }
            return result
        }
        guard let denied = rules(deny.string, paths: true) else {
            status.stringValue = "Use one host or host/path per line in the deny list."
            return
        }
        guard let hosts = rules(allow.string, paths: false) else {
            status.stringValue = "Use one exact host per line in the allow list, without schemes, ports or paths."
            return
        }
        deny.string = denied.joined(separator: "\n")
        allow.string = hosts.joined(separator: "\n")
        owner.denyRules = denied
        owner.challengeHosts = hosts
        displayedSettings?.denyRules = denied
        displayedSettings?.challengeHosts = hosts
        owner.refreshSettings()
        status.stringValue = "Both lists saved. Reload the page."
    }

    func applySetting(_ name: String, button: NSButton) {
        // Only the current, committed local document may issue these actions.
        guard displayed == generation, displayedURL == "about:settings", let owner else { return }
        let enabled = button.state == .on
        switch name {
        case "saveSessions":
            if enabled != owner.sessions.enabled { owner.toggleSaving(button) }
            button.state = owner.sessions.enabled ? .on : .off
        // AppKit has already changed these checkboxes. No other controls
        // depend on them, so the current tab can keep its rendered page.
        case "restore":
            displayedSettings?.restore = enabled
            if enabled != owner.sessions.automatic { owner.toggleRestore(button) }
        case "rememberHistory":
            displayedSettings?.rememberHistory = enabled
            if enabled != owner.rememberHistory { owner.toggleHistory(button) }
        case "traceAPIs":
            displayedSettings?.traceAPIs = enabled
            owner.traceAPIs = enabled
            owner.refreshSettings()
        case "trustedFontsOnly":
            displayedTrustedFontsOnly = enabled
            owner.trustedFontsOnly = enabled
            owner.refreshSettings()
        case "crossSiteBlocking":
            displayedCrossSiteBlockingDisabled = !enabled
            owner.disableCrossSiteBlocking = !enabled
            owner.refreshSettings()
        case "blocking":
            displayedBlockingDisabled = !enabled
            owner.disableDomainBlocking = !enabled
            owner.refreshSettings()
        case "forgetSession": owner.forgetSession(button)
        case "clearHistory": owner.clearHistory(button)
        case "cookies":
            loadCookieList(owner)
            navigate("reload")
        case "general":
            cookieList = nil
            navigate("reload")
        case "allowCookies":
            if enabled != owner.allowCookies { owner.toggleCookies(button) }
        case "clearCookies": owner.clearCookies(button)
        case "resetCookies": filterCookies("")
        case "refreshCookies":
            cookieList?.load(owner, in: self)
            refreshSettings()
        case "previousCookies", "nextCookies":
            cookieList?.move(name == "nextCookies" ? 1 : -1)
            navigate("reload")
        case let action where action.hasPrefix("removeCookie-"):
            cookieList?.remove(String(action.dropFirst("removeCookie-".count)), from: owner, in: self)
        case "clearCache": owner.clearCache(button)
        case "clearData": owner.clearBrowsingData(button)
        default: break
        }
    }
}
