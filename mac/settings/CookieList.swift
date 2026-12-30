import AppKit

// Created only while the user is inspecting cookies. Keep the full list and
// removal identities here, sending just the visible metadata to the renderer.
@MainActor
final class CookieList {
    private struct Entry: Sendable {
        let id = UUID().uuidString
        let info: CookieInfo
        let expires: Int64?
        var tab: ObjectIdentifier?
        var tabNumber: Int?
        var site: String { String(info.origin.dropFirst("https://".count)) }

        var row: Request.CookiePage.Row {
            let storage: String
            if let expires {
                let date = Date(timeIntervalSince1970: Double(expires) / 1000)
                storage = "Saved · Expires " + date.formatted(date: .numeric, time: .shortened)
            } else {
                storage = "Session · Tab \(tabNumber ?? 0)"
            }
            return .init(id: id, site: site, name: info.name, storage: storage, domain: info.domain,
                         path: info.path, httpOnly: info.httpOnly, strict: info.strict)
        }
    }

    private var entries: [Entry] = []
    private var query = ""
    private var start = 0
    private let size = 20
    private var issue = ""
    private var task: Task<Void, Never>?

    deinit { task?.cancel() }

    func clear() {
        task?.cancel()
        task = nil
        entries = []
        issue = ""
        filter("")
    }

    func filter(_ text: String) {
        query = text.trimmingCharacters(in: .whitespacesAndNewlines)
        start = 0
    }

    func move(_ direction: Int) { start = max(0, start + direction * size) }

    func page(allowed: Bool) -> Request.CookiePage {
        let matches = query.isEmpty ? entries : entries.filter {
            $0.site.localizedCaseInsensitiveContains(query) || $0.info.name.localizedCaseInsensitiveContains(query)
        }
        start = min(start, max(0, matches.count - 1) / size * size)
        let end = min(start + size, matches.count)
        let status: String
        if task != nil { status = "Loading cookies…" }
        else if entries.isEmpty { status = "No cookies" }
        else if matches.isEmpty { status = "No matching cookies" }
        else { status = "\(start + 1)–\(end) of \(matches.count) · Values are hidden" }
        return .init(allowed: allowed, previous: start > 0, next: end < matches.count,
                     query: query, status: status, issue: issue, rows: matches[start..<end].map(\.row))
    }

    func load(_ app: Application, in browser: Browser) {
        guard app.allowCookies else { clear(); return }
        task?.cancel()
        let store = app.cookieStore
        let sources = app.browsers.enumerated().compactMap { index, tab -> (Int, ObjectIdentifier, Engine)? in
            guard !tab.isPrivate, tab.engine.processID != nil else { return nil }
            return (index + 1, ObjectIdentifier(tab), tab.engine)
        }
        task = Task { [weak self, weak browser] in
            // Keychain access and archive decryption must not block the main thread.
            var (items, error) = await Task.detached {
                let list = store.snapshot(since: nil).records ?? []
                return (list.map { Entry(info: $0.info, expires: $0.expires) },
                        store.hasError ? "Saved cookies unavailable" : "")
            }.value
            for (number, id, engine) in sources {
                guard !Task.isCancelled else { return }
                let request = Request(type: "sessionCookies", url: "", width: 0, scale: 1)
                if case .sessionCookies(let cookies) = try? await engine.load(request) {
                    items += cookies.map { Entry(info: $0, expires: nil, tab: id, tabNumber: number) }
                } else if error.isEmpty { error = "Some tabs unavailable" }
            }
            guard !Task.isCancelled, let self else { return }
            entries = items.sorted { ($0.site, $0.info.name, $0.info.path) < ($1.site, $1.info.name, $1.info.path) }
            issue = error
            task = nil
            browser?.refreshSettings()
        }
    }

    func remove(_ id: String, from app: Application, in browser: Browser) {
        guard task == nil, let entry = entries.first(where: { $0.id == id }) else { return }
        task = Task { [weak self, weak browser] in
            do {
                if let expires = entry.expires {
                    let store = app.cookieStore
                    try await Task.detached { try store.remove(entry.info, expires: expires) }.value
                } else if let tab = app.browsers.first(where: { ObjectIdentifier($0) == entry.tab }),
                          tab.engine.processID != nil {
                    let request = Request(removeCookie: entry.info, type: "sessionCookies", url: "", width: 0, scale: 1)
                    _ = try await tab.engine.load(request)
                }
                guard !Task.isCancelled else { return }
                self?.entries.removeAll { $0.id == id }
            } catch { NSAlert(error: error).runModal() }
            guard !Task.isCancelled else { return }
            self?.task = nil
            browser?.refreshSettings()
        }
    }
}
