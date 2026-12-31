import AppKit
import CoreText

extension NSFont {
    // Use the same face for measuring, drawing and editing browser-owned text.
    // Turn off substitutions in the font descriptor so the field editor keeps
    // the policy when it creates a new attributed string.
    static func browserText(_ size: CGFloat, weight: NSFont.Weight = .regular) -> NSFont {
        let base = NSFont.systemFont(ofSize: size, weight: weight)
        let features = ["liga", "clig", "dlig", "hlig", "calt", "rlig"].map { tag in
            [kCTFontOpenTypeFeatureTag as String: tag, kCTFontOpenTypeFeatureValue as String: 0] as [String: Any]
        }
        let descriptor = base.fontDescriptor.addingAttributes([.featureSettings: features])
        return NSFont(descriptor: descriptor, size: size) ?? base
    }
}

final class AddressField: NSTextField {
    weak var browser: Browser?

    override func menu(for event: NSEvent) -> NSMenu? {
        let menu = super.menu(for: event) ?? NSMenu()
        browser?.addCookieMenu(to: menu)
        return menu
    }

    // While editing, the field editor asks its delegate for the menu.
    @objc(textView:menu:forEvent:atIndex:)
    func editingMenu(_ view: NSTextView, menu: NSMenu, event: NSEvent, index: Int) -> NSMenu {
        browser?.addCookieMenu(to: menu)
        return menu
    }

    // The address in full, and what stands for it while the field is not
    // being edited. A site's name ends with the part that says whose it is, so
    // a name too long for the field loses its start and not its end.
    private var full = ""
    private var shown = ""
    var valueChanged: (() -> Void)?
    var focusChanged: (() -> Void)?
    private(set) var expanded = false {
        didSet {
            if expanded != oldValue { focusChanged?() }
        }
    }

    override var stringValue: String {
        get {
            let text = super.stringValue
            return text == shown ? full : text
        }
        set {
            full = newValue
            show()
            valueChanged?()
        }
    }

    private func show() {
        let width = bounds.width - 4
        let editing = expanded || currentEditor() != nil
        let display = editing ? full : addressDisplay(full)
        shown = editing ? full : Self.fitted(display, width: width, font: font)
        if !editing, width > 0, let font,
           shown != display || (display as NSString).size(withAttributes: [.font: font]).width > width {
            toolTip = display
        } else {
            toolTip = nil
        }
        if super.stringValue != shown { super.stringValue = shown }
    }

    static func fitted(_ address: String, width: CGFloat, font: NSFont?) -> String {
        guard width > 0, let font, let scheme = address.range(of: "://") else { return address }
        let rest = address[scheme.upperBound...]
        let host = rest.prefix { !"/?#".contains($0) }
        let start = String(address[..<scheme.upperBound])
        func fits(_ text: String) -> Bool { (text as NSString).size(withAttributes: [.font: font]).width <= width }
        if fits(start + host) { return address }
        var tail = host.dropFirst()
        while tail.count > 1, !fits(start + "…" + tail) { tail = tail.dropFirst() }
        return start + "…" + tail + rest.dropFirst(host.count)
    }

    private func beginEditing() {
        if super.stringValue == shown { super.stringValue = full }
        shown = full
        toolTip = nil
        expanded = true
    }

    override func becomeFirstResponder() -> Bool {
        beginEditing()
        if super.becomeFirstResponder() { return true }
        expanded = false
        show()
        return false
    }

    override func mouseDown(with event: NSEvent) {
        // Position the insertion point in the full address, even for a clipped host.
        if currentEditor() == nil { window?.makeFirstResponder(self) }
        super.mouseDown(with: event)
    }

    // Select All (including ⌘L) can install the field editor directly.
    override func selectText(_ sender: Any?) {
        beginEditing()
        super.selectText(sender)
        if currentEditor() == nil {
            expanded = false
            show()
        }
    }

    override func textDidEndEditing(_ notification: Notification) {
        super.textDidEndEditing(notification)
        let text = stringValue
        expanded = false
        stringValue = text
    }

    override func layout() {
        super.layout()
        if currentEditor() == nil { show() }
    }
}

final class AddressBar: NSView {
    let lock = NSButton(image: NSImage(systemSymbolName: "lock.fill", accessibilityDescription: "Show certificate")!, target: nil, action: nil)
    let scripts = NSButton(title: "JS", target: nil, action: nil)
    let star = NSButton(image: NSImage(systemSymbolName: "star", accessibilityDescription: "Favourite")!, target: nil, action: nil)
    let field: AddressField

    init(_ field: AddressField) {
        self.field = field
        super.init(frame: .zero)
        field.isBezeled = false
        field.isBordered = false
        field.drawsBackground = false
        field.focusRingType = .none
        addSubview(field)
        lock.toolTip = "Show certificate (!cert)"
        for button in [lock, scripts, star] {
            button.isBordered = false
            button.contentTintColor = .secondaryLabelColor
            button.symbolConfiguration = .init(pointSize: button === lock ? 14 : 13, weight: .regular)
            button.isHidden = true
            addSubview(button)
        }
        heightAnchor.constraint(equalToConstant: 26).isActive = true
    }

    required init?(coder: NSCoder) { fatalError() }

    func update(secure: Bool) {
        lock.isHidden = !secure
        star.isHidden = !field.expanded
        needsLayout = true
        needsDisplay = true
    }

    override func layout() {
        super.layout()
        lock.frame = NSRect(x: 4, y: bounds.midY - 12, width: 22, height: 24)
        star.frame = lock.frame.offsetBy(dx: bounds.width - 30, dy: 0)
        let inset: CGFloat = lock.isHidden ? 8 : 26
        scripts.frame = NSRect(x: inset, y: bounds.midY - 12, width: 24, height: 24)
        let left = scripts.isHidden ? inset : inset + 26
        let right: CGFloat = star.isHidden ? 8 : 26
        let height = field.intrinsicContentSize.height
        field.frame = NSRect(x: left, y: ((bounds.height - height) / 2).rounded(),
                             width: max(0, bounds.width - left - right), height: height)
    }

    override func mouseDown(with event: NSEvent) { window?.makeFirstResponder(field) }

    override func draw(_ dirtyRect: NSRect) {
        let path = NSBezierPath(roundedRect: bounds.insetBy(dx: 1, dy: 1), xRadius: 12, yRadius: 12)
        NSColor.textBackgroundColor.setFill()
        path.fill()
        (field.expanded ? NSColor.controlAccentColor : NSColor.separatorColor).setStroke()
        path.lineWidth = field.expanded ? 2 : 1
        path.stroke()
    }
}

@MainActor
struct BrowserToolbar {
    let bar: AddressBar
    fileprivate let addressWidth: NSLayoutConstraint
    fileprivate let formats: NSPopUpButton

    init(browser: Browser) {
        bar = AddressBar(browser.address)
        bar.lock.target = browser
        bar.lock.action = #selector(Browser.showCertificate)
        bar.scripts.target = browser
        bar.scripts.action = #selector(Browser.toggleSiteScripts(_:))
        bar.star.target = browser
        bar.star.action = #selector(Browser.toggleFavourite)
        addressWidth = bar.widthAnchor.constraint(equalToConstant: 0)
        let control = NSPopUpButton(frame: .zero, pullsDown: false)
        control.controlSize = .small
        control.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
        control.target = browser
        control.action = #selector(Browser.changeFormat)
        control.toolTip = "Change page format"
        control.setAccessibilityLabel("Page format")
        control.isHidden = true
        formats = control
    }
}

extension Browser: NSToolbarDelegate {
    private var formats: NSPopUpButton { controls.formats }
    var showingHTML: Bool { formats.titleOfSelectedItem == "HTML" }

    private var fieldWidth: CGFloat {
        // Leave draggable title bar space to the right of the address.
        let available = window.frame.width - 357 - (formats.isHidden ? 0 : formats.intrinsicContentSize.width)
        let expanded = max(160, (available * 0.9).rounded())
        return address.expanded ? expanded : min(300, expanded)
    }

    func installToolbar() {
        address.controlSize = .regular
        address.font = .browserText(13)
        address.allowsEditingTextAttributes = false
        address.alignment = .left
        address.cell?.sendsActionOnEndEditing = false
        address.browser = self
        address.delegate = self
        address.valueChanged = { [weak self] in self?.updateAddressBar() }
        address.focusChanged = { [weak self] in
            self?.updateAddressBar()
            self?.resizeAddress(animated: true)
        }
        address.target = self
        address.action = #selector(submit)
        address.setAccessibilityLabel("Address or search")
        let toolbar = NSToolbar(identifier: "Navigation")
        toolbar.delegate = self
        toolbar.displayMode = .iconOnly
        toolbar.sizeMode = .small
        window.delegate = self
        resizeAddress()
        controls.addressWidth.isActive = true
        window.toolbar = toolbar
        window.toolbarStyle = .unifiedCompact
        updateFavourite()
    }

    func resizeAddress(animated: Bool = false) {
        if animated && !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion {
            NSAnimationContext.runAnimationGroup { context in
                context.duration = 0.08
                context.allowsImplicitAnimation = true
                controls.addressWidth.constant = fieldWidth
                controls.bar.superview?.layoutSubtreeIfNeeded()
            }
        } else {
            controls.addressWidth.constant = fieldWidth
        }
    }

    func toolbarDefaultItemIdentifiers(_ toolbar: NSToolbar) -> [NSToolbarItem.Identifier] {
        [
            .init("Back"), .init("Forward"), .init("Address"), .flexibleSpace, .init("Format"), .init("Developer"),
            .init("Reload"), .init("Report Bug"),
        ]
    }

    func toolbarAllowedItemIdentifiers(_ toolbar: NSToolbar) -> [NSToolbarItem.Identifier] {
        toolbarDefaultItemIdentifiers(toolbar)
    }

    func toolbar(
        _ toolbar: NSToolbar, itemForItemIdentifier id: NSToolbarItem.Identifier,
        willBeInsertedIntoToolbar flag: Bool
    ) -> NSToolbarItem? {
        let item = NSToolbarItem(itemIdentifier: id)
        item.label = id.rawValue
        item.toolTip = id.rawValue == "Address" ? nil : id.rawValue
        if id.rawValue == "Address" {
            item.view = controls.bar
            item.isBordered = false
        } else if id.rawValue == "Format" {
            item.autovalidates = false
            item.view = formats
            item.isBordered = false
        } else {
            let symbols = [
                "Developer": "speedometer", "Back": "chevron.left", "Forward": "chevron.right",
                "Reload": "arrow.clockwise", "Report Bug": "ant",
            ]
            let button = NSButton(
                image: NSImage(systemSymbolName: symbols[id.rawValue]!, accessibilityDescription: id.rawValue)!,
                target: self,
                action: [
                    "Developer": #selector(toggleDeveloperPanel), "Back": #selector(back),
                    "Forward": #selector(forward), "Reload": #selector(reload),
                    "Report Bug": #selector(reportBug),
                ][id.rawValue])
            button.controlSize = .small
            button.symbolConfiguration = .init(pointSize: 16, weight: .medium)
            button.isBordered = false
            button.widthAnchor.constraint(equalToConstant: 32).isActive = true
            button.heightAnchor.constraint(equalToConstant: 28).isActive = true
            button.isEnabled = !["Back", "Forward"].contains(id.rawValue)
            button.toolTip = id.rawValue == "Developer" ? "Toggle Developer Panel (⌥⌘I)" : id.rawValue
            item.autovalidates = false
            item.view = button
        }
        return item
    }

    func updateFormats(_ labels: [String]) {
        formats.isHidden = labels.isEmpty
        formats.removeAllItems()
        if !labels.isEmpty {
            formats.addItems(withTitles: labels)
            formats.selectItem(withTitle: format ?? labels[0])
            formats.isEnabled = true
        }
        resizeAddress()
    }

    func setFormatsEnabled(_ enabled: Bool) {
        formats.isEnabled = enabled
    }

    func restoreFormat() {
        formats.isEnabled = true
        if let label = format ?? formats.itemTitles.first { formats.selectItem(withTitle: label) }
    }

    @objc func showFormat(_ item: NSMenuItem) {
        guard let label = item.representedObject as? String, formats.isEnabled, formats.itemTitles.contains(label) else { return }
        formats.selectItem(withTitle: label)
        changeFormat()
    }

    @objc fileprivate func changeFormat() {
        guard let label = formats.titleOfSelectedItem, label != (format ?? formats.itemTitles.first) else { return }
        if label == "RSS", let feedURL = document.feedURL {
            follow(feedURL)
            return
        }
        currentURL = displayedURL
        address.stringValue = displayedURL
        navigate("load", format: label)
    }

    func button(_ name: String) -> NSButton? {
        window.toolbar?.items.first { $0.label == name }?.view as? NSButton
    }
}

extension Browser: NSMenuItemValidation {
    func validateMenuItem(_ item: NSMenuItem) -> Bool {
        if item.action == #selector(toggleSiteScripts(_:)) {
            item.state = scriptHost != nil && showingHTML && !displayedJavaScriptDisabled ? .on : .off
            return canChangeScripts
        }
        if item.action == #selector(toggleTemporaryScripts(_:)) {
            item.state = temporaryScriptHost == nil ? .off : .on
            return canChangeScripts && (displayedJavaScriptDisabled || temporaryScriptHost != nil)
        }
        guard item.action == #selector(showFormat(_:)), let label = item.representedObject as? String else { return true }
        item.state = formats.titleOfSelectedItem == label ? .on : .off
        return formats.isEnabled && formats.itemTitles.contains(label)
    }
}
