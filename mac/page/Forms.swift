import AppKit
import UniformTypeIdentifiers

private extension FormControl.ControlStyle {
    var color: NSColor {
        NSColor(srgbRed: CGFloat((rgb >> 16) & 255) / 255,
                green: CGFloat((rgb >> 8) & 255) / 255,
                blue: CGFloat(rgb & 255) / 255, alpha: 1)
    }
    var font: NSFont {
        let points = min(512, max(1, size))
        return .browserText(points)
    }
}

private extension FormControl {
    // The places of the options that the page has selected.
    var chosen: [Int] {
        if multiple != true { return selected < 0 ? [] : [selected] }
        return (options ?? []).indices.filter { options?[$0].selected == true }
    }
    func hasOptions(of other: FormControl) -> Bool {
        multiple == other.multiple && (options ?? []).elementsEqual(other.options ?? []) {
            $0.label == $1.label && $0.value == $1.value && $0.disabled == $1.disabled
        }
    }
}

// Keep the menu, selection and accessibility of NSPopUpButton. The page paints
// the box and its arrow, and this only the label.
@MainActor
private final class PageSelect: NSPopUpButton {
    var appearanceStyle: FormControl.ControlStyle? { didSet { needsDisplay = true } }

    override func draw(_ dirtyRect: NSRect) {
        guard let style = appearanceStyle else { super.draw(dirtyRect); return }
        let color = style.color
        let font = style.font
        let title = (titleOfSelectedItem ?? "") as NSString
        let paragraph = NSMutableParagraphStyle()
        paragraph.lineBreakMode = .byTruncatingTail
        let attributes: [NSAttributedString.Key: Any] = [
            .font: font, .foregroundColor: isEnabled ? color : NSColor.disabledControlTextColor, .paragraphStyle: paragraph
        ]
        let inset = CGFloat(style.inset), height = ceil(title.size(withAttributes: attributes).height)
        // A fraction of a pixel more, so that a label that just fits is not cut.
        let width = bounds.width - inset - CGFloat(style.end ?? 0) + 0.5
        guard width > 0 else { return }
        title.draw(in: NSRect(x: inset, y: floor((bounds.height - height) / 2), width: width, height: height),
                   withAttributes: attributes)
    }
}

// A textarea wraps its lines, so horizontal gestures belong to the page.
// Let vertical gestures through too when all the lines fit.
@MainActor
private final class PageTextArea: NSScrollView {
    override func scrollWheel(with event: NSEvent) {
        guard let text = documentView as? NSTextView, !text.string.isEmpty,
              text.frame.height > contentView.bounds.height,
              abs(event.scrollingDeltaY) >= abs(event.scrollingDeltaX) else {
            nextResponder?.scrollWheel(with: event)
            return
        }
        super.scrollWheel(with: event)
    }
}

@MainActor
final class FormViews: NSObject {
    private weak var page: PageView?
    private var changedRadios: [Int: Bool] = [:]
    // The options that the page's own menus have selected, as far as we know.
    private var chosen: [Int: [Int]] = [:]
    private var files: [Int: [URL]] = [:]
    private var origin: URL?
    private var forms: [PageForm] = []
    private var fields: [FormControl] = []
    private(set) var views: [Int: NSView] = [:]
    func view(named name: String) -> NSView? {
        fields.first { $0.name == name }.flatMap { views[$0.id] }
    }

    var visible: [NSView] {
        fields.compactMap { field in
            guard !field.disabled, let v = views[field.id], !v.isHidden else { return nil }
            return (v as? NSScrollView)?.documentView ?? v
        }
    }

    // pointer-events: none lets the mouse through a control.
    func ignoresMouse(_ hit: NSView) -> Bool {
        fields.contains { $0.inert == true && views[$0.id].map(hit.isDescendant(of:)) == true }
    }

    func update(_ frame: Frame, on page: PageView, reset: Bool) {
        self.page = page
        if reset {
            for view in views.values { view.removeFromSuperview() }
            views.removeAll()
            files.removeAll()
            changedRadios.removeAll()
            chosen.removeAll()
        }
        origin = URL(string: frame.url)
        forms = frame.forms ?? []
        let latest = frame.controls ?? []
        // Scripts can add and remove controls, so the view of one can have
        // become that of another.
        for (id, view) in views {
            if fields.indices.contains(id), latest.indices.contains(id) {
                let old = fields[id], new = latest[id]
                if old.kind == new.kind && old.name == new.name && old.label == new.label && old.hasOptions(of: new) {
                    // A label can toggle the checkbox without a native button press.
                    if new.kind == "checkbox", old.checked != new.checked {
                        (view as? NSButton)?.state = new.checked ? .on : .off
                    }
                    continue
                }
            }
            view.removeFromSuperview()
            views[id] = nil
            files[id] = nil
            changedRadios[id] = nil
            chosen[id] = nil
        }
        fields = latest
        for field in fields {
            if field.kind == "select" { follow(field) }
            let pinnedField = frame.fixedLayer?.controls?[field.id]
            let pinned = pinnedField?.bounds.rect ?? .zero
            if !pinned.isEmpty, let pinnedField { fields[field.id] = pinnedField }
            let box = pinned.isEmpty ? field.bounds.rect : pinned
            if box.isEmpty {
                views[field.id]?.isHidden = true
                continue
            }
            let view = control(fields[field.id], in: box)
            view.isHidden = false
            if !pinned.isEmpty, let plane = page.tiles?.foreground {
                if view.superview !== plane { plane.addSubview(view) }
            } else if view.superview !== page {
                if let plane = page.tiles?.foreground {
                    page.addSubview(view, positioned: .below, relativeTo: plane)
                } else { page.addSubview(view) }
            }
        }
        updateKeyOrder()
    }

    // Scripts can choose from a menu too. A choice that they haven't heard of
    // yet stays until they have.
    private func follow(_ field: FormControl) {
        if page?.browser?.choiceWaits(field.id) == true { return }
        let now = field.chosen
        defer { chosen[field.id] = now }
        guard let view = views[field.id], let known = chosen[field.id], known != now else { return }
        if let popup = view as? PageSelect {
            if let index = now.first { popup.selectItem(at: index) } else { popup.select(nil) }
        } else if let button = view as? NSButton, let menu = button.menu {
            for item in menu.items { item.state = now.contains(item.tag) ? .on : .off }
            button.title = selectionTitle(menu)
        }
    }

    private func updateKeyOrder() {
        guard let page else { return }
        var last: NSView = page
        for focus in visible {
            last.nextKeyView = focus
            last = focus
        }
        last.nextKeyView = page.browser?.address
    }

    private func control(_ field: FormControl, in box: CGRect) -> NSView {
        let view = views[field.id] ?? makeView(field)
        views[field.id] = view
        (view as? NSControl)?.isEnabled = !field.disabled
        (view as? PageSelect)?.appearanceStyle = field.selectStyle
        if let button = view as? NSButton, ["submit", "reset", "button"].contains(field.kind) {
            button.isTransparent = field.pageButton == true
        }
        if let scroll = view as? PageTextArea, let text = scroll.documentView as? NSTextView,
           let style = field.textStyle, !(origin?.absoluteString == "about:settings" && field.name == "styleCSS") {
            // The page already paints the border and background around the editor.
            scroll.borderType = .noBorder
            scroll.drawsBackground = false
            text.drawsBackground = false
            text.textContainer?.lineFragmentPadding = 0
            text.textContainerInset = NSSize(width: CGFloat(style.inset), height: CGFloat(style.top ?? 0))
            text.font = style.font
            text.textColor = style.color
            text.insertionPointColor = style.color
        }
        if let input = view as? NSTextField, field.textStyle != nil || !input.isBezeled {
            let style = field.textStyle?.native == true ? nil : field.textStyle
            input.isBordered = false
            input.isBezeled = style == nil
            input.drawsBackground = style == nil
            input.font = field.textStyle?.font ?? NSFont.systemFont(ofSize: NSFont.systemFontSize)
            input.textColor = style?.color ?? .controlTextColor
            input.placeholderAttributedString = style.map { _ in
                NSAttributedString(string: field.placeholder, attributes: [.foregroundColor: NSColor.gray])
            }
            if style == nil { input.placeholderString = field.placeholder }
            if let style {
                let inset = min(box.width / 2, max(0, CGFloat(style.inset) - 2))
                let height = min(box.height, input.intrinsicContentSize.height)
                view.frame = box.insetBy(dx: inset, dy: (box.height - height) / 2)
                return view
            }
        }
        view.frame = box
        return view
    }

    private func makeView(_ f: FormControl) -> NSView {
        let view: NSView
        switch f.kind {
        case "checkbox", "radio":
            let button = NSButton(title: "", target: self, action: #selector(activate))
            button.setButtonType(f.kind == "checkbox" ? .switch : .radio)
            button.state = f.checked ? .on : .off
            view = button
        case "submit", "reset", "button":
            view = NSButton(title: f.label.isEmpty ? f.kind.capitalized : f.label,
                            target: self, action: #selector(activate))
        case "file":
            view = NSButton(title: f.multiple == true ? "Choose Files…" : "Choose File…",
                            target: self, action: #selector(activate))
        case "select" where f.multiple == true:
            let menu = NSMenu()
            menu.autoenablesItems = false
            for (index, option) in (f.options ?? []).enumerated() {
                let item = menu.addItem(withTitle: option.label, action: #selector(toggleOption), keyEquivalent: "")
                item.target = self
                item.tag = index
                item.representedObject = f.id
                item.state = option.selected == true ? .on : .off
                item.isEnabled = !option.disabled
            }
            let button = NSButton(title: selectionTitle(menu), target: self, action: #selector(activate))
            button.menu = menu
            view = button
        case "select":
            let popup = PageSelect(frame: .zero, pullsDown: false)
            popup.appearanceStyle = f.selectStyle
            popup.autoenablesItems = false
            for option in f.options ?? [] {
                let item = NSMenuItem(title: option.label, action: nil, keyEquivalent: "")
                item.isEnabled = !option.disabled
                popup.menu?.addItem(item)
            }
            popup.target = self
            popup.action = #selector(choose)
            if f.selected >= 0 { popup.selectItem(at: f.selected) } else { popup.select(nil) }
            view = popup
        case "textarea":
            let scroll = PageTextArea(frame: f.bounds.rect)
            scroll.borderType = .bezelBorder
            scroll.hasVerticalScroller = true
            let text = NSTextView(frame: CGRect(origin: .zero, size: scroll.contentSize))
            text.isVerticallyResizable = true
            text.autoresizingMask = [.width]
            text.textContainer?.widthTracksTextView = true
            scroll.documentView = text
            text.isRichText = false
            if origin?.absoluteString == "about:settings" && f.name == "styleCSS" {
                text.font = .monospacedSystemFont(ofSize: 14, weight: .regular)
                text.isAutomaticQuoteSubstitutionEnabled = false
                text.isAutomaticDashSubstitutionEnabled = false
                text.isAutomaticTextReplacementEnabled = false
                text.isAutomaticSpellingCorrectionEnabled = false
            }
            text.string = f.value
            text.delegate = self
            text.isEditable = !f.disabled && !f.readOnly
            text.setAccessibilityLabel(f.label.isEmpty ? f.name : f.label)
            view = scroll
        default:
            let input = f.kind == "password" ? NSSecureTextField() : NSTextField()
            input.stringValue = f.initialValue
            input.placeholderString = f.placeholder
            input.isEditable = !f.readOnly || ["range", "color"].contains(f.kind)
            input.usesSingleLineMode = true
            input.cell?.sendsActionOnEndEditing = false
            input.target = self
            input.action = #selector(activate)
            input.delegate = self
            view = input
        }
        if let control = view as? NSControl {
            control.tag = f.id
            control.isEnabled = !f.disabled
            control.setAccessibilityLabel(f.label.isEmpty ? (f.name.isEmpty ? f.placeholder : f.name) : f.label)
        }
        return view
    }

    private func value(_ f: FormControl) -> String? {
        if let checked = changedRadios[f.id] { return checked ? f.value : nil }
        guard let view = views[f.id] else {
            if f.kind == "checkbox" || f.kind == "radio" { return f.checked ? f.value : nil }
            return f.initialValue
        }
        if let input = view as? NSTextField { return input.stringValue }
        if let scroll = view as? NSScrollView { return (scroll.documentView as? NSTextView)?.string }
        if f.kind == "checkbox" || f.kind == "radio" { return (view as? NSButton)?.state == .on ? f.value : nil }
        return f.value
    }

    private func selectionTitle(_ menu: NSMenu) -> String {
        let titles = menu.items.filter { $0.state == .on }.map(\.title)
        return titles.isEmpty ? "Select…" : titles.joined(separator: ", ")
    }

    @objc private func toggleOption(_ item: NSMenuItem) {
        guard let id = item.representedObject as? Int, let button = views[id] as? NSButton,
              let menu = button.menu else { return }
        item.state = item.state == .on ? .off : .on
        button.title = selectionTitle(menu)
        tellChoice(id)
    }

    @objc private func choose(_ sender: NSControl) { tellChoice(sender.tag) }

    private func tellChoice(_ id: Int) {
        guard let page, !page.holdingPage, fields.indices.contains(id) else { return }
        let now = selection(fields[id])
        if origin?.absoluteString == "about:settings", fields[id].name == "feedRefresh", let index = now.first {
            page.browser?.chooseFeedRefresh(index)
            return
        }
        if origin?.absoluteString == "about:rss", fields[id].name == "feeds", let index = now.first {
            page.browser?.chooseFeed(index)
            return
        }
        if page.browser?.controlChosen(id, now) == true { chosen[id] = now }
    }

    private func chooseFiles(_ field: FormControl, button: NSButton) {
        let panel = NSOpenPanel()
        panel.allowsMultipleSelection = field.multiple == true
        let types = (field.accept ?? "").split(separator: ",").compactMap { part -> UTType? in
            let token = part.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            switch token {
            case "image/*": return .image
            case "video/*": return .movie
            case "audio/*": return .audio
            default: return token.hasPrefix(".") ? UTType(filenameExtension: String(token.dropFirst())) : UTType(mimeType: token)
            }
        }
        if !types.isEmpty { panel.allowedContentTypes = types }
        guard panel.runModal() == .OK, views[field.id] === button else { return }
        setFiles(panel.urls, for: field.id)
    }

    func setFiles(_ urls: [URL], for id: Int) {
        guard fields.indices.contains(id), fields[id].kind == "file", let button = views[id] as? NSButton else { return }
        files[id] = urls
        button.title = urls.map(\.lastPathComponent).joined(separator: ", ")
    }

    private func selection(_ field: FormControl) -> [Int] {
        if field.multiple != true {
            let index = (views[field.id] as? NSPopUpButton)?.indexOfSelectedItem ?? field.selected
            return index < 0 ? [] : [index]
        }
        if let menu = views[field.id]?.menu {
            return menu.items.filter { $0.state == .on }.map(\.tag)
        }
        return field.chosen
    }

    private func fail(_ message: String, at field: FormControl) -> Submission? {
        page?.browser?.status.stringValue = message
        if let view = views[field.id] {
            view.scrollToVisible(view.bounds)
            page?.window?.makeFirstResponder((view as? NSScrollView)?.documentView ?? view)
        }
        return nil
    }

    func submission(for sender: Int) -> Submission? {
        guard fields.indices.contains(sender) else { return nil }
        let source = fields[sender]
        guard forms.indices.contains(source.form - 1), !source.disabled else { return nil }
        let members = fields.filter { $0.form == source.form }
        let submitter = source.kind == "submit" ? source : members.first { $0.kind == "submit" }
        guard submitter?.disabled != true else { return nil }
        let form = submitter?.override ?? forms[source.form - 1]
        if form.blocked == true {
            page?.browser?.status.stringValue = "Form blocked by this page’s Content Security Policy"
            return nil
        }
        func port(_ url: URL) -> Int { url.port ?? (url.scheme == "https" ? 443 : 80) }
        guard let origin, let target = URL(string: form.action), let host = origin.host,
            target.user == nil, target.password == nil, ["http", "https"].contains(origin.scheme ?? ""),
            target.scheme == origin.scheme, target.host?.lowercased() == host.lowercased(),
            port(target) == port(origin) else {
            page?.browser?.status.stringValue = "Blocked form submission outside this page’s origin"
            return nil
        }
        if fields.contains(where: { $0.form == source.form && $0.kind == "password" }),
            form.method != "post" || origin.scheme != "https" {
            page?.browser?.status.stringValue = "Password forms require HTTPS and POST"
            return nil
        }
        let check = form.noValidate != true
        var data: [Submission.Field] = []
        var remaining = Submission.Upload.limit
        for field in members where !field.disabled {
            if ["reset", "button", "image"].contains(field.kind) || field.kind == "submit" && field.id != submitter?.id { continue }
            let name = field.name
            switch field.kind {
            case "select":
                let indices = selection(field)
                if check && field.required && (indices.isEmpty || field.placeholderOption == true && indices == [0]) {
                    return fail("Please select an option", at: field)
                }
                guard !name.isEmpty, let options = field.options else { continue }
                for i in indices where options.indices.contains(i) && !options[i].disabled {
                    data.append(.init(name: name, value: options[i].value))
                }
            case "file":
                let urls = files[field.id] ?? []
                if check && field.required && urls.isEmpty { return fail("Please choose a file", at: field) }
                guard !name.isEmpty else { continue }
                if urls.isEmpty { data.append(.init(name: name, value: "", file: .init(url: nil, size: 0, type: "application/octet-stream"))) }
                for url in urls {
                    var entry = Submission.Field(name: name, value: url.lastPathComponent)
                    if form.method == "post" && form.encoding == "multipart/form-data" {
                        do {
                            let info = try url.resourceValues(forKeys: [.isRegularFileKey, .fileSizeKey])
                            guard info.isRegularFile == true, let size = info.fileSize, size >= 0 else {
                                return fail("Choose a regular file", at: field)
                            }
                            guard size <= remaining else { return fail("Selected files exceed 100 MiB in total", at: field) }
                            remaining -= size
                            let type = UTType(filenameExtension: url.pathExtension)?.preferredMIMEType ?? "application/octet-stream"
                            entry.file = .init(url: url, size: size, type: type)
                        } catch { return fail("Could not read the selected file", at: field) }
                    }
                    data.append(entry)
                }
            default:
                let text = field.normalized(value(field))
                if check && field.kind == "radio" {
                    let radios = members.filter { $0.kind == "radio" && ($0.id == field.id || !name.isEmpty && $0.name == name) }
                    if radios.contains(where: { $0.required }) && !radios.contains(where: { value($0) != nil }) {
                        return fail("Please select an option", at: field)
                    }
                } else if check, let message = field.validationError(text) {
                    return fail(message, at: field)
                }
                if !name.isEmpty, let text { data.append(.init(name: name, value: text)) }
            }
        }
        let result = Submission(submitter: submitter?.id, form: source.form, fields: data)
        guard (try? encodeCommand(result)) != nil else { return fail("Form exceeds the 4 MiB encoded request limit", at: source) }
        return result
    }

    @objc private func activate(_ sender: NSControl) {
        guard page?.holdingPage != true, fields.indices.contains(sender.tag) else { return }
        let f = fields[sender.tag]
        if let browser = page?.browser, browser.format == "MD", f.kind == "button",
           f.name == "readerResults" || f.name == "readerAI" {
            guard !f.disabled, views[f.id] === sender, browser.displayed == browser.generation else { return }
            guard browser.navigation.readerAI != (f.name == "readerAI") else { return }
            browser.currentURL = browser.displayedURL
            browser.address.stringValue = browser.displayedURL
            browser.navigate("load", format: "MD", readerAI: f.name == "readerAI")
            return
        }
        if let browser = page?.browser, let url = origin?.absoluteString, isHelpPage(url) {
            guard browser.displayedURL == url, browser.displayed == browser.generation,
                  views[f.id] === sender, !f.disabled, f.kind == "button",
                  isHelpPage(f.name), url != f.name else { return }
            browser.openAddress(f.name)
            return
        }
        if origin?.absoluteString == "about:rss" {
            guard views[f.id] === sender, !f.disabled, f.kind == "button" else { return }
            page?.browser?.rssAction(f.name)
            return
        }
        if origin?.absoluteString == "about:favourites" || origin?.absoluteString == "about:history" {
            guard views[f.id] === sender, !f.disabled,
                  let query = fields.first(where: { $0.name == "query" }),
                  let input = views[query.id] as? NSTextField else { return }
            page?.browser?.libraryAction(f.name, query: input.stringValue)
            return
        }
        if origin?.absoluteString == "about:settings" {
            guard views[f.id] === sender, !f.disabled else { return }
            func editor(_ name: String) -> NSTextView? {
                guard let scroll = view(named: name) as? NSScrollView else { return nil }
                return scroll.documentView as? NSTextView
            }
            if f.name.hasPrefix("style") {
                guard let css = editor("styleCSS") else { return }
                let address = view(named: "styleAddress") as? NSTextField
                let saved = view(named: "savedStyles") as? NSPopUpButton
                page?.browser?.editStyles(f.name, css: css, address: address, selected: saved?.titleOfSelectedItem)
            } else if ["userAgent", "applyAgent", "resetAgent"].contains(f.name) {
                guard let agent = fields.first(where: { $0.name == "userAgent" }),
                      let input = views[agent.id] as? NSTextField else { return }
                page?.browser?.applyUserAgent(input, reset: f.name == "resetAgent")
            } else if f.name == "applyRules" || f.name == "resetRules" {
                guard let deny = editor("denyRules"), let allow = editor("challengeHosts") else { return }
                page?.browser?.applyRules(deny: deny, allow: allow, reset: f.name == "resetRules")
            } else if f.name == "cookieQuery" || f.name == "filterCookies" {
                guard let query = fields.first(where: { $0.name == "cookieQuery" }),
                      let input = views[query.id] as? NSTextField else { return }
                page?.browser?.filterCookies(input.stringValue)
            } else if let button = sender as? NSButton {
                page?.browser?.applySetting(f.name, button: button)
            }
            return
        }
        if f.kind == "file", let button = sender as? NSButton {
            chooseFiles(f, button: button)
            return
        }
        if f.kind == "select" {
            sender.menu?.popUp(positioning: nil, at: NSPoint(x: 0, y: sender.bounds.maxY), in: sender)
            return
        }
        if f.kind == "radio" {
            guard !f.name.isEmpty else { return }
            for other in fields where other.form == f.form && other.kind == "radio" && other.name == f.name {
                changedRadios[other.id] = other.id == f.id
                (views[other.id] as? NSButton)?.state = other.id == f.id ? .on : .off
            }
            page?.browser?.controlClicked(f.id) { _ in }
            return
        }
        if f.kind == "checkbox" {
            page?.browser?.nativeFormClick(f.id)
            return
        }
        // The page's scripts hear of a button first, and can deal with it.
        if ["submit", "reset", "button"].contains(f.kind), let browser = page?.browser {
            let submits = f.kind != "button" && f.form > 0
            browser.clicked(sender, then: submits ? { [weak self] in self?.apply(f) } : nil)
            return
        }
        handleReturn(f)
    }

    // Scripts hear Return first and can stop the submission.
    private func handleReturn(_ f: FormControl) {
        guard let browser = page?.browser else { return apply(f) }
        browser.controlClicked(f.id) { [weak self] stopped in
            if !stopped { self?.apply(f) }
        }
    }

    // What a form does for a button, or for the return key in one of its fields.
    private func apply(_ f: FormControl) {
        guard fields.indices.contains(f.id), fields[f.id].kind == f.kind else { return }
        if f.kind == "reset" {
            for field in fields where field.form == f.form {
                files[field.id] = nil
                changedRadios[field.id] = nil
                chosen[field.id] = field.chosen
                guard let old = views[field.id] else { continue }
                views[field.id] = nil
                let fresh = control(field, in: field.bounds.rect)
                fresh.isHidden = old.isHidden
                old.superview?.replaceSubview(old, with: fresh)
            }
            updateKeyOrder()
            page?.updateReadingOrder()
            page?.browser?.formReset(f.id)
            return
        }
        guard let browser = page?.browser, let data = submission(for: f.id) else { return }
        let form = data.submitter.flatMap { fields[$0].override } ?? forms[data.form - 1]
        if f.kind == "textarea" && (fields[f.id].searchArea != true || form.method != "get") { return }
        guard !form.action.isEmpty, ["get", "post"].contains(form.method) else {
            browser.status.stringValue = "Unsupported form destination or encoding"
            return
        }
        browser.sendForm(data, to: form.action)
    }
}

extension FormViews: NSTextFieldDelegate, NSTextViewDelegate {
    private func textArea(_ text: NSTextView) -> FormControl? {
        guard let area = text.enclosingScrollView as? PageTextArea,
              let id = views.first(where: { $0.value === area })?.key, fields.indices.contains(id) else { return nil }
        return fields[id]
    }

    func textDidChange(_ notification: Notification) {
        guard let text = notification.object as? NSTextView, let field = textArea(text) else { return }
        page?.browser?.controlTyped(field.id, text.string)
    }

    func textView(_ text: NSTextView, doCommandBy command: Selector) -> Bool {
        guard command == #selector(NSResponder.insertNewline(_:)), !text.hasMarkedText(),
              (NSApp.currentEvent?.modifierFlags ?? []).intersection([.shift, .option, .control, .command]).isEmpty,
              page?.holdingPage != true, let field = textArea(text), field.searchArea == true,
              field.kind == "textarea", forms.indices.contains(field.form - 1),
              !field.disabled, !field.readOnly else { return false }
        let button = fields.first { $0.form == field.form && $0.kind == "submit" }
        guard button?.disabled != true, (button?.override?.method ?? forms[field.form - 1].method) == "get" else { return false }
        handleReturn(field)
        return true
    }

    func controlTextDidChange(_ obj: Notification) {
        guard let input = obj.object as? NSTextField, fields.indices.contains(input.tag), views[input.tag] === input else { return }
        page?.browser?.controlTyped(input.tag, input.stringValue)
    }
}

extension FormViews {
    // Native controls are sibling views above the page tiles. Draw each into
    // the matching plane so fixed content can still cover document fields.
    func paintControls(_ frame: Frame, tile: TileRequest, data: inout Data) throws {
        guard let fields = frame.controls, !fields.isEmpty else { return }
        let area = tile.css.rect
        let scale = CGFloat(tile.scale)
        let width = Int(tile.pixels.rect.width), height = Int(tile.pixels.rect.height)
        var visible: [NSView] = []
        for field in fields {
            let pinnedField = frame.fixedLayer?.controls?[field.id]
            let pinned = pinnedField?.bounds.rect ?? .zero
            let box = pinned.isEmpty ? field.bounds.rect : pinned
            guard (tile.layer == "fixed") == !pinned.isEmpty, box.intersects(area), !box.isEmpty else { continue }
            if views.isEmpty { _ = NSApplication.shared }
            visible.append(control(pinned.isEmpty ? field : (pinnedField ?? field), in: box))
        }
        if visible.isEmpty { return }
        try data.withUnsafeMutableBytes { (bytes: UnsafeMutableRawBufferPointer) in
            guard let context = CGContext(data: bytes.baseAddress, width: width, height: height,
                    bitsPerComponent: 8, bytesPerRow: 4 * width, space: CGColorSpaceCreateDeviceRGB(),
                    bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else {
                throw CocoaError(.fileWriteUnknown)
            }
            context.scaleBy(x: scale, y: scale)
            for view in visible {
                context.saveGState()
                let box = view.frame
                context.translateBy(x: box.minX - area.minX, y: area.maxY - box.maxY)
                let graphics = NSGraphicsContext(cgContext: context, flipped: false)
                view.displayIgnoringOpacity(view.bounds, in: graphics)
                context.restoreGState()
            }
        }
    }
}
