import AppKit

struct PageImages: Decodable, Sendable {
    struct Row: Decodable, Sendable {
        let address, alt: String
        let width, height: Int
        let pixels: Data
    }
    let rows: [Row]
    let total: Int
}

extension Browser {
    func showImages(start: Int = 0) {
        guard displayed == generation, !scroll.holdingPage, scroll.documentView is PageView else {
            showResult("Page images", "No page images available.")
            return
        }
        showResult("Page images", "Reading loaded images…")
        let request = Request(node: start, generation: generation, type: "images", url: "", width: 0, scale: 1)
        Task { [weak self, weak panel = commandPanel, engine] in
            let response = try? await engine.load(request)
            guard let self, let panel, panel.superview != nil, commandPanel === panel,
                  displayed == request.generation, generation == displayed else { return }
            guard case .images(let images) = response else {
                showResult("Page images", "Couldn’t read images on this page.")
                return
            }
            if images.rows.isEmpty {
                if start > 0 { showImages() }
                else { showResult("Page images", "No images loaded on this page.") }
                return
            }
            showPanel("Page images", body: ImageList(browser: self, images: images, start: start))
        }
    }
}

final class ImageList: NSStackView {
    private weak var browser: Browser?
    private let source: Int
    private let images: PageImages

    init(browser: Browser, images: PageImages, start: Int) {
        self.browser = browser
        source = browser.generation
        self.images = images
        super.init(frame: .zero)
        orientation = .vertical
        alignment = .width
        spacing = 8
        let width = widthAnchor.constraint(equalToConstant: 440)
        width.priority = .defaultHigh
        width.isActive = true
        for (index, row) in images.rows.enumerated() {
            let title = row.alt.isEmpty ? (row.address.isEmpty ? "Embedded image" : row.address) : row.alt
            let button = NSButton(title: "", target: self, action: #selector(openImage))
            button.tag = index
            button.isBordered = false
            button.imagePosition = .imageOnly
            button.imageScaling = .scaleProportionallyDown
            button.setAccessibilityLabel(title)
            button.toolTip = row.address.isEmpty ? nil : row.address
            button.isEnabled = SavedPages.webPage(row.address)
            button.refusesFirstResponder = !button.isEnabled
            if row.pixels.count == 160 * 96 * 4, let picture = try? rgbaImage(row.pixels, width: 160, height: 96) {
                button.image = NSImage(cgImage: picture, size: NSSize(width: 80, height: 48))
            }
            button.widthAnchor.constraint(equalToConstant: 80).isActive = true
            button.heightAnchor.constraint(equalToConstant: 48).isActive = true
            let label = NSTextField(labelWithString: title)
            label.lineBreakMode = .byTruncatingMiddle
            label.toolTip = button.toolTip
            label.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
            let size = NSTextField(labelWithString: "\(row.width) × \(row.height)")
            size.textColor = .secondaryLabelColor
            let text = NSStackView(views: [label, size])
            text.orientation = .vertical
            text.alignment = .leading
            text.spacing = 2
            addArrangedSubview(NSStackView(views: [button, text, NSView()]))
        }
        let end = start + images.rows.count
        let footer = NSStackView(views: [NSTextField(labelWithString: "\(start + 1)–\(end) of \(images.total)"), NSView()])
        for (title, offset) in [("Previous", max(0, start - 5)), ("Next", end)] where offset != start && offset < images.total {
            let button = NSButton(title: title, target: self, action: #selector(movePage))
            button.tag = offset
            footer.addArrangedSubview(button)
        }
        addArrangedSubview(footer)
    }

    required init?(coder: NSCoder) { fatalError() }

    @objc private func movePage(_ sender: NSButton) {
        guard browser?.commandPanel?.body === self, browser?.generation == source else { return }
        browser?.showImages(start: sender.tag)
    }

    @objc private func openImage(_ sender: NSButton) {
        guard let browser, browser.commandPanel?.body === self, browser.generation == source,
              browser.displayed == source, images.rows.indices.contains(sender.tag) else { return }
        let address = images.rows[sender.tag].address
        if SavedPages.webPage(address) { browser.follow(address) }
    }
}
