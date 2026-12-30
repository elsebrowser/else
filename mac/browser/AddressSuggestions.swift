import AppKit

extension SavedPages {
    func matches(_ input: String) -> [Entry] {
        let query = input.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !query.isEmpty, !query.hasPrefix("!") else { return [] }
        var prefixes: [Entry] = [], urls: [Entry] = [], titles: [Entry] = []
        for entry in entries where Self.historyAddress(entry.address) {
            let url = entry.address.lowercased()
            let bare = url.dropFirst(url.hasPrefix("https://") ? "https://".count : "http://".count)
            if url.hasPrefix(query) || bare.hasPrefix(query) || bare.hasPrefix("www." + query) {
                prefixes.append(entry)
            } else if url.contains(query) {
                urls.append(entry)
            } else if entry.title.localizedStandardContains(query) {
                titles.append(entry)
            }
        }
        return prefixes + urls + titles
    }
}

// Keep the field editor in charge of typing, selection and input methods.
final class AddressSuggestions: NSBox {
    private var rows: [SuggestionButton] = []
    private var selected: Int? {
        didSet {
            if let oldValue { rows[oldValue].state = .off }
            if let selected { rows[selected].state = .on }
        }
    }
    private weak var browser: Browser?
    static let limit = 6
    private let rowHeight: CGFloat = 44

    func dismiss() {
        selected = nil
        rows.forEach { $0.removeFromSuperview() }
        rows.removeAll()
        removeFromSuperview()
    }

    struct Match {
        let title, detail, completion: String

        init(_ entry: SavedPages.Entry) {
            title = entry.title.isEmpty ? (URL(string: entry.address)?.host ?? entry.address) : entry.title
            detail = entry.address
            completion = entry.address
        }

        init(_ command: BrowserCommand) {
            title = command.name
            detail = command.summary
            completion = command.name
        }
    }

    func show(_ matches: [Match], in browser: Browser) {
        dismiss()
        guard !matches.isEmpty, let content = browser.window.contentView else { return }
        self.browser = browser
        let address = content.convert(browser.controls.bar.bounds, from: browser.controls.bar)
        let count = min(matches.count, Int((content.bounds.height - 12) / rowHeight))
        guard count > 0 else { return }
        let height = CGFloat(count) * rowHeight + 8
        let width = min(max(260, address.width), content.bounds.width - 16)
        let x = min(max(8, address.minX), content.bounds.width - width - 8)
        frame = NSRect(x: x, y: content.bounds.maxY - height - 3, width: width, height: height)
        boxType = .custom
        titlePosition = .noTitle
        contentViewMargins = .zero
        fillColor = .windowBackgroundColor
        borderColor = .separatorColor
        borderWidth = 1
        cornerRadius = 10
        wantsLayer = true
        let shade = NSShadow()
        shade.shadowColor = NSColor.black.withAlphaComponent(0.2)
        shade.shadowBlurRadius = 10
        shade.shadowOffset = NSSize(width: 0, height: -3)
        shadow = shade
        content.addSubview(self)
        for (i, entry) in matches.prefix(count).enumerated() {
            let row = SuggestionButton(frame: NSRect(x: 4, y: height - 5 - CGFloat(i + 1) * rowHeight,
                                                     width: width - 10, height: rowHeight))
            row.title = entry.title
            row.addTrackingArea(NSTrackingArea(rect: .zero, options: [.activeInKeyWindow, .mouseEnteredAndExited, .inVisibleRect],
                                               owner: row, userInfo: nil))
            row.detail = entry.detail
            row.completion = entry.completion
            row.isBordered = false
            row.target = self
            row.action = #selector(choose)
            row.setAccessibilityLabel(row.title + ", " + row.detail)
            contentView?.addSubview(row)
            rows.append(row)
        }
        if matches.count == 1, rows[0].completion.hasPrefix("!") { selected = 0 }
    }

    @objc private func choose(_ row: SuggestionButton) {
        guard let browser else { return }
        if row.completion.hasPrefix("!") {
            browser.submitAddress(row.completion)
        } else {
            browser.openAddress(row.completion)
        }
    }

    func handle(_ command: Selector, editor: NSTextView) -> Bool {
        guard !rows.isEmpty, !editor.hasMarkedText() else { return false }
        switch command {
        case #selector(NSResponder.moveDown(_:)):
            selected = min((selected ?? -1) + 1, rows.count - 1)
        case #selector(NSResponder.moveUp(_:)):
            selected = max((selected ?? rows.count) - 1, 0)
        case #selector(NSResponder.insertNewline(_:)):
            guard let selected else { return false }
            choose(rows[selected])
        case #selector(NSResponder.insertTab(_:)):
            editor.insertText(rows[selected ?? 0].completion, replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
            dismiss()
        case #selector(NSResponder.cancelOperation(_:)):
            dismiss()
        default:
            return false
        }
        return true
    }
}

private final class SuggestionButton: NSButton {
    var detail = ""
    var completion = ""
    private var hovered = false { didSet { needsDisplay = true } }

    override func mouseEntered(with event: NSEvent) { hovered = true }
    override func mouseExited(with event: NSEvent) { hovered = false }
    override var isFlipped: Bool { true }
    override var acceptsFirstResponder: Bool { false }

    override func draw(_ dirtyRect: NSRect) {
        let active = state == .on || isHighlighted
        if active || hovered {
            (active ? NSColor.selectedContentBackgroundColor : NSColor.quaternaryLabelColor).setFill()
            NSBezierPath(roundedRect: bounds, xRadius: 6, yRadius: 6).fill()
        }
        let style = NSMutableParagraphStyle()
        style.lineBreakMode = .byTruncatingTail
        func line(_ value: String, y: CGFloat, font: NSFont, color: NSColor) {
            let rect = NSRect(x: 10, y: y, width: bounds.width - 20, height: 17)
            (value as NSString).draw(in: rect, withAttributes: [
                .font: font, .ligature: 0, .foregroundColor: active ? NSColor.alternateSelectedControlTextColor : color,
                .paragraphStyle: style,
            ])
        }
        line(title, y: 5, font: .browserText(13, weight: .medium), color: .labelColor)
        line(detail, y: 23, font: .browserText(12), color: .secondaryLabelColor)
    }
}

extension Browser: NSTextFieldDelegate {
    func controlTextDidChange(_ notification: Notification) {
        updateAddressBar()
        guard let editor = address.currentEditor() as? NSTextView, !editor.hasMarkedText() else {
            suggestions.dismiss()
            return
        }
        let input = editor.string.drop(while: \.isWhitespace)
        if input.hasPrefix("!") {
            let prefix = input.lowercased()
            let commands = BrowserCommand.displayOrder.filter { $0.name.hasPrefix(prefix) }
            suggestions.show(commands.map(AddressSuggestions.Match.init), in: self)
        } else if !isPrivate, let owner, owner.rememberHistory {
            let pages = owner.history.matches(editor.string).prefix(AddressSuggestions.limit)
            suggestions.show(pages.map(AddressSuggestions.Match.init), in: self)
        } else {
            suggestions.dismiss()
        }
    }

    func controlTextDidEndEditing(_ notification: Notification) { suggestions.dismiss() }

    func control(_ control: NSControl, textView: NSTextView, doCommandBy command: Selector) -> Bool {
        suggestions.handle(command, editor: textView)
    }

    func windowDidResignKey(_ notification: Notification) { suggestions.dismiss() }
}
