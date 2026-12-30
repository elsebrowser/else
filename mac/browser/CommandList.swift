import AppKit

final class CommandList: NSView, NSTableViewDataSource, NSTableViewDelegate, NSSearchFieldDelegate {
    private weak var browser: Browser?
    struct Row {
        let title: String
        let address: String
        weak var tab: Browser?
        var group = 0
    }

    private let links: [SavedPages.Entry]?
    private let closeTab = NSButton(title: "Close Tab", target: nil, action: nil)
    private let source: Int
    let search = NSSearchField()
    let table = NSTableView()
    private let message = NSTextField(labelWithString: "")
    let open = NSButton(title: "Open", target: nil, action: nil)
    private(set) var rows: [Row] = []
    var selection: Row? {
        rows.indices.contains(table.selectedRow) ? rows[table.selectedRow] : nil
    }

    init(browser: Browser, links: [SavedPages.Entry]? = nil, filter: String = "") {
        self.browser = browser
        self.links = links
        source = browser.generation
        super.init(frame: .zero)
        let tabs = links == nil
        search.placeholderString = tabs ? "Search titles and addresses" : "Filter addresses"
        search.stringValue = filter
        search.delegate = self
        search.setAccessibilityLabel(search.placeholderString)
        let list = NSScrollView()
        list.hasVerticalScroller = true
        list.borderType = .noBorder
        let column = NSTableColumn(identifier: .init("Address"))
        column.width = 400
        table.addTableColumn(column)
        table.headerView = nil
        table.columnAutoresizingStyle = .lastColumnOnlyAutoresizingStyle
        table.rowHeight = tabs ? 46 : 25
        table.delegate = self
        table.dataSource = self
        table.target = self
        if tabs {
            table.action = #selector(clickRow)
            open.title = "Switch"
            closeTab.target = self
            closeTab.action = #selector(closeSelected)
            NotificationCenter.default.addObserver(self, selector: #selector(tabsChanged(_:)), name: Application.tabsChanged, object: browser.owner)
        } else {
            table.doubleAction = #selector(clickRow)
        }
        list.documentView = table

        open.target = self
        open.action = #selector(openSelected)
        message.textColor = .secondaryLabelColor
        message.lineBreakMode = .byTruncatingTail
        let footer = NSStackView(views: [message, NSView(), open])
        if tabs { footer.insertArrangedSubview(closeTab, at: 2) }
        let stack = NSStackView(views: [search, list, footer])
        stack.orientation = .vertical
        stack.alignment = .width
        stack.spacing = 8
        stack.translatesAutoresizingMaskIntoConstraints = false
        addSubview(stack)
        let width = widthAnchor.constraint(equalToConstant: tabs ? 580 : 460)
        width.priority = .defaultHigh
        let linkHeight = CGFloat(max(1, links?.count ?? 0)) * (table.rowHeight + table.intercellSpacing.height)
        let height = list.heightAnchor.constraint(equalToConstant: tabs ? 342 : min(198, linkHeight))
        height.priority = .defaultLow
        NSLayoutConstraint.activate([
            width, height,
            stack.leadingAnchor.constraint(equalTo: leadingAnchor),
            stack.trailingAnchor.constraint(equalTo: trailingAnchor),
            stack.topAnchor.constraint(equalTo: topAnchor),
            stack.bottomAnchor.constraint(equalTo: bottomAnchor),
        ])
        refresh()
    }

    required init?(coder: NSCoder) { fatalError() }

    @objc private func clickRow() {
        if table.clickedRow >= 0 { openSelected() }
    }

    @objc func closeSelected() {
        guard let browser, browser.commandPanel?.body === self, let tab = selection?.tab,
              !tab.motion.closed else { return }
        tab.window.performClose(self)
    }

    @objc func openSelected() {
        guard let browser, browser.commandPanel?.body === self, let selection else { return }
        if links == nil {
            guard let tab = selection.tab, !tab.motion.closed else { return }
            browser.commandPanel?.dismiss()
            let target = tab.window
            if target.isMiniaturized { target.deminiaturize(self) }
            target.tabGroup?.selectedWindow = target
            target.makeKeyAndOrderFront(self)
            return
        }
        if browser.generation == source && browser.displayed == source {
            browser.follow(selection.address)
        }
    }

    func controlTextDidChange(_ notification: Notification) { refresh() }

    func control(_ control: NSControl, textView: NSTextView, doCommandBy command: Selector) -> Bool {
        guard !textView.hasMarkedText() else { return false }
        switch command {
        case #selector(NSResponder.insertNewline(_:)):
            openSelected()
        case #selector(NSResponder.cancelOperation(_:)):
            browser?.commandPanel?.dismiss()
        case #selector(NSResponder.moveUp(_:)), #selector(NSResponder.moveDown(_:)):
            guard !rows.isEmpty else { return true }
            let delta = command == #selector(NSResponder.moveUp(_:)) ? -1 : 1
            let row = max(0, min(rows.count - 1, table.selectedRow + delta))
            table.selectRowIndexes([row], byExtendingSelection: false)
            table.scrollRowToVisible(row)
        default: return false
        }
        return true
    }

    private func tabRows() -> [Row] {
        guard let browser, let owner = browser.owner else { return [] }
        var groups = [ObjectIdentifier: Int]()
        return owner.browsers.filter { $0.isPrivate == browser.isPrivate }.map { tab in
            let id = tab.window.tabGroup.map(ObjectIdentifier.init) ?? ObjectIdentifier(tab.window)
            let group = groups[id] ?? (groups.count + 1)
            groups[id] = group
            let address = tab.deferredTab.map { $0.address ?? "" } ?? tab.currentURL
            return Row(title: tab.window.title, address: address, tab: tab, group: group)
        }.sorted { ($0.tab?.lastFocused ?? 0) > ($1.tab?.lastFocused ?? 0) }
    }

    @objc private func tabsChanged(_ notification: Notification) {
        if browser?.commandPanel?.body === self { refresh() }
    }

    func refresh() {
        let query = search.stringValue
        let previous = selection
        let all = links?.map { Row(title: $0.title, address: $0.address) } ?? tabRows()
        rows = query.isEmpty ? all : all.filter {
            $0.title.localizedStandardContains(query) || $0.address.localizedStandardContains(query)
        }
        table.reloadData()
        if !rows.isEmpty {
            let row = previous.flatMap { old in
                rows.firstIndex { links == nil ? $0.tab === old.tab : $0.address == old.address }
            } ?? 0
            table.selectRowIndexes([row], byExtendingSelection: false)
            table.scrollRowToVisible(row)
        }
        updateButtons()
        let noun = links == nil ? "tab" : "link"
        message.stringValue = rows.isEmpty ? "No matching \(noun)s" : "\(rows.count) \(noun)\(rows.count == 1 ? "" : "s")"
    }

    private func updateButtons() {
        open.isEnabled = selection != nil
        closeTab.isEnabled = selection?.tab != nil
    }

    func tableViewSelectionDidChange(_ notification: Notification) { updateButtons() }
    func numberOfRows(in tableView: NSTableView) -> Int { rows.count }

    func tableView(_ tableView: NSTableView, viewFor tableColumn: NSTableColumn?, row: Int) -> NSView? {
        let entry = rows[row]
        let label = NSTextField(labelWithString: entry.address)
        label.lineBreakMode = .byTruncatingMiddle
        label.toolTip = entry.address
        guard links == nil else { return label }
        label.font = .browserText(12)
        label.textColor = .secondaryLabelColor
        let title = NSTextField(labelWithString: entry.title)
        title.font = .browserText(14, weight: .medium)
        title.lineBreakMode = .byTruncatingTail
        let detail = NSStackView(views: [title, label])
        detail.orientation = .vertical
        detail.alignment = .leading
        detail.spacing = 2
        let suffix = entry.tab?.deferredTab != nil ? " · Unloaded" : (entry.tab === browser ? " · Current" : "")
        let group = NSTextField(labelWithString: "Window \(entry.group)" + suffix)
        group.font = .browserText(12)
        group.textColor = .secondaryLabelColor
        group.setContentCompressionResistancePriority(.required, for: .horizontal)
        let close = NSButton(image: NSImage(systemSymbolName: "xmark", accessibilityDescription: "Close tab")!,
                             target: self, action: #selector(closeRow(_:)))
        close.isBordered = false
        close.toolTip = "Close " + entry.title
        close.setAccessibilityLabel(close.toolTip)
        return NSStackView(views: [detail, NSView(), group, close])
    }

    @objc private func closeRow(_ sender: NSButton) {
        let row = table.row(for: sender)
        guard rows.indices.contains(row), let tab = rows[row].tab, !tab.motion.closed else { return }
        tab.window.performClose(self)
    }
}
