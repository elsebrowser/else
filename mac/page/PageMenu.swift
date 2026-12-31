import AppKit
import ImageIO

extension PageView {
    private enum Command {
        case open(String), address(String), image(Request, save: Bool)
    }

    func contextMenu(at point: NSPoint) -> NSMenu? {
        guard let browser, browser.displayed == browser.generation,
              browser.scroll.documentView === self, !browser.scroll.holdingPage else { return nil }
        let menu = NSMenu()
        menu.autoenablesItems = false
        func add(_ title: String, _ action: Selector, target: AnyObject, enabled: Bool = true) {
            let item = menu.addItem(withTitle: title, action: action, keyEquivalent: "")
            item.target = target
            item.isEnabled = enabled
        }
        func command(_ title: String, _ value: Command) {
            add(title, #selector(performCommand(_:)), target: self)
            menu.items.last?.representedObject = value
        }

        if let index = linkIndex(at: point) {
            let url = links[index].Text
            command("Open Link in New Tab", .open(url))
            command("Copy Link Address", .address(url))
            menu.addItem(.separator())
        }
        if let layout = tiles?.layoutInfo,
           imageRegions.contains(where: { $0.rect.contains(point) }) ||
               fixedImageRegions.contains(where: { $0.rect.contains(foregroundPoint(point)) }),
           let pointer = browser.pointer(on: self, at: convert(point, to: nil)) {
            let request = Request(pointer: pointer, layoutID: layout.id, generation: browser.generation,
                                  type: "imagePixels", url: "", width: 0, scale: 1)
            command("Copy Image", .image(request, save: false))
            command("Save Image to Downloads", .image(request, save: true))
            menu.addItem(.separator())
        }
        add("Copy", #selector(copy(_:)), target: self, enabled: hasSelection)
        add("Select All", #selector(selectAll(_:)), target: self, enabled: text.string.length > 0)
        menu.addItem(.separator())
        add("Back", #selector(Browser.back(_:)), target: browser, enabled: browser.button("Back")?.isEnabled == true)
        add("Forward", #selector(Browser.forward(_:)), target: browser, enabled: browser.button("Forward")?.isEnabled == true)
        add("Reload", #selector(Browser.reload(_:)), target: browser)
        return menu
    }

    @objc private func performCommand(_ item: NSMenuItem) {
        guard let browser, browser.scroll.documentView === self, browser.displayed == browser.generation,
              let command = item.representedObject as? Command else { return }
        switch command {
        case .open(let url):
            browser.follow(url, inNewTab: true)
        case .address(let url):
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString(url, forType: .string)
        case .image(let request, let save):
            Task {
                do {
                    guard case .rgba(let pixels, let frame) = try await browser.engine.load(request)
                    else { throw CocoaError(.fileReadCorruptFile) }
                    let width = frame.width, height = frame.height
                    let png = try await Task.detached {
                        try imagePNG(pixels, width: width, height: height)
                    }.value
                    if save {
                        let file = try await Task.detached {
                            let download = Download(id: 0, suggestion: "Image.png")
                            download.append(png)
                            return try download.finish()
                        }.value
                        browser.status.stringValue = "Saved to Downloads · " + file.lastPathComponent
                    } else {
                        NSPasteboard.general.clearContents()
                        NSPasteboard.general.setData(png, forType: .png)
                    }
                } catch {
                    browser.status.stringValue = save ? "Couldn’t save image" : "Couldn’t copy image"
                }
            }
        }
    }
}

private func imagePNG(_ pixels: Data, width: Int, height: Int) throws -> Data {
    let image = try rgbaImage(pixels, width: width, height: height)
    let data = NSMutableData()
    guard let output = CGImageDestinationCreateWithData(data, "public.png" as CFString, 1, nil)
    else { throw CocoaError(.fileWriteUnknown) }
    CGImageDestinationAddImage(output, image, nil)
    guard CGImageDestinationFinalize(output) else { throw CocoaError(.fileWriteUnknown) }
    return data as Data
}
