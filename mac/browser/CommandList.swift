import AppKit

final class CommandList: NSView, NSTableViewDataSource, NSTableViewDelegate, NSSearchFieldDelegate {
    private weak var browser: Browser?
    private let links: [SavedPages.Entry]
    private let source: Int
    let search = NSSearchField()
    let table = NSTableView()
    private let message = NSTextField(labelWithString: "")
    let open = NSButton(title: "Open", target: nil, action: nil)
    private(set) var rows: [SavedPages.Entry] = []
    var selection: SavedPages.Entry? {
        rows.indices.contains(table.selectedRow) ? rows[table.selectedRow] : nil
    }

    init(browser: Browser, links: [SavedPages.Entry], filter: String = "") {
        self.browser = browser
        self.links = links
        source = browser.generation
        super.init(frame: .zero)
        search.placeholderString = "Filter addresses"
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
        table.rowHeight = 25
        table.delegate = self
        table.dataSource = self
        table.target = self
        table.doubleAction = #selector(doubleClick)
        list.documentView = table

        open.target = self
        open.action = #selector(openSelected)
        message.textColor = .secondaryLabelColor
        message.lineBreakMode = .byTruncatingTail
        let footer = NSStackView(views: [message, NSView(), open])
        let stack = NSStackView(views: [search, list, footer])
        stack.orientation = .vertical
        stack.alignment = .width
        stack.spacing = 8
        stack.translatesAutoresizingMaskIntoConstraints = false
        addSubview(stack)
        let width = widthAnchor.constraint(equalToConstant: 460)
        width.priority = .defaultHigh
        let height = list.heightAnchor.constraint(equalToConstant: min(198, CGFloat(max(1, links.count)) * (table.rowHeight + table.intercellSpacing.height)))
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

    @objc private func doubleClick() {
        if table.clickedRow >= 0 { openSelected() }
    }

    @objc func openSelected() {
        guard let browser, browser.commandPanel?.body === self, let selection else { return }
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

    func refresh() {
        let query = search.stringValue
        let previous = selection
        rows = query.isEmpty ? links : links.filter {
            $0.title.localizedStandardContains(query) || $0.address.localizedStandardContains(query)
        }
        table.reloadData()
        if !rows.isEmpty {
            let row = previous.flatMap { rows.firstIndex(of: $0) } ?? 0
            table.selectRowIndexes([row], byExtendingSelection: false)
            table.scrollRowToVisible(row)
        }
        updateButtons()
        message.stringValue = rows.isEmpty ? "No matching links" : (rows.count == 1 ? "1 link" : "\(rows.count) links")
    }

    private func updateButtons() {
        open.isEnabled = selection != nil
    }

    func tableViewSelectionDidChange(_ notification: Notification) { updateButtons() }
    func numberOfRows(in tableView: NSTableView) -> Int { rows.count }

    func tableView(_ tableView: NSTableView, viewFor tableColumn: NSTableColumn?, row: Int) -> NSView? {
        let entry = rows[row]
        let label = NSTextField(labelWithString: entry.address)
        label.lineBreakMode = .byTruncatingMiddle
        label.toolTip = entry.address
        return label
    }
}
