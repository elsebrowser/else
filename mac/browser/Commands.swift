import AppKit

enum BrowserCommand: String, CaseIterable {
    case help, bug, cert, cookies, count, css, favourites, history, images, links, network, remind, rss, settings, tabs

    static let displayOrder = [BrowserCommand.help] + allCases.filter { $0 != .help }.sorted { $0.rawValue < $1.rawValue }

    var name: String { "!" + rawValue }

    var summary: String {
        switch self {
        case .help: "Open the Else manual"
        case .bug: "Report a bug"
        case .cert: "Show the page certificate"
        case .cookies: "Manage cookies"
        case .css: "Edit CSS for this website"
        case .count: "Count paragraphs, words and letters"
        case .favourites: "Show saved sites"
        case .rss: "Read saved feeds"
        case .settings: "Open settings"
        case .history: "Search browsing history"
        case .images: "Browse loaded images"
        case .network: "View and change domain blocking"
        case .remind: "Remind me about this page"
        case .tabs: "Search open tabs"
        case .links: "List links on this page"
        }
    }

    var usage: String {
        switch self {
        case .help, .bug, .cert, .cookies, .css, .favourites, .history, .images, .rss, .settings: "\(name) — \(summary)."
        case .count: "\(name) — \(summary) for the selection or page."
        case .remind: "Try !remind 2h Read this or !remind to see pending reminders."
        case .network: "\(name) [filter] — \(summary)."
        case .tabs: "\(name) [filter] — \(summary). Try !tabs github."
        case .links: "\(name) [filter] — \(summary). Try !links github.com."
        }
    }

    static func statistics(_ text: String) -> String {
        var words = 0
        text.enumerateSubstrings(in: text.startIndex..<text.endIndex, options: [.byWords, .substringNotRequired]) { _, _, _, _ in
            words += 1
        }
        let paragraphs = text.split(whereSeparator: \.isNewline).count { line in
            line.contains { !$0.isWhitespace }
        }
        let letters = text.count(where: \.isLetter)
        let characters = text.count
        let minutes = (words + 199) / 200
        func quantity(_ count: Int, _ unit: String) -> String {
            "\(count) \(unit)\(count == 1 ? "" : "s")"
        }
        return [quantity(paragraphs, "paragraph"), quantity(words, "word"), quantity(letters, "letter")].joined(separator: " · ")
            + "\n" + quantity(characters, "character") + " · \(minutes) min read"
    }
}

extension PageCertificate {
    func details(host: String) -> String {
        var lines = [host]
        if !subject.isEmpty && subject != host { lines.append("Issued to  " + pageTitle(subject)) }
        lines += ["Issued by  " + pageTitle(issuer), "Valid from  " + validFrom, "Valid until  " + validUntil,
                  "", "SHA-256 fingerprint", String(fingerprint.prefix(32)), String(fingerprint.dropFirst(32))]
        return lines.joined(separator: "\n")
    }
}

extension Browser {
    private var pageCertificate: PageCertificate? {
        guard displayed >= 0, displayedURL.hasPrefix("https://") else { return nil }
        return document.certificate
    }

    func updateAddressBar() {
        let value = address.currentEditor()?.string ?? address.stringValue
        // Keep the lock in place while editing or waiting for the next page.
        updateScriptButton(controls.bar.scripts, addressMatches: value == displayedURL)
        controls.bar.update(secure: pageCertificate != nil)
        controls.bar.lock.isEnabled = displayed == generation && value == displayedURL
    }

    @objc func showCertificate() {
        suggestions.dismiss()
        guard displayed == generation, let cert = pageCertificate, let host = URL(string: displayedURL)?.host else {
            showResult("Certificate", "No certificate is available for this page.")
            return
        }
        let label = NSTextField(wrappingLabelWithString: cert.details(host: host))
        label.font = .browserText(13)
        label.isSelectable = true
        label.preferredMaxLayoutWidth = 360
        showPanel("HTTPS certificate", body: label)
    }

    @objc func showTabs(_ sender: Any) { submitAddress("!tabs") }

    func runCommand(_ input: String) -> Bool {
        let line = input.trimmingCharacters(in: .whitespacesAndNewlines)
        if line.lowercased() == "else:tabs" { return runCommand("!tabs") }
        guard line.hasPrefix("!") else { return false }
        let parts = line.split(maxSplits: 1, whereSeparator: \.isWhitespace)
        let filter = parts.count == 2 ? parts[1].trimmingCharacters(in: .whitespaces) : ""
        suggestions.dismiss()
        commandPanel?.dismiss()
        window.makeFirstResponder(scroll.documentView)
        address.stringValue = currentURL
        guard let command = BrowserCommand(rawValue: parts[0].dropFirst().lowercased()) else {
            showResult("Unknown command", "Try !help to open the manual.")
            return true
        }
        guard filter.isEmpty || command == .network || command == .links || command == .tabs || command == .remind else {
            showResult("Usage", command.usage)
            return true
        }
        let view = (scroll.documentView as? PageView).flatMap { $0.isHidden ? nil : $0 }
        let plain = scroll.documentView as? NSTextView
        switch command {
        case .bug:
            reportBug()
        case .cert:
            showCertificate()
        case .cookies, .settings:
            owner?.openSettings(from: self, cookies: command == .cookies)
        case .rss:
            openAddress("else:rss")
        case .favourites:
            showFavourites()
        case .history:
            openAddress("else:history")
        case .help:
            guard let owner else { openAddress("else:help"); break }
            let tab = owner.makeBrowser(isPrivate: isPrivate)
            tab.address.stringValue = "else:help"
            tab.show(tabOf: window)
        case .css:
            guard displayed == generation, displayedError == nil, view != nil, showingHTML,
                  !scroll.holdingPage, let host = DomainSettings.domain(for: displayedURL), let owner else {
                showResult("Website CSS", "Open a website in HTML view to edit its CSS.")
                return true
            }
            let editor = SiteStylePanel(browser: self, host: host, css: owner.webStyles[host] ?? "")
            showPanel("CSS · " + host, body: editor)
            window.makeFirstResponder(editor.text)
        case .count:
            guard !scroll.holdingPage, displayedError == nil, view != nil || plain != nil else {
                showResult("No page to count", "Open a page and try !count again.")
                return true
            }
            let selected = view?.hasSelection ?? ((plain?.selectedRange().length ?? 0) > 0)
            let text = view?.countableText ?? plain.map {
                selected ? ($0.string as NSString).substring(with: $0.selectedRange()) : $0.string
            } ?? ""
            showResult(selected ? "Selection" : "Entire page", BrowserCommand.statistics(text))
        case .remind:
            remind(filter)
        case .network:
            showNetwork(filter)
        case .images:
            showImages()
        case .tabs:
            showPanel(isPrivate ? "Private Tabs" : "Open Tabs", body: CommandList(browser: self, filter: filter))
        case .links:
            guard !scroll.holdingPage, let view, displayed == generation else {
                showResult("Page links", "No page links available.")
                return true
            }
            var seen = Set<String>()
            let links = view.links.compactMap { run -> SavedPages.Entry? in
                guard run.inert != true, !run.Text.isEmpty, seen.insert(run.Text).inserted else { return nil }
                return .init(title: "", address: run.Text)
            }
            if links.isEmpty {
                showResult("Page links", "No links on this page.")
            } else {
                showPanel("Page links", body: CommandList(browser: self, links: links, filter: filter))
            }
        }
        return true
    }
}
