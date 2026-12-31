import AppKit

struct DomainActivity: Equatable {
    let host: String
    var contacted = 0
    var blocked = 0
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
        let list = NetworkDomains(domains, filter: filter)
        showPanel(title, body: list)
        window.contentView?.layoutSubtreeIfNeeded()
        list.search.selectText(self)
    }
}

final class NetworkDomains: NSStackView, NSTableViewDelegate, NSTableViewDataSource, NSSearchFieldDelegate {
    private let domains: [DomainActivity]
    private(set) var rows: [DomainActivity] = []
    let search = NSSearchField()
    private let table = NSTableView()
    private let summary = NSTextField(labelWithString: "")

    init(_ domains: [DomainActivity], filter: String) {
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

        for title in ["Domain", "Contacted", "Blocked", "Cookie writes blocked"] {
            let column = NSTableColumn(identifier: .init(title))
            column.title = title
            column.width = title == "Domain" ? 214 : title == "Cookie writes blocked" ? 150 : 78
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
        let width = widthAnchor.constraint(equalToConstant: 520)
        width.priority = .defaultHigh
        let height = scroll.heightAnchor.constraint(equalToConstant: 32 + CGFloat(min(10, domains.count)) * 27)
        height.priority = .defaultLow
        NSLayoutConstraint.activate([width, height])
        refresh()
    }

    required init?(coder: NSCoder) { fatalError() }

    func controlTextDidChange(_ notification: Notification) { refresh() }

    private func refresh() {
        let filter = search.stringValue.trimmingCharacters(in: .whitespaces)
        rows = filter.isEmpty ? domains : domains.filter { $0.host.localizedStandardContains(filter) }
        table.reloadData()
        let contacted = rows.count { $0.contacted > 0 }
        let blocked = rows.count { $0.blocked > 0 }
        summary.stringValue = rows.isEmpty ? "No matching domains" :
            "Domains contacted  \(contacted)   ·   Domains blocked  \(blocked)"
    }

    func numberOfRows(in tableView: NSTableView) -> Int { rows.count }

    func tableView(_ tableView: NSTableView, viewFor tableColumn: NSTableColumn?, row: Int) -> NSView? {
        let item = rows[row]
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
