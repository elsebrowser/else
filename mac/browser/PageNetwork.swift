import AppKit

struct DomainActivity: Equatable {
    let host: String
    var contacted = 0
    var blocked = 0
    var filteredByPattern = false
    var cookieWrites = 0
    var thirdParty = 0

    static func summarise(_ exchanges: [Exchange]) -> [DomainActivity] {
        var domains = [String: DomainActivity]()
        for item in exchanges {
            let blocked = item.blockedBy?.isEmpty == false
            // An HTTP error confirms contact. A failure before a response does not.
            guard blocked || (item.status > 0 && item.fromCache != true),
                  let url = URL(string: item.url), url.scheme == "http" || url.scheme == "https",
                  var host = url.host?.lowercased() else { continue }
            if host.hasSuffix(".") { host.removeLast() }
            guard !host.isEmpty else { continue }
            if blocked {
                domains[host, default: DomainActivity(host: host)].blocked += 1
                // Plain host rules (including parents) are evaluated against
                // the live list below. Remember separate path or EasyList hits.
                if let rule = item.blockedBy, host != rule, !host.hasSuffix("." + rule) {
                    domains[host]?.filteredByPattern = true
                }
            } else {
                var itemDomain = domains[host] ?? DomainActivity(host: host)
                itemDomain.contacted += 1
                itemDomain.cookieWrites += item.cookiesBlocked ?? 0
                if item.cookieRejection == "cross-origin resource" {
                    itemDomain.thirdParty += item.cookiesBlocked ?? 0
                }
                domains[host] = itemDomain
            }
        }
        return domains.values.sorted { $0.host < $1.host }
    }
}

extension Browser {
    func showNetwork(_ filter: String) {
        if latest != nil && (displayed != generation || resourcesPending) {
            showDomains(loadingExchanges, filter: filter, pending: true)
            return
        }
        guard deferredTab == nil, displayed >= 0 || displayedError != nil else {
            showResult("Page network", "No network activity available.")
            return
        }
        showResult("Page network", "Reading recorded requests…")
        let request = Request(generation: generation, type: "network", url: "", width: 0, scale: 1)
        Task { [weak self, weak panel = commandPanel, engine] in
            let result = try? await engine.load(request)
            guard let self, let panel, panel.superview != nil, commandPanel === panel,
                  generation == request.generation else { return }
            guard case .network(let exchanges) = result else {
                showResult("Page network", "Couldn’t read recorded requests.")
                return
            }
            showDomains(exchanges, filter: filter, pending: false)
        }
    }

    private func showDomains(_ exchanges: [Exchange], filter: String, pending: Bool) {
        let title = pending ? "Page network · So far" : "Page network"
        let domains = DomainActivity.summarise(exchanges)
        guard !domains.isEmpty else {
            showResult(title, "No contacted or blocked domains recorded.")
            return
        }
        let list = NetworkDomains(domains, filter: filter, browser: self)
        // nil selects the bundled rules. Never replace those with a single entry
        // when editing the list for the first time.
        if let owner, owner.defaultDenyRules == nil {
            Task { [weak list, engine] in
                let request = Request(type: "defaultDenyRules", url: "", width: 0, scale: 1)
                guard case .text(let text) = try? await engine.load(request),
                      let rules = Browser.rules(text, paths: true), !rules.isEmpty else {
                    list?.rulesUnavailable()
                    return
                }
                owner.defaultDenyRules = rules
                list?.refresh()
            }
        }
        showPanel(title, body: list)
        window.contentView?.layoutSubtreeIfNeeded()
        list.search.selectText(self)
    }
}

final class NetworkDomains: NSStackView, NSTableViewDelegate, NSTableViewDataSource, NSSearchFieldDelegate {
    private let domains: [DomainActivity]
    private(set) var rows: [DomainActivity] = []
    let search = NSSearchField()
    let table = NSTableView()
    private weak var browser: Browser?
    private let notice = NSTextField(wrappingLabelWithString: "")
    private let reload = NSButton(title: "Reload", target: nil, action: nil)
    private let summary = NSTextField(labelWithString: "")

    init(_ domains: [DomainActivity], filter: String, browser: Browser) {
        self.browser = browser
        self.domains = domains
        super.init(frame: .zero)
        orientation = .vertical
        alignment = .width
        spacing = 8
        search.placeholderString = "Filter domains"
        search.setAccessibilityLabel(search.placeholderString)
        search.stringValue = filter
        search.delegate = self
        addArrangedSubview(search)

        for title in ["Domain", "Rule", "Contacted", "Blocked", "Cookie writes blocked"] {
            let column = NSTableColumn(identifier: .init(title))
            column.title = title
            column.width = title == "Domain" ? 220 : title == "Cookie writes blocked" ? 150 : 84
            column.minWidth = title == "Domain" ? 120 : column.width
            column.resizingMask = title == "Domain" ? .autoresizingMask : []
            table.addTableColumn(column)
        }
        table.columnAutoresizingStyle = .firstColumnOnlyAutoresizingStyle
        table.rowHeight = 25
        table.delegate = self
        table.dataSource = self
        table.usesAlternatingRowBackgroundColors = true
        let scroll = NSScrollView()
        scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = true
        scroll.documentView = table
        addArrangedSubview(scroll)
        summary.font = .browserText(12)
        summary.textColor = .secondaryLabelColor
        addArrangedSubview(summary)
        let total = domains.reduce(0) { $0 + $1.cookieWrites }
        let thirdParty = domains.reduce(0) { $0 + $1.thirdParty }
        let cookies = NSTextField(wrappingLabelWithString:
            "Page · HTTP cookie writes blocked  \(total)   ·   Third-party  \(thirdParty)   ·   Other  \(total - thirdParty)")
        cookies.font = .browserText(12)
        addArrangedSubview(cookies)
        notice.font = .browserText(12)
        reload.target = self
        reload.action = #selector(reloadPage)
        reload.controlSize = .small
        reload.isHidden = true
        addArrangedSubview(NSStackView(views: [notice, reload]))
        let width = widthAnchor.constraint(equalToConstant: 680)
        width.priority = .defaultHigh
        let height = scroll.heightAnchor.constraint(equalToConstant: 32 + CGFloat(min(10, domains.count)) * 27)
        height.priority = .defaultLow
        NSLayoutConstraint.activate([width, height])
        refresh()
    }

    required init?(coder: NSCoder) { fatalError() }

    func controlTextDidChange(_ notification: Notification) { refresh() }

    func rulesUnavailable() {
        notice.stringValue = "Couldn’t load domain rules. Reopen !network to try again."
    }

    @objc private func reloadPage() {
        guard let browser, browser.commandPanel?.body === self, !browser.loading,
              browser.displayed == browser.generation else { return }
        browser.commandPanel?.dismiss()
        browser.reload(self)
    }

    func refresh() {
        if let app = browser?.owner {
            if app.disableDomainBlocking {
                notice.stringValue = "Domain blocking is off. Enable it in Settings → Security."
                reload.isHidden = true
            } else if app.defaultDenyRules == nil {
                notice.stringValue = "Reading domain rules…"
            } else {
                notice.stringValue = "Rules apply to all sites, including private tabs, on the next load."
            }
        }
        let filter = search.stringValue.trimmingCharacters(in: .whitespaces)
        rows = filter.isEmpty ? domains : domains.filter { $0.host.localizedStandardContains(filter) }
        table.reloadData()
        let contacted = rows.count { $0.contacted > 0 }
        let blocked = rows.count { $0.blocked > 0 }
        summary.stringValue = rows.isEmpty ? "No matching domains" :
            "Domains contacted  \(contacted)   ·   Domains blocked  \(blocked)"
    }

    // Counts describe the last load. Actions follow the current list so an
    // edit can be reversed immediately, without changing the recorded counts.
    private func blocked(_ item: DomainActivity, rules: [String]) -> Bool {
        if rules.contains("@@" + item.host) { return false }
        return rules.contains { item.host == $0 || item.host.hasSuffix("." + $0) }
            || (item.filteredByPattern && item.contacted == 0)
    }

    @objc private func changeRule(_ sender: NSButton) {
        let index = table.row(for: sender)
        guard rows.indices.contains(index), let browser, browser.commandPanel?.body === self,
              let app = browser.owner, !app.disableDomainBlocking, let defaults = app.defaultDenyRules else { return }
        let item = rows[index]
        var rules = app.denyRules ?? defaults
        let unblock = blocked(item, rules: rules)
        let host = item.host
        rules.removeAll { $0 == host || $0 == "@@" + host }
        if unblock {
            // Keep broader and path rules intact. Override them and EasyList
            // only for the chosen hostname when removing a rule isn't enough.
            if blocked(item, rules: rules) { rules.append("@@" + host) }
        } else if !rules.contains(where: { host.hasSuffix("." + $0) }) {
            rules.append(host)
        }
        app.denyRules = rules == defaults ? nil : rules
        app.refreshSettings()
        notice.stringValue = "Saved for all sites. Reload and reopen !network to see new counts."
        reload.isHidden = browser.loading || browser.formNavigation || browser.displayed != browser.generation
    }

    func numberOfRows(in tableView: NSTableView) -> Int { rows.count }

    func tableView(_ tableView: NSTableView, viewFor tableColumn: NSTableColumn?, row: Int) -> NSView? {
        let item = rows[row]
        if tableColumn?.identifier.rawValue == "Rule" {
            guard let app = browser?.owner, let defaults = app.defaultDenyRules,
                  Browser.rules(item.host, paths: false) == [item.host] else { return nil }
            let unblock = blocked(item, rules: app.denyRules ?? defaults)
            let button = NSButton(title: unblock ? "Unblock" : "Block", target: self, action: #selector(changeRule(_:)))
            button.controlSize = .small
            button.bezelStyle = .rounded
            button.isEnabled = !app.disableDomainBlocking
            button.setAccessibilityLabel(button.title + " " + item.host)
            button.toolTip = unblock ? "Unblock resources from \(item.host) on all sites"
                : "Block resources from \(item.host) and its subdomains on all sites"
            return button
        }
        let field = NSTextField(labelWithString: item.host)
        field.font = .browserText(13)
        if tableColumn?.identifier.rawValue == "Domain" {
            field.lineBreakMode = .byTruncatingMiddle
            field.toolTip = item.host
        } else {
            let count = switch tableColumn?.identifier.rawValue {
            case "Blocked": item.blocked
            case "Cookie writes blocked": item.cookieWrites
            default: item.contacted
            }
            field.stringValue = count > 0 ? String(count) : "—"
            if count == 0 { field.textColor = .secondaryLabelColor }
        }
        return field
    }
}
