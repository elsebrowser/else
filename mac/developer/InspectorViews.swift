import AppKit

// Muted inks on white, with lighter pastels on the dark text background.
enum SourcePalette {
    static let ink = color(light: 0x51483F, dark: 0xE9DED0)
    static let sage = color(light: 0x647551, dark: 0xC2D3AA)
    static let ochre = color(light: 0x926B38, dark: 0xE6C48D)
    static let clay = color(light: 0xA65F49, dark: 0xE5AD92)
    static let plum = color(light: 0x906078, dark: 0xD6AEC3)
    static let spruce = color(light: 0x53777A, dark: 0xA6CCCA)
    static let taupe = color(light: 0x7E7367, dark: 0xBCB1A3)

    private static func color(light: Int, dark: Int) -> NSColor {
        NSColor(name: nil) { appearance in
            let rgb = appearance.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua ? dark : light
            return NSColor(
                srgbRed: CGFloat(rgb >> 16) / 255, green: CGFloat((rgb >> 8) & 255) / 255,
                blue: CGFloat(rgb & 255) / 255, alpha: 1)
        }
    }

    static func render(_ value: String, spans: [SourceView.Span], base: NSColor = ink) -> NSMutableAttributedString {
        let output = NSMutableAttributedString(string: value, attributes: [
            .font: NSFont.monospacedSystemFont(ofSize: 12, weight: .regular),
            .foregroundColor: base,
        ])
        for span in spans {
            // Outline labels show only the beginning of long nodes.
            if span.start >= output.length { break }
            let color: NSColor
            switch span.kind {
            case .tag, .selector, .function: color = SourcePalette.sage
            case .property, .keyword: color = SourcePalette.plum
            case .literal: color = SourcePalette.spruce
            case .attribute: color = SourcePalette.ochre
            case .value: color = SourcePalette.clay
            case .comment: color = SourcePalette.taupe
            }
            let range = NSRange(location: span.start, length: min(span.length, output.length - span.start))
            output.addAttribute(.foregroundColor, value: color, range: range)
        }
        return output
    }
}

// DOM and Styles share this outline so the selection follows the element.
@MainActor
final class DOMTree: NSObject, NSOutlineViewDataSource, NSOutlineViewDelegate {
    final class Node {
        let id: Int
        let entry: DOMEntry
        var children: [Node] = []
        init(_ id: Int, _ entry: DOMEntry) {
            self.id = id
            self.entry = entry
        }
    }
    let scroll = NSScrollView()
    let outline = NSOutlineView()
    private var roots: [Node] = []
    private var nodes: [Node] = []
    var onSelect: (() -> Void)?
    var selected: Node? { outline.item(atRow: outline.selectedRow) as? Node }
    var element: Node? {
        var node = selected
        while let current = node, !current.entry.element {
            if current.entry.parent < 0 { return nil }
            node = nodes[current.entry.parent]
        }
        return node
    }

    override init() {
        super.init()
        let column = NSTableColumn(identifier: .init("tree"))
        column.resizingMask = .autoresizingMask
        outline.addTableColumn(column)
        outline.outlineTableColumn = column
        outline.headerView = nil
        outline.indentationPerLevel = 13
        outline.rowHeight = 21
        outline.style = .plain
        outline.dataSource = self
        outline.delegate = self
        outline.setAccessibilityLabel("Document tree")
        scroll.hasVerticalScroller = true
        scroll.documentView = outline
    }

    func populate(_ entries: [DOMEntry]) {
        roots = []
        nodes = []
        for (id, entry) in entries.enumerated() {
            let node = Node(id, entry)
            if nodes.indices.contains(entry.parent) {
                nodes[entry.parent].children.append(node)
            } else {
                roots.append(node)
            }
            nodes.append(node)
        }
        outline.reloadData()
        for node in nodes where node.entry.element && !node.children.isEmpty {
            if node.entry.label.hasPrefix("<html") || node.entry.label.hasPrefix("<body")
                || node.entry.label.hasPrefix("<article") || node.entry.label.hasPrefix("<main")
            {
                outline.expandItem(node)
            }
        }
        let initial =
            nodes.first { $0.entry.element && $0.entry.label.hasPrefix("<body") }
            ?? nodes.first { $0.entry.element }
        if let initial {
            let row = outline.row(forItem: initial)
            if row >= 0 { outline.selectRowIndexes(IndexSet(integer: row), byExtendingSelection: false) }
        }
    }

    // IDs follow document order, so each subtree is a contiguous range.
    func subtree(_ id: Int) -> ClosedRange<Int> {
        var last = nodes[id]
        while let child = last.children.last { last = child }
        return id...last.id
    }

    func select(_ id: Int) {
        var ancestors: [Node] = []
        var parent = nodes[id].entry.parent
        while nodes.indices.contains(parent) {
            ancestors.append(nodes[parent])
            parent = nodes[parent].entry.parent
        }
        for ancestor in ancestors.reversed() { outline.expandItem(ancestor) }
        let row = outline.row(forItem: nodes[id])
        guard row >= 0 else { return }
        outline.selectRowIndexes(IndexSet(integer: row), byExtendingSelection: false)
        outline.scrollRowToVisible(row)
    }

    func outlineView(_ outlineView: NSOutlineView, numberOfChildrenOfItem item: Any?) -> Int {
        ((item as? Node)?.children ?? roots).count
    }
    func outlineView(_ outlineView: NSOutlineView, child index: Int, ofItem item: Any?) -> Any {
        ((item as? Node)?.children ?? roots)[index]
    }
    func outlineView(_ outlineView: NSOutlineView, isItemExpandable item: Any) -> Bool {
        (item as? Node)?.children.isEmpty == false
    }
    func outlineView(_ outlineView: NSOutlineView, viewFor tableColumn: NSTableColumn?, item: Any) -> NSView? {
        guard let node = item as? Node else { return nil }
        return DOMCell(node.entry)
    }

    private final class DOMCell: NSTableCellView {
        private let highlighted: NSAttributedString

        init(_ entry: DOMEntry) {
            // Replace each line break with the same number of UTF-16 units.
            let label = String(entry.label.prefix(240))
                .replacingOccurrences(of: "\r", with: " ", options: .literal)
                .replacingOccurrences(of: "\n", with: " ", options: .literal)
            highlighted = SourcePalette.render(label, spans: entry.spans ?? [])
            super.init(frame: NSRect(x: 0, y: 0, width: 240, height: 21))
            let field = NSTextField(labelWithAttributedString: highlighted)
            field.lineBreakMode = .byTruncatingTail
            field.frame = bounds.insetBy(dx: 0, dy: 3)
            field.autoresizingMask = [.width, .height]
            addSubview(field)
            textField = field
        }

        required init?(coder: NSCoder) { nil }

        override var backgroundStyle: NSView.BackgroundStyle {
            didSet {
                // Let AppKit choose the foreground over the active selection.
                if backgroundStyle == .emphasized {
                    textField?.stringValue = highlighted.string
                    textField?.textColor = .alternateSelectedControlTextColor
                } else {
                    textField?.attributedStringValue = highlighted
                }
            }
        }
    }

    func outlineViewSelectionDidChange(_ notification: Notification) { onSelect?() }
}

private extension Exchange {
    var sent: Int { cookiesSent ?? 0 }
    var received: Int { cookiesReceived ?? 0 }
    var accepted: Int { cookiesAccepted ?? 0 }
    var rejected: Int { received - accepted }
    var cookieDetail: String {
        "Cookies — \(sent) sent, \(received) received, \(accepted) accepted, \(rejected) rejected"
    }
    var statusCode: Int { scriptRevalidated == true ? 304 : status }
    var statusLabel: String {
        if blockedBy != nil { return "Blocked" }
        if fromCache == true { return "Cached" }
        return statusCode == 0 ? "—" : String(statusCode)
    }

    func precedes(_ other: Exchange, column: String) -> Bool {
        switch column {
        case "Request": return url.localizedStandardCompare(other.url) == .orderedAscending
        case "Library": return libraryLabel.localizedStandardCompare(other.libraryLabel) == .orderedAscending
        case "Type": return kind.localizedStandardCompare(other.kind) == .orderedAscending
        case "Status": return (statusCode, statusLabel) < (other.statusCode, other.statusLabel)
        case "Bytes": return bytes < other.bytes
        case "Time": return duration < other.duration
        case "Waterfall": return start < other.start
        case "Cookies": return (received, sent, rejected) < (other.received, other.sent, other.rejected)
        default: return diagnostic.localizedStandardCompare(other.diagnostic) == .orderedAscending
        }
    }
}

final class NetworkTable: NSTableView {
    @objc func copy(_ sender: Any) {
        guard let text = (dataSource as? NetworkList)?.selectionText else { return }
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
    }

    override func menu(for event: NSEvent) -> NSMenu? {
        let index = row(at: convert(event.locationInWindow, from: nil))
        guard index >= 0 else { return nil }
        if !selectedRowIndexes.contains(index) {
            selectRowIndexes(IndexSet(integer: index), byExtendingSelection: false)
        }
        let menu = NSMenu()
        let title = numberOfSelectedRows == 1 ? "Copy Request" : "Copy \(numberOfSelectedRows) Requests"
        menu.addItem(withTitle: title, action: #selector(copy(_:)), keyEquivalent: "").target = self
        return menu
    }
}

@MainActor
final class NetworkList: NSObject, NSTableViewDataSource, NSTableViewDelegate {
    let scroll = NSScrollView()
    let table = NetworkTable()
    // The engine appends exchanges in completion order. Keep selection tied
    // to those indices even when new rows move ahead of it in a sorted view.
    private var order: [Int] = []
    private var elapsed: Double = 0
    var rows: [Exchange] = [] {
        didSet {
            table.tableColumn(withIdentifier: .init("Library"))?.isHidden = !rows.contains { $0.library != nil || $0.librarySavedBytes != nil }
            elapsed = rows.reduce(0) { max($0, $1.start + $1.duration) }
            let column = table.tableColumn(withIdentifier: .init("Waterfall"))
            column?.title = elapsed > 0 ? String(format: "Waterfall · 0–%.1f ms", elapsed / 1e6) : "Waterfall"
            reloadOrder()
        }
    }
    var onSelect: ((String) -> Void)?
    override init() {
        super.init()
        table.style = .plain
        table.allowsMultipleSelection = true
        table.usesAlternatingRowBackgroundColors = true
        table.columnAutoresizingStyle = .firstColumnOnlyAutoresizingStyle
        for (name, width) in [
            ("Request", 256), ("Library", 224), ("Type", 100), ("Status", 70), ("Bytes", 76), ("Time", 88),
            ("Cookies", 146), ("Waterfall", 160), ("Diagnostics", 190),
        ] {
            let column = NSTableColumn(identifier: .init(name))
            column.title = name == "Library" ? "JavaScript" : name
            column.sortDescriptorPrototype = NSSortDescriptor(key: name, ascending: true)
            if name == "Cookies" { column.headerToolTip = "Sent, received, accepted, rejected. Sort by received count." }
            column.isHidden = name == "Library"
            column.minWidth = name == "Request" ? 160 : 50
            column.width = CGFloat(width)
            column.resizingMask = name == "Request" ? [.autoresizingMask, .userResizingMask] : .userResizingMask
            table.addTableColumn(column)
        }
        table.rowHeight = 22
        table.dataSource = self
        table.delegate = self
        scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = true
        scroll.documentView = table
    }

    private func reloadOrder() {
        let selected = Set(table.selectedRowIndexes.compactMap { order.indices.contains($0) ? order[$0] : nil })
        order = Array(rows.indices)
        if let descriptor = table.sortDescriptors.first, let column = descriptor.key {
            let ascending = descriptor.ascending
            order.sort { [rows] a, b in
                ascending ? rows[a].precedes(rows[b], column: column) : rows[b].precedes(rows[a], column: column)
            }
        }
        table.reloadData()
        if !selected.isEmpty {
            let indexes = IndexSet(order.indices.filter { selected.contains(order[$0]) })
            table.selectRowIndexes(indexes, byExtendingSelection: false)
        }
    }

    func tableView(_ tableView: NSTableView, sortDescriptorsDidChange oldDescriptors: [NSSortDescriptor]) {
        reloadOrder()
    }

    // Export only the same redacted events as the inspector. Keep one line
    // per request and separate numeric columns for spreadsheet use.
    var selectionText: String? {
        guard table.numberOfSelectedRows > 0 else { return nil }
        var lines = ["Request\tJavaScript\tType\tStatus\tBytes\tTime (ms)\tCookies sent\tReceived\tAccepted\tRejected\tStart (ms)\tDiagnostics"]
        for index in table.selectedRowIndexes {
            let item = rows[order[index]]
            let fields = [item.url, item.libraryLabel, item.kind, item.statusLabel, String(item.bytes),
                          item.blockedBy == nil ? String(format: "%.2f", item.duration / 1e6) : "—",
                          String(item.sent), String(item.received), String(item.accepted), String(item.rejected),
                          String(format: "%.2f", item.start / 1e6), item.diagnostic]
            lines.append(fields.map { $0.components(separatedBy: .newlines.union(.init(charactersIn: "\t"))).joined(separator: " ") }
                .joined(separator: "\t"))
        }
        return lines.joined(separator: "\n")
    }

    func numberOfRows(in tableView: NSTableView) -> Int { order.count }
    func tableView(_ tableView: NSTableView, viewFor tableColumn: NSTableColumn?, row: Int) -> NSView? {
        let item = rows[order[row]]
        let column = tableColumn?.identifier.rawValue
        let text: String
        switch column {
        case "Waterfall": return WaterfallBar(item, elapsed: elapsed)
        case "Request": text = item.url
        case "Library": text = item.libraryLabel
        case "Type": text = item.kind
        case "Status": text = item.statusLabel
        case "Cookies": text = item.sent + item.received == 0 ? "—" : "↑\(item.sent)  ↓\(item.received)  ✓\(item.accepted)  ×\(item.rejected)"
        case "Bytes": text = item.bytes.formatted()
        case "Time": text = item.blockedBy != nil ? "—" : String(format: "%.2f ms", item.duration / 1e6)
        default: text = item.diagnostic
        }
        let field = NSTextField(labelWithString: text)
        field.toolTip = column == "Library" ? item.diagnostic : text
        if column == "Cookies" {
            field.toolTip = item.cookieDetail
            field.setAccessibilityLabel(item.cookieDetail)
        }
        field.font = .monospacedDigitSystemFont(ofSize: 12, weight: .regular)
        field.lineBreakMode = .byTruncatingMiddle
        if item.blockedBy != nil || ((column == "Diagnostics" || column == "Cookies") && item.cookieRejection != nil) { field.textColor = .systemOrange }
        else if !item.error.isEmpty { field.textColor = .systemRed }
        else if column == "Library", item.librarySavedBytes != nil { field.textColor = .systemGreen }
        return field
    }
    func tableViewSelectionDidChange(_ notification: Notification) {
        guard order.indices.contains(table.selectedRow) else { return }
        if table.numberOfSelectedRows > 1 {
            onSelect?("\(table.numberOfSelectedRows) requests selected. Press ⌘C to copy them.")
            return
        }
        let row = rows[order[table.selectedRow]]
        onSelect?([row.url, row.cookieDetail, row.diagnostic].filter { !$0.isEmpty }.joined(separator: "\n"))
    }
}

// All rows use the same scale, from navigation to the last completed exchange.
final class WaterfallBar: NSView {
    private let item: Exchange
    private let elapsed: Double

    init(_ item: Exchange, elapsed: Double) {
        self.item = item
        self.elapsed = elapsed
        super.init(frame: .zero)
        let timing = String(format: "Start %.2f ms · Duration %.2f ms", item.start / 1e6, item.duration / 1e6)
        toolTip = timing
        setAccessibilityElement(true)
        setAccessibilityRole(.staticText)
        setAccessibilityValue(timing)
    }

    required init?(coder: NSCoder) { nil }

    var barRect: CGRect {
        let scale = bounds.width / max(1, elapsed)
        // Keep brief requests and failures before transport visible at either edge.
        let width = min(bounds.width, max(2, item.duration * scale))
        let x = min(bounds.width - width, item.start * scale)
        return CGRect(x: x, y: bounds.midY - 4, width: width, height: 8)
    }

    override func draw(_ dirtyRect: NSRect) {
        NSColor.separatorColor.setFill()
        for tick in 1...3 {
            NSRect(x: (bounds.width * CGFloat(tick) / 4).rounded(), y: 0, width: 1, height: bounds.height).fill()
        }
        (item.blockedBy != nil ? NSColor.systemOrange : (item.error.isEmpty ? .systemBlue : .systemRed)).setFill()
        NSBezierPath(roundedRect: barRect, xRadius: 2, yRadius: 2).fill()
    }
}
