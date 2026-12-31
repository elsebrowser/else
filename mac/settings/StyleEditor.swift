import AppKit

// Each Settings tab keeps its own selection and unsaved edits.
struct StyleEditor {
    enum Mode: String { case all, site, markdown }
    var mode = Mode.all
    var site = ""
    var drafts: [Mode: String] = [:]

    @MainActor
    func populate(_ settings: inout Request.Settings, from app: Application) {
        settings.styleMode = mode.rawValue
        switch mode {
        case .markdown:
            settings.styleCSS = drafts[mode] ?? app.readerCSS
        case .all:
            settings.styleCSS = drafts[mode] ?? app.webStyles[""]
        case .site:
            let styles = app.webStyles
            settings.styleSite = site
            settings.styleSites = styles.keys.filter { !$0.isEmpty }.sorted()
            settings.styleCSS = drafts[mode] ?? (site.isEmpty ? nil : styles[site])
        }
    }

    static func scope(_ input: String) -> String? {
        let text = input.trimmingCharacters(in: .whitespacesAndNewlines)
        let address = text.contains("://") ? text : "https://" + text
        guard let url = URL(string: address), let host = DomainSettings.domain(for: address),
              let path = URLComponents(url: url, resolvingAgainstBaseURL: false)?.percentEncodedPath
        else { return nil }
        return host + path
    }
}

extension Browser {
    func editStyles(_ action: String, css: NSTextView, address: NSTextField?, selected: String?) {
        guard displayed == generation, displayedURL == "else:settings", let owner else { return }
        let mode = styleEditor.mode
        switch action {
        case "styleLinks":
            let example = "a { text-decoration: underline !important; }"
            if !css.string.contains(example) {
                css.string += (css.string.isEmpty ? "" : "\n\n") + example
            }
            return
        case "styleGoogle":
            let google = "www.google.com/search"
            let existing = address?.stringValue == google ? css.string : owner.webStyles[google] ?? ""
            address?.stringValue = google
            let example = """
            #tads, #tadsb, #bottomads {
              display: none !important;
            }

            #search a {
              text-decoration: underline !important;
            }
            """
            css.string = existing.contains(example) ? existing : (existing.isEmpty ? "" : existing + "\n\n") + example
            return
        case "styleAll", "styleSite", "styleMarkdown":
            let next: StyleEditor.Mode = action == "styleSite" ? .site : action == "styleAll" ? .all : .markdown
            guard mode != next else { return }
            guard let encoded = try? JSONEncoder().encode(css.string), encoded.count <= 1 << 20,
                  (address?.stringValue.utf8.count ?? 0) <= 1 << 20 else {
                status.stringValue = "Reduce this stylesheet to 1 MiB or less before switching."
                return
            }
            if let address { styleEditor.site = address.stringValue }
            if css.string != elsePages.displayedSettings?.styleCSS || mode == .site {
                styleEditor.drafts[mode] = css.string
            }
            styleEditor.mode = next
        case "styleEdit", "styleNew":
            styleEditor.site = action == "styleEdit" ? selected ?? "" : ""
            styleEditor.drafts[.site] = nil
        case "styleSave", "styleReset":
            let reset = action == "styleReset"
            let value: String? = reset ? nil : css.string
            // History requests may carry both the preferences and an editor.
            // Leave room in the 4 MiB request for the rest of the settings.
            if mode == .markdown {
                guard let encoded = try? JSONEncoder().encode(value), encoded.count <= 1 << 20 else {
                    status.stringValue = "Reduce the Markdown stylesheet to 1 MiB or less when encoded."
                    return
                }
                owner.readerCSS = value
            } else {
                var styles = owner.webStyles
                var key = ""
                if mode == .site {
                    if reset {
                        // Clear a new draft without deleting a saved stylesheet
                        // just because its address was typed into the field.
                        guard styles[styleEditor.site] != nil, !styleEditor.site.isEmpty,
                              address?.stringValue == styleEditor.site else {
                            styleEditor.site = ""
                            styleEditor.drafts[.site] = nil
                            navigate("reload", restore: sessionTab)
                            return
                        }
                        key = styleEditor.site
                    } else {
                        guard let scope = StyleEditor.scope(address?.stringValue ?? "") else {
                            status.stringValue = "Enter a website and optional path, such as example.com/news."
                            return
                        }
                        key = scope
                    }
                }
                styles[key] = value
                if let error = owner.saveWebStyles(styles) {
                    status.stringValue = error
                    return
                }
                if mode == .site { styleEditor.site = reset ? "" : key }
            }
            styleEditor.drafts[mode] = nil
            if !reset && mode != .site {
                elsePages.displayedSettings?.styleCSS = value
                owner.refreshSettings()
                status.stringValue = mode == .markdown ? "Stylesheet saved. Reopen the Markdown view." : "Stylesheet saved. Reload open pages."
                return
            }
            navigate("reload", restore: sessionTab)
            owner.refreshSettings()
            return
        default: return
        }
        navigate("reload", restore: sessionTab)
    }
}

extension Application {
    func saveWebStyles(_ styles: [String: String]) -> String? {
        // The native saved-site menu is a single HTML select.
        guard styles.count - (styles[""] == nil ? 0 : 1) <= 4096 else {
            return "The saved website menu holds up to 4,096 sites."
        }
        guard let encoded = try? JSONEncoder().encode(styles), encoded.count <= 1 << 20 else {
            return "Reduce the combined website stylesheets to 1 MiB or less when encoded."
        }
        webStyles = styles
        return nil
    }
}
