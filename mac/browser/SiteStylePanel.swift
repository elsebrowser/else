import AppKit

extension NSTextView {
    func configureForCSS() {
        font = .monospacedSystemFont(ofSize: 14, weight: .regular)
        isAutomaticQuoteSubstitutionEnabled = false
        isAutomaticDashSubstitutionEnabled = false
        isAutomaticTextReplacementEnabled = false
        isAutomaticSpellingCorrectionEnabled = false
    }
}

final class SiteStylePanel: NSView, NSTextViewDelegate {
    private weak var browser: Browser?
    private let host: String
    private var pending: Task<Void, Never>?
    private let note = NSTextField(wrappingLabelWithString: "Changes save automatically. Use !important to override page styles.")
    let text = NSTextView()

    init(browser: Browser, host: String, css: String) {
        self.browser = browser
        self.host = host
        super.init(frame: .zero)
        let scroll = NSScrollView(frame: CGRect(x: 0, y: 0, width: 460, height: 160))
        scroll.hasVerticalScroller = true
        scroll.borderType = .bezelBorder
        text.frame.size = scroll.contentSize
        text.isRichText = false
        text.configureForCSS()
        text.allowsUndo = true
        text.isVerticallyResizable = true
        text.autoresizingMask = [.width]
        text.textContainer?.widthTracksTextView = true
        text.textContainerInset = NSSize(width: 4, height: 6)
        text.setAccessibilityLabel("CSS for " + host)
        text.string = css
        text.delegate = self
        scroll.documentView = text
        note.font = .systemFont(ofSize: 12)
        note.textColor = .secondaryLabelColor
        for view in [scroll, note] {
            view.translatesAutoresizingMaskIntoConstraints = false
            addSubview(view)
        }
        let width = widthAnchor.constraint(equalToConstant: 460)
        let height = scroll.heightAnchor.constraint(equalToConstant: 160)
        width.priority = .defaultHigh
        height.priority = .defaultHigh
        NSLayoutConstraint.activate([
            width, height, scroll.topAnchor.constraint(equalTo: topAnchor),
            scroll.leadingAnchor.constraint(equalTo: leadingAnchor),
            scroll.trailingAnchor.constraint(equalTo: trailingAnchor),
            note.topAnchor.constraint(equalTo: scroll.bottomAnchor, constant: 6),
            note.leadingAnchor.constraint(equalTo: leadingAnchor),
            note.trailingAnchor.constraint(equalTo: trailingAnchor),
            note.bottomAnchor.constraint(equalTo: bottomAnchor),
        ])
    }

    required init?(coder: NSCoder) { fatalError() }

    func textDidChange(_ notification: Notification) {
        pending?.cancel()
        note.stringValue = "Saving…"
        pending = Task { [weak self] in
            do { try await Task.sleep(for: .milliseconds(180)) } catch { return }
            self?.flush()
        }
    }

    func flush() {
        guard let pending, let browser, let owner = browser.owner else { return }
        pending.cancel()
        self.pending = nil
        var styles = owner.webStyles
        let empty = text.string.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        styles[host] = empty ? nil : text.string
        if let error = owner.saveWebStyles(styles) {
            note.stringValue = "Unsaved. " + error
            return
        }
        note.stringValue = empty ? "Website CSS removed." : "Saved for this website. Use !important to override page styles."
        if browser.displayed == browser.generation, DomainSettings.domain(for: browser.displayedURL) == host {
            browser.styleUpdatePending = true
            browser.render(force: true)
        }
        owner.refreshSettings()
    }
}
