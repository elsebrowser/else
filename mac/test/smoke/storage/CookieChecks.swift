import CryptoKit
import Foundation
import Security

extension Smoke {
    static func checkFormRedirectCookies() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: dir) }
        let key = SymmetricKey(size: .bits256)
        let store = CookieStore(directory: dir) { _ in key }
        let records = ["consent", "www"].map { host in
            StoredCookie(origin: "https://\(host).example.org", name: "site", domain: "", path: "/",
                value: host, quoted: false, secure: true, httpOnly: true, strict: false,
                expires: Int64(Date().timeIntervalSince1970 * 1000) + 3600000)
        }
        store.apply(records, epoch: store.snapshot(since: nil).epoch)
        let engine = ProcessEngine(executable: pipePeer, cookieStore: store)
        defer { engine.close() }
        let form = Submission(form: 1, fields: [.init(name: "choice", value: "yes")])
        do {
            _ = try await engine.load(Request(native: true, cookies: true, submission: form, initial: true,
                type: "layout", url: "https://consent.example.org/save", width: 128, scale: 1))
            fatalError("Expected the test peer to stop after both cookie queries")
        } catch { precondition(error.localizedDescription == "checked form redirect cookies") }
        let shared = store.records(for: "https://search.example.org", epoch: store.currentEpoch)
        precondition(shared.map(\.value) == ["updated"])
    }

    static func checkDomainCookies() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: dir) }
        let key = SymmetricKey(size: .bits256)
        let expiry = Int64(Date().timeIntervalSince1970 * 1000) + 3600000
        func cookie(_ host: String, _ value: String, domain: String = "example.org") -> StoredCookie {
            StoredCookie(origin: "https://" + host, name: "choice", domain: domain, path: "/",
                         value: value, quoted: false, secure: true, httpOnly: false, strict: false, expires: expiry)
        }
        // Write a legacy archive directly so both per-host copies survive until migration.
        let local = cookie("www.example.org", "local", domain: "")
        let old = [cookie("www.example.org", "old"), local, cookie("consent.example.org", "new")]
        let box = try AES.GCM.seal(JSONEncoder().encode(old), using: key)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        try box.combined!.write(to: dir.appendingPathComponent("Cookies.v1"))
        let store = CookieStore(directory: dir) { _ in key }
        let epoch = store.currentEpoch
        let shared = cookie("example.org", "new")
        precondition(store.records(for: "https://www.example.org", epoch: epoch) == [local, shared])
        precondition(store.records(for: "https://example.org", epoch: epoch) == [shared])
        precondition(store.records(for: "https://a.b.example.org", epoch: epoch) == [shared])
        precondition(store.records(for: "https://badexample.org", epoch: epoch).isEmpty)
        precondition(store.records(for: "https://www.example.org:8443", epoch: epoch).isEmpty)
        store.apply([cookie("other.example.org", "updated")], epoch: epoch)
        let restarted = CookieStore(directory: dir) { _ in key }
        let updated = cookie("example.org", "updated")
        precondition(restarted.snapshot(since: nil).records == [local, updated])
        try restarted.remove(updated.info, expires: expiry)
        precondition(restarted.snapshot(since: nil).records == [local])
    }

    static func checkCookieStore(_ executable: URL) async throws {
        try checkDomainCookies()
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        let file = dir.appendingPathComponent("Cookies.v1")
        let key = SymmetricKey(size: .bits256)
        func store() -> CookieStore { CookieStore(directory: dir) { _ in key } }
        let now = Date()
        let expiry = Int64(now.timeIntervalSince1970 * 1000) + 3600000
        func cookie(_ name: String, secure: Bool = true, expires: Int64? = nil) -> StoredCookie {
            StoredCookie(origin: "https://cookies.invalid", name: name, domain: "", path: "/",
                         value: "private-value", quoted: false, secure: secure, httpOnly: true,
                         strict: true, expires: expires ?? expiry)
        }
        let first = store()
        let initial = first.snapshot(since: nil)
        precondition(initial.records == [] && !FileManager.default.fileExists(atPath: file.path))
        let valid = cookie("login")
        first.apply([valid, cookie("old", expires: 1), cookie("insecure", secure: false),
                     cookie("memory", expires: 0)], epoch: initial.epoch)
        let encrypted = try Data(contentsOf: file)
        precondition(encrypted.range(of: Data("private-value".utf8)) == nil)
        precondition(encrypted.range(of: Data("cookies.invalid".utf8)) == nil)
        for (url, mode) in [(dir, 0o700), (file, 0o600)] {
            let attrs = try FileManager.default.attributesOfItem(atPath: url.path)
            precondition(attrs[.posixPermissions] as? Int == mode)
        }
        // Simulate a fresh launch with an encrypted archive already on disk.
        let locked = CookieStore(directory: dir) { _ in
            preconditionFailure("Welcome page requested the cookie encryption key")
        }
        let welcome = ProcessEngine(executable: executable, cookieStore: locked)
        for (index, action) in ["load", "reload"].enumerated() {
            _ = try await welcome.load(Request(action: action, native: true, cookies: true, initial: true,
                generation: index + 1, type: "layout", url: "else:welcome", width: 540, scale: 1))
        }
        welcome.close()
        for status in [errSecUserCanceled, errSecAuthFailed] {
            var attempts = 0
            let cancelled = CookieStore(directory: dir) { _ in
                attempts += 1
                throw NSError(domain: NSOSStatusErrorDomain, code: Int(status))
            }
            for _ in 0..<3 {
                precondition(cancelled.snapshot(since: nil).records == nil && cancelled.hasError)
            }
            precondition(attempts == 1)
        }
        let wrong = CookieStore(directory: dir) { _ in SymmetricKey(size: .bits256) }
        precondition(wrong.snapshot(since: nil).records == nil && wrong.hasError)
        wrong.apply([cookie("unexpected")], epoch: 0)
        let preserved = try Data(contentsOf: file)
        precondition(preserved == encrypted)
        var requests = 0
        let restarted = CookieStore(directory: dir) { _ in
            requests += 1
            return key
        }
        let saved = restarted.snapshot(since: nil)
        precondition(saved.records == [valid] && restarted.snapshot(since: saved.revision).records == nil)
        let engine = ProcessEngine(executable: pipePeer, cookieStore: restarted)
        let unrelated = StoredCookie(origin: "https://other.invalid", name: "private", domain: "", path: "/",
                                     value: "unrelated", quoted: false, secure: true, httpOnly: true,
                                     strict: false, expires: expiry)
        restarted.apply([unrelated], epoch: saved.epoch)
        precondition(CookieStore.origin("https://Example.org:443/login") == "https://example.org")
        precondition(CookieStore.origin("https://example.org:8443/") == "https://example.org:8443")
        precondition(CookieStore.origin("http://example.org/") == nil)
        defer { engine.close() }
        do {
            _ = try await engine.load(Request(native: true, cookies: true, initial: true, type: "layout",
                url: "https://cookies.invalid/", width: 128, scale: 1))
            fatalError("Expected failed logout navigation")
        } catch { precondition(error.localizedDescription == "failed after logout") }
        precondition(store().snapshot(since: nil).records == [unrelated])
        try restarted.remove(unrelated.info, expires: expiry)
        precondition(store().snapshot(since: nil).records == [])
        restarted.apply([valid], epoch: saved.epoch)
        precondition(restarted.snapshot(since: nil, now: now.addingTimeInterval(3601)).records == [])
        precondition(!FileManager.default.fileExists(atPath: file.path))
        restarted.apply([valid], epoch: saved.epoch)
        let app = Application(directory: dir, cookieStore: restarted)
        app.clearData("clearData", label: "Browsing data")
        restarted.apply([valid], epoch: saved.epoch)
        precondition(store().snapshot(since: nil).records == [])
        restarted.apply([valid], epoch: restarted.snapshot(since: nil).epoch)
        precondition(requests == 1 && store().snapshot(since: nil).records == [valid])
        try restarted.clear()
        let denied = CookieStore(directory: dir) { _ in throw CocoaError(.fileReadNoPermission) }
        let snapshot = denied.snapshot(since: nil)
        denied.apply([valid], epoch: snapshot.epoch)
        precondition(denied.hasError && !FileManager.default.fileExists(atPath: file.path))
    }
}

extension Smoke {
    // Replay is offline and accepts anonymous GETs only. Both declared and script-added
    // private images must fail because they carry the synthetic cookie.
    static func checkScriptAssets(_ executable: URL, archive: String) async throws {
        guard let data = Data(base64Encoded: archive) else { throw CocoaError(.fileReadCorruptFile) }
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: dir) }
        let key = SymmetricKey(size: .bits256)
        let store = CookieStore(directory: dir) { _ in key }
        let site = "https://page.example"
        let cookie = StoredCookie(origin: site, name: "session", domain: "", path: "/private",
                                  value: "synthetic", quoted: false, secure: true, httpOnly: true,
                                  strict: false, expires: Int64(Date().timeIntervalSince1970 * 1000) + 3600000)
        store.apply([cookie], epoch: store.snapshot(since: nil).epoch)
        let engine = ProcessEngine(executable: executable, cookieStore: store)
        defer { engine.close() }
        _ = try await engine.load(Request(snapshot: data, type: "snapshotChunk", url: "", width: 0, scale: 1))
        _ = try await engine.load(Request(action: "replay", type: "snapshotStart", url: "", width: 0, scale: 1))
        let request = Request(native: true, cookies: true, viewport: 300, generation: 1,
                              type: "layout", url: site + "/page", width: 480, scale: 1)
        guard case .layout(let frame, _) = try await engine.load(request), frame.title == "anonymous",
              case .network(let rows) = try await engine.load(Request(generation: 1, type: "network", url: "", width: 0, scale: 1))
        else { throw CocoaError(.fileReadCorruptFile) }
        var expected = [
            "https://challenges.cloudflare.com/verify": 200,
            "https://challenges.cloudflare.com/widget.js": 200,
            "https://challenges.cloudflare.com/inside.js": 200,
            site + "/page": 200, site + "/private/original.svg": 0, site + "/private/new.svg": 0,
            site + "/private/main.js": 0, site + "/private/module.js": 0,
            site + "/private/default": 0, site + "/private/data": 200,
            "https://cdn.example/site.css": 200, "https://cdn.example/declared.svg": 200
        ]
        for row in rows {
            let status = expected.removeValue(forKey: row.url)
            precondition(status == row.status, "Unexpected asset request or credentials on " + row.url)
        }
        precondition(expected.isEmpty && store.snapshot(since: nil).records == [cookie])
        _ = try await engine.load(Request(type: "snapshotFinish", url: "", width: 0, scale: 1))
    }
}
