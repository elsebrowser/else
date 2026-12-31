import AppKit

extension Browser {
    var scriptDefault: Bool {
        guard !Application.javaScriptLocked else { return false }
        if isPrivate, let value = owner?.privateScriptDefault { return value }
        return owner?.allowJavaScript ?? true
    }

    var scriptSites: [String: Bool] {
        guard let owner else { return [:] }
        var sites = owner.savedJavaScript
        if isPrivate { sites.merge(owner.privateJavaScript) { _, value in value } }
        return sites
    }

    // Use only the committed address, never text being edited in the address bar.
    var scriptHost: String? {
        guard let scheme = URL(string: displayedURL)?.scheme, scheme == "https" || scheme == "http",
              let host = DomainSettings.domain(for: displayedURL) else { return nil }
        return host.trimmingCharacters(in: CharacterSet(charactersIn: "[]"))
    }

    var canChangeScripts: Bool {
        !Application.javaScriptLocked && displayed == generation && showingHTML &&
            scriptHost != nil && !formNavigation && !resourcesPending && !loading
    }

    @objc func toggleSiteScripts(_ sender: Any) {
        guard canChangeScripts, let host = scriptHost, let owner else { return }
        temporaryScriptHost = nil
        let allow = displayedJavaScriptDisabled
        if isPrivate {
            let inherited = owner[domain: host].javaScript ?? scriptDefault
            owner.privateJavaScript[host] = allow == inherited ? nil : allow
        } else {
            owner[domain: host].javaScript = allow == scriptDefault ? nil : allow
        }
        owner.refreshSettings()
        reload(sender)
    }

    @objc func toggleTemporaryScripts(_ sender: Any) {
        guard canChangeScripts, let host = scriptHost else { return }
        if temporaryScriptHost == host {
            temporaryScriptHost = nil
        } else {
            guard displayedJavaScriptDisabled else { return }
            temporaryScriptHost = host
        }
        reload(sender)
    }

    func updateScriptButton(_ button: NSButton, addressMatches: Bool) {
        button.isHidden = displayed != generation || !showingHTML || scriptHost == nil
        guard !button.isHidden, let host = scriptHost else { return }
        button.isEnabled = canChangeScripts && addressMatches
        let disabled = displayedJavaScriptDisabled
        let title = NSMutableAttributedString(string: "JS", attributes: [
            .font: NSFont.browserText(12), .foregroundColor: NSColor.labelColor,
        ])
        if disabled {
            title.addAttribute(.strikethroughStyle, value: NSUnderlineStyle.single.rawValue, range: NSRange(location: 0, length: 2))
        }
        button.attributedTitle = title
        let saved = owner?[domain: host].javaScript
        let session = isPrivate ? owner?.privateJavaScript[host] : nil
        let source: String
        if Application.javaScriptLocked { source = "Locked off by -no-js" }
        else if temporaryScriptHost == host { source = "Temporary permission in this tab" }
        else if (session ?? saved ?? scriptDefault) == disabled { source = "Reload to apply changed settings" }
        else if session != nil { source = "Private session exception" }
        else if saved != nil { source = "Website exception" }
        else { source = "Default setting" }
        let label = "JavaScript " + (disabled ? "off" : "on") + " for " + host
        button.setAccessibilityLabel(label)
        button.toolTip = label + " · " + source + (button.isEnabled ? " · Toggle with ⌘J" : "")
    }
}
