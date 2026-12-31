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
    @objc func dismiss() {
        (body as? SiteStylePanel)?.flush()
        removeFromSuperview()
    }
}
