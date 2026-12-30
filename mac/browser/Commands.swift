import AppKit

enum BrowserCommand: String, CaseIterable {
    case help, cookies, count, favourites, history, images, links, remind, settings

    static let displayOrder = [BrowserCommand.help] + allCases.filter { $0 != .help }.sorted { $0.rawValue < $1.rawValue }

    var name: String { "!" + rawValue }

    var summary: String {
        switch self {
        case .help: "List commands"
        case .cookies: "Manage cookies"
        case .count: "Count paragraphs, words and letters"
        case .favourites: "Show saved sites"
        case .settings: "Open settings"
        case .history: "Search browsing history"
        case .images: "Browse loaded images"
        case .remind: "Remind me about this page"
        case .links: "List links on this page"
        }
    }

    var usage: String {
        switch self {
        case .help, .cookies, .favourites, .history, .images, .settings: "\(name) — \(summary)."
        case .count: "\(name) — \(summary) for the selection or page."
        case .remind: "Try !remind 2h Read this or !remind to see pending reminders."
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

extension Browser {
    func runCommand(_ input: String) -> Bool {
        let line = input.trimmingCharacters(in: .whitespacesAndNewlines)
        guard line.hasPrefix("!") else { return false }
        let parts = line.split(maxSplits: 1, whereSeparator: \.isWhitespace)
        let filter = parts.count == 2 ? parts[1].trimmingCharacters(in: .whitespaces) : ""
        suggestions.dismiss()
        commandPanel?.dismiss()
        window.makeFirstResponder(scroll.documentView)
        address.stringValue = currentURL
        guard let command = BrowserCommand(rawValue: parts[0].dropFirst().lowercased()) else {
            showResult("Unknown command", "Try !help to see all commands.")
            return true
        }
        guard filter.isEmpty || command == .links || command == .remind else {
            showResult("Usage", command.usage)
            return true
        }
        let view = (scroll.documentView as? PageView).flatMap { $0.isHidden ? nil : $0 }
        let plain = scroll.documentView as? NSTextView
        switch command {
        case .cookies, .settings:
            owner?.openSettings(from: self, cookies: command == .cookies)
        case .favourites:
            showFavourites()
        case .history:
            openAddress("about:history")
        case .help:
            showPanel("Commands", body: CommandHelp(browser: self))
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
        case .images:
            showImages()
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
