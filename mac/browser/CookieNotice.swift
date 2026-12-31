import AppKit

extension Browser {
    func addCookieMenu(to menu: NSMenu) {
        guard !menu.items.contains(where: { $0.action == #selector(showCookieNotice(_:)) }),
              displayed == generation, displayedURL.hasPrefix("https://"),
              owner?.cookieOptOut == true || cookieOutcome != nil else { return }
        let label = switch cookieOutcome {
        case "hidden": "Notice hidden · No choice sent"
        case "rejected": "Optional cookies rejected"
        case "attempted": "Rejection unconfirmed"
        default: "Cookie notices"
        }
        if !menu.items.isEmpty { menu.addItem(.separator()) }
        menu.addItem(withTitle: label, action: nil, keyEquivalent: "")
        let item = menu.addItem(withTitle: "Show cookie notice", action: #selector(showCookieNotice(_:)), keyEquivalent: "")
        item.target = self
        item.representedObject = generation
    }

    @objc func showCookieNotice(_ item: NSMenuItem) {
        guard item.representedObject as? Int == generation, displayed == generation,
              let host = URL(string: displayedURL)?.host?.lowercased() else { return }
        cookiePause = host
        if cookieOutcome == "hidden" {
            render(force: true)
        } else {
            showResult("Automatic choices paused for \(host) in this tab",
                       "Use the site’s cookie settings to review or change a saved choice. Reloading won’t undo it.")
        }
    }
}
