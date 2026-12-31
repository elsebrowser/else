import AppKit

extension Application {
    var settings: Request.Settings {
        Request.Settings(saveSessions: sessions.enabled, restore: sessions.automatic,
                         canForget: sessions.enabled || sessions.store.hasFile,
                         rememberHistory: rememberHistory, canClearHistory: !history.entries.isEmpty,
                         feedRefresh: feeds.schedule.rawValue, userAgent: userAgentOverride, challengeHosts: challengeHosts, denyRules: denyRules, traceAPIs: traceAPIs)
    }

    func refreshSettings() {
        for browser in browsers {
            browser.refreshSettings()
            browser.updateAddressBar()
            (browser.commandPanel?.body as? NetworkDomains)?.refresh()
        }
    }
}

extension Browser {
    var pageSettings: Request.Settings? {
        guard let owner else { return nil }
        var settings = owner.settings
        settings.section = cookieList == nil ? elsePages.settingsSection : "cookies"
        if settings.section == "reading" { styleEditor.populate(&settings, from: owner) }
        settings.javaScriptLocked = Application.javaScriptLocked
        if settings.section == "security" {
            settings.privateScripts = isPrivate
            settings.javaScriptSites = isPrivate ? owner.privateJavaScript : owner.savedJavaScript
            if !isPrivate { settings.libraryStats = owner.libraryTotals.snapshot }
        }
        settings.cookies = cookieList?.page(allowed: owner.allowCookies)
        return settings
    }

    func loadCookieList(_ app: Application) {
        cookieList = CookieList()
        cookieList?.load(app, in: self)
    }

    func filterCookies(_ query: String) {
        guard displayed == generation, displayedURL == "else:settings", let cookieList else { return }
        cookieList.filter(query)
        navigate("reload")
    }

    func refreshSettings() {
        guard displayed == generation, displayedURL == "else:settings", let owner,
              elsePages.displayedSettings != pageSettings || displayedCookieOptOut != owner.cookieOptOut || displayedTrustedFontsOnly != owner.trustedFontsOnly
                || displayedJavaScriptDisabled == scriptDefault
                || displayedScriptRestrictions != owner.scriptRestrictions
                || displayedBlockingDisabled != owner.disableDomainBlocking
                || displayedCrossSiteBlockingDisabled != owner.disableCrossSiteBlocking else { return }
        navigate("reload", restore: sessionTab)
    }

    func chooseFeedRefresh(_ index: Int) {
        guard displayed == generation, displayedURL == "else:settings", let owner,
              let choice = FeedRefresh(rawValue: index) else { return }
        elsePages.displayedSettings?.feedRefresh = index
        owner.feeds.schedule = choice
    }

    func applyUserAgent(_ input: NSTextField, reset: Bool) {
        guard displayed == generation, displayedURL == "else:settings", let owner else { return }
        let value = reset ? "" : input.stringValue.trimmingCharacters(in: .whitespaces)
        guard value.utf8.count <= 1024, value.utf8.allSatisfy({ (32...126).contains($0) }) else {
            status.stringValue = "Use up to 1,024 printable ASCII characters."
            return
        }
        input.stringValue = value
        owner.userAgentOverride = value.isEmpty ? nil : value
        elsePages.displayedSettings?.userAgent = owner.userAgentOverride
        owner.refreshSettings()
        status.stringValue = value.isEmpty ? "Using Else’s default User-Agent" : "User-Agent saved. Reload the page."
    }

    static func rules(_ text: String, paths: Bool) -> [String]? {
        var result: [String] = []
        var seen = Set<String>()
        for line in text.split(whereSeparator: { $0.isNewline }) {
            let rule = line.trimmingCharacters(in: .whitespaces)
            if rule.isEmpty { continue }
            let exception = paths && rule.hasPrefix("@@")
            let entry = rule.dropFirst(exception ? 2 : 0)
            let path = entry.drop(while: { $0 != "/" })
            let host = entry.dropLast(path.count).lowercased()
            let labels = host.split(separator: ".", omittingEmptySubsequences: false)
            guard host.utf8.count <= 253, labels.count > 1,
                  labels.allSatisfy({ label in
                      (1...63).contains(label.utf8.count) && label.first != "-" && label.last != "-" &&
                      label.allSatisfy { $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "-") }
                  }), path.isEmpty || (paths && !exception && !path.contains(where: { $0.isWhitespace || "?#[]\\".contains($0) }))
            else { return nil }
            let normalized = (exception ? "@@" : "") + host + path
            if seen.insert(normalized).inserted { result.append(normalized) }
        }
        return result
    }

    func applyRules(deny: NSTextView, allow: NSTextView, reset: Bool) {
        guard displayed == generation, displayedURL == "else:settings", let owner else { return }
        if reset {
            owner.denyRules = nil
            owner.challengeHosts = nil
            navigate("reload", restore: sessionTab)
            owner.refreshSettings()
            return
        }
        guard let denied = Self.rules(deny.string, paths: true) else {
            status.stringValue = "Use one host or host/path per line in the deny list."
            return
        }
        guard let hosts = Self.rules(allow.string, paths: false) else {
            status.stringValue = "Use one exact host per line in the allow list, without schemes, ports or paths."
            return
        }
        deny.string = denied.joined(separator: "\n")
        allow.string = hosts.joined(separator: "\n")
        owner.denyRules = denied
        owner.challengeHosts = hosts
        elsePages.displayedSettings?.denyRules = denied
        elsePages.displayedSettings?.challengeHosts = hosts
        owner.refreshSettings()
        status.stringValue = "Both lists saved. Reload the page."
    }

    func applySetting(_ name: String, button: NSButton) {
        // Only the current, committed local document may issue these actions.
        guard displayed == generation, displayedURL == "else:settings", let owner else { return }
        let enabled = button.state == .on
        switch name {
        case "saveSessions":
            if enabled != owner.sessions.enabled { owner.toggleSaving(button) }
            button.state = owner.sessions.enabled ? .on : .off
        // AppKit has already changed these checkboxes. No other controls
        // depend on them, so the current tab can keep its rendered page.
        case "restore":
            elsePages.displayedSettings?.restore = enabled
            if enabled != owner.sessions.automatic { owner.toggleRestore(button) }
        case "rememberHistory":
            elsePages.displayedSettings?.rememberHistory = enabled
            if enabled != owner.rememberHistory { owner.toggleHistory(button) }
        case "traceAPIs":
            elsePages.displayedSettings?.traceAPIs = enabled
            owner.traceAPIs = enabled
            owner.refreshSettings()
        case "allowJavaScript":
            guard !Application.javaScriptLocked else { button.state = .off; return }
            if isPrivate {
                owner.privateScriptDefault = enabled == owner.allowJavaScript ? nil : enabled
            } else {
                owner.defaults.set(!enabled, forKey: "DisableJavaScript")
            }
            displayedJavaScriptDisabled = !scriptDefault
            owner.refreshSettings()
        case let name where name == "clearScriptSites" || name.hasPrefix("removeScriptSite-"):
            guard !Application.javaScriptLocked, let sites = elsePages.displayedSettings?.javaScriptSites else { return }
            for host in sites.keys where name == "clearScriptSites" || name == "removeScriptSite-" + host {
                if isPrivate { owner.privateJavaScript[host] = nil }
                else { owner[domain: host].javaScript = nil }
            }
            owner.refreshSettings()
        case "blockInlineHandlers", "blockDynamicCode":
            if name == "blockInlineHandlers" {
                owner.scriptRestrictions.inlineHandlers = enabled
            } else {
                owner.scriptRestrictions.dynamicCode = enabled
            }
            displayedScriptRestrictions = owner.scriptRestrictions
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
        case "general", "reading", "security", "cookies", "developer":
            guard name != elsePages.displayedSettings?.section else { return }
            elsePages.settingsSection = name
            if name == "cookies" { loadCookieList(owner) } else { cookieList = nil }
            navigate("reload")
        case "cookieOptOut":
            displayedCookieOptOut = enabled
            owner.cookieOptOut = enabled
            owner.refreshSettings()
            if !enabled {
                for tab in owner.browsers where tab.displayed == tab.generation && tab.cookieOutcome == "hidden" {
                    tab.render(force: true)
                }
            }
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

extension Browser {
    func activateSetting(_ f: FormControl, sender: NSControl, forms: FormViews) {
        func editor(_ name: String) -> NSTextView? {
            guard let scroll = forms.view(named: name) as? NSScrollView else { return nil }
            return scroll.documentView as? NSTextView
        }
        if f.name.hasPrefix("style") {
            guard let css = editor("styleCSS") else { return }
            let address = forms.view(named: "styleAddress") as? NSTextField
            let saved = forms.view(named: "savedStyles") as? NSPopUpButton
            editStyles(f.name, css: css, address: address, selected: saved?.titleOfSelectedItem)
        } else if ["userAgent", "applyAgent", "resetAgent"].contains(f.name) {
            guard let input = forms.view(named: "userAgent") as? NSTextField else { return }
            applyUserAgent(input, reset: f.name == "resetAgent")
        } else if f.name == "applyRules" || f.name == "resetRules" {
            guard let deny = editor("denyRules"), let allow = editor("challengeHosts") else { return }
            applyRules(deny: deny, allow: allow, reset: f.name == "resetRules")
        } else if f.name == "cookieQuery" || f.name == "filterCookies" {
            guard let input = forms.view(named: "cookieQuery") as? NSTextField else { return }
            filterCookies(input.stringValue)
        } else if let button = sender as? NSButton {
            applySetting(f.name, button: button)
        }
    }
}
