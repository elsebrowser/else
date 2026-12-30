import AppKit

extension Browser {
    func showResult(_ title: String, _ message: String, temporary: Bool = false) {
        let label = NSTextField(wrappingLabelWithString: message)
        label.isSelectable = true
        label.font = .monospacedDigitSystemFont(ofSize: 14, weight: .regular)
        if let line = message.firstIndex(of: "\n") {
            let text = NSMutableAttributedString(attributedString: label.attributedStringValue)
            text.addAttribute(.foregroundColor, value: NSColor.secondaryLabelColor,
                              range: NSRange(line..<message.endIndex, in: message))
            label.attributedStringValue = text
        }
        showPanel(title, body: label)
        if temporary {
            Task { [weak panel = commandPanel] in
                try? await Task.sleep(for: .seconds(3))
                panel?.dismiss()
            }
        }
    }

    func showPanel(_ title: String, body: NSView) {
        guard let content = window.contentView else { return }
        commandPanel?.dismiss()
        let panel = CommandPanel(title, body: body)
        content.addSubview(panel)
        commandPanel = panel
        NSLayoutConstraint.activate([
            panel.topAnchor.constraint(equalTo: scroll.topAnchor, constant: 12),
            panel.centerXAnchor.constraint(equalTo: scroll.centerXAnchor),
            panel.widthAnchor.constraint(lessThanOrEqualTo: scroll.widthAnchor, constant: -24),
            panel.bottomAnchor.constraint(lessThanOrEqualTo: content.bottomAnchor, constant: -8),
        ])
        if let list = body as? CommandList {
            content.layoutSubtreeIfNeeded()
            list.search.selectText(self)
        }
        let message = (body as? NSTextField)?.stringValue ?? ""
        NSAccessibility.post(element: panel, notification: .announcementRequested, userInfo: [
            .announcement: title + ". " + message, .priority: NSAccessibilityPriorityLevel.medium.rawValue,
        ])
    }
}

final class CommandPanel: NSBox {
    let heading: NSTextField
    let body: NSView
    let close = NSButton(image: NSImage(systemSymbolName: "xmark.circle.fill", accessibilityDescription: "Close result")!,
                         target: nil, action: nil)

    init(_ title: String, body: NSView) {
        heading = NSTextField(labelWithString: title)
        self.body = body
        super.init(frame: .zero)
        boxType = .custom
        titlePosition = .noTitle
        contentViewMargins = .zero
        fillColor = .controlBackgroundColor
        borderColor = .separatorColor
        borderWidth = 1
        cornerRadius = 12
        wantsLayer = true
        let shade = NSShadow()
        shade.shadowColor = NSColor.black.withAlphaComponent(0.18)
        shade.shadowBlurRadius = 16
        shade.shadowOffset = NSSize(width: 0, height: -5)
        shadow = shade
        translatesAutoresizingMaskIntoConstraints = false
        heading.font = .systemFont(ofSize: 15, weight: .semibold)
        close.target = self
        close.action = #selector(dismiss)
        close.isBordered = false
        close.symbolConfiguration = .init(pointSize: 16, weight: .regular)
        close.contentTintColor = .secondaryLabelColor
        close.toolTip = "Close result (Esc)"
        close.keyEquivalent = "\u{1b}"
        let content = contentView!
        for view in [heading, body, close] {
            view.translatesAutoresizingMaskIntoConstraints = false
            content.addSubview(view)
        }
        let width = widthAnchor.constraint(greaterThanOrEqualToConstant: 330)
        width.priority = .defaultHigh
        NSLayoutConstraint.activate([
            width,
            heading.topAnchor.constraint(equalTo: content.topAnchor, constant: 14),
            heading.leadingAnchor.constraint(equalTo: content.leadingAnchor, constant: 18),
            close.centerYAnchor.constraint(equalTo: heading.centerYAnchor),
            close.trailingAnchor.constraint(equalTo: content.trailingAnchor, constant: -14),
            close.leadingAnchor.constraint(greaterThanOrEqualTo: heading.trailingAnchor, constant: 24),
            body.topAnchor.constraint(equalTo: heading.bottomAnchor, constant: 8),
            body.leadingAnchor.constraint(equalTo: heading.leadingAnchor),
            body.trailingAnchor.constraint(equalTo: content.trailingAnchor, constant: -18),
            body.bottomAnchor.constraint(equalTo: content.bottomAnchor, constant: -14),
        ])
    }

    required init?(coder: NSCoder) { fatalError() }
    @objc func dismiss() { removeFromSuperview() }
}

final class CommandHelp: NSStackView {
    init(browser: Browser) {
        super.init(frame: .zero)
        orientation = .vertical
        alignment = .leading
        spacing = 0
        for command in BrowserCommand.displayOrder {
            let row = HelpRow(title: command.name, target: browser, action: #selector(Browser.chooseCommand))
            row.isBordered = false
            row.addTrackingArea(NSTrackingArea(rect: .zero, options: [.activeInKeyWindow, .mouseEnteredAndExited, .inVisibleRect],
                                               owner: row, userInfo: nil))
            let style = NSMutableParagraphStyle()
            style.alignment = .left
            style.tabStops = [NSTextTab(textAlignment: .left, location: 86)]
            let label = NSMutableAttributedString(string: command.name + "\t–  " + command.summary,
                attributes: [.paragraphStyle: style, .font: NSFont.systemFont(ofSize: 14), .foregroundColor: NSColor.labelColor])
            label.addAttribute(.font, value: NSFont.systemFont(ofSize: 14, weight: .semibold),
                               range: NSRange(location: 0, length: command.name.utf16.count))
            row.attributedTitle = label
            row.identifier = .init(command.name)
            row.setAccessibilityLabel(command.name + ", " + command.summary)
            row.heightAnchor.constraint(equalToConstant: 30).isActive = true
            addArrangedSubview(row)
            row.widthAnchor.constraint(equalTo: widthAnchor).isActive = true
        }
    }

    required init?(coder: NSCoder) { fatalError() }
}

private final class HelpRow: NSButton {
    private var hovered = false { didSet { needsDisplay = true } }

    override func mouseEntered(with event: NSEvent) { hovered = true }
    override func mouseExited(with event: NSEvent) { hovered = false }

    override func draw(_ dirtyRect: NSRect) {
        if hovered || isHighlighted {
            NSColor.quaternaryLabelColor.setFill()
            NSBezierPath(roundedRect: bounds, xRadius: 5, yRadius: 5).fill()
        }
        // Anchor the tab stop to the row, independent of the button cell’s title placement.
        let label = attributedTitle
        label.draw(at: NSPoint(x: bounds.minX, y: floor(bounds.midY - label.size().height / 2)))
    }
}

extension Browser {
    @objc fileprivate func chooseCommand(_ sender: NSButton) {
        if let name = sender.identifier?.rawValue { submitAddress(name) }
    }
}
