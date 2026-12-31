import CryptoKit
import Foundation
import Security

// The helper already validates Set-Cookie and computes the effective path.
// Keep the wire keys identical to the Go StoredCookie fields.
struct StoredCookie: Codable, Equatable, Sendable {
    var origin: String
    let name, domain, path, value: String
    let quoted, secure, httpOnly, strict: Bool
    let expires: Int64

    enum CodingKeys: String, CodingKey {
        case origin = "Origin", name = "Name", domain = "Domain", path = "Path", value = "Value"
        case quoted = "Quoted", secure = "Secure", httpOnly = "HTTPOnly", strict = "Strict", expires = "Expires"
    }

    // Older archives keyed Domain cookies by the host that set them.
    // Use the same domain and HTTPS port as the supervisor's shared jar.
    var scoped: Self? {
        guard !domain.isEmpty else { return self }
        guard let scope = domainOrigin(for: origin) else { return nil }
        var cookie = self
        cookie.origin = scope
        return cookie
    }

    // Use the same boundary for records sent to the supervisor and
    // changes accepted back from a navigation.
    func applies(to target: String) -> Bool {
        if domain.isEmpty { return origin == target }
        return origin == domainOrigin(for: target)
    }

    private func domainOrigin(for target: String) -> String? {
        guard let url = URL(string: target), url.scheme == "https", let host = url.host,
              host == domain || host.hasSuffix("." + domain) else { return nil }
        return "https://" + domain + (url.port.flatMap { $0 == 443 ? nil : ":\($0)" } ?? "")
    }

    func matches(_ other: Self) -> Bool {
        origin == other.origin && name == other.name && domain == other.domain && path == other.path
    }

    var valid: Bool {
        guard secure, let url = URL(string: origin), url.scheme == "https", url.host != nil,
              url.user == nil, url.password == nil, url.path.isEmpty, url.query == nil, url.fragment == nil,
              !name.isEmpty, path.hasPrefix("/") else { return false }
        return [origin, name, domain, path, value].reduce(0) { $0 + $1.utf8.count } <= 4096
    }
}

// Settings uses this value-free projection for saved and tab-only cookies.
struct CookieInfo: Codable, Equatable, Sendable {
    let origin, name, domain, path: String
    let httpOnly, strict: Bool
    enum CodingKeys: String, CodingKey {
        case origin = "Origin", name = "Name", domain = "Domain", path = "Path"
        case httpOnly = "HTTPOnly", strict = "Strict"
    }
}

extension StoredCookie {
    var info: CookieInfo {
        CookieInfo(origin: origin, name: name, domain: domain, path: path, httpOnly: httpOnly, strict: strict)
    }
}

private enum CookieKey {
    static func load(create: Bool) throws -> SymmetricKey {
        let account = "sandbox-v1"
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: "com.elsebrowser.Else.cookies",
            kSecAttrAccount as String: account,
        ]
        var lookup = query
        lookup[kSecReturnData as String] = true
        lookup[kSecMatchLimit as String] = kSecMatchLimitOne
        var item: CFTypeRef?
        var status = SecItemCopyMatching(lookup as CFDictionary, &item)
        if status == errSecSuccess {
            guard let data = item as? Data, data.count == 32 else { throw CocoaError(.fileReadCorruptFile) }
            return SymmetricKey(data: data)
        }
        if status == errSecItemNotFound && create {
            let key = SymmetricKey(size: .bits256)
            var entry = query
            entry[kSecAttrLabel as String] = "Else cookie encryption key"
            entry[kSecValueData as String] = key.withUnsafeBytes { Data($0) }
            status = SecItemAdd(entry as CFDictionary, nil)
            if status == errSecSuccess { return key }
            if status == errSecDuplicateItem { return try load(create: false) }
        }
        throw NSError(domain: NSOSStatusErrorDomain, code: Int(status))
    }
}

// Shared by the app's helper connections. Only the Swift process accesses
// Keychain or the encrypted file. The queue serializes merges and clearing.
final class CookieStore: @unchecked Sendable {
    static let shared = CookieStore(
        directory: URL.applicationSupportDirectory.appendingPathComponent("Else/Cookies"),
        keyProvider: CookieKey.load)

    private let queue = DispatchQueue(label: "Else.CookieStore")
    private let directory: URL
    private var file: URL { directory.appendingPathComponent("Cookies.v1") }
    private let keyProvider: (Bool) throws -> SymmetricKey
    private var currentKey: SymmetricKey?
    private var keyDenial: NSError?
    private var records: [StoredCookie] = []
    private var loaded = false
    private var revision = 0
    private var epoch = 0
    private var unavailable = false
    private let limit = 1 << 20

    init(directory: URL, keyProvider: @escaping (Bool) throws -> SymmetricKey) {
        self.directory = directory
        self.keyProvider = keyProvider
    }

    private func key(create: Bool) throws -> SymmetricKey {
        if let currentKey { return currentKey }
        if let keyDenial { throw keyDenial }
        do {
            let key = try keyProvider(create)
            currentKey = key
            return key
        } catch let error as NSError {
            // Respect a dismissed prompt for this launch. Transient failures can retry.
            if error.domain == NSOSStatusErrorDomain,
               error.code == Int(errSecUserCanceled) || error.code == Int(errSecAuthFailed) {
                keyDenial = error
            }
            throw error
        }
    }

    private func read() throws {
        guard !loaded else { return }
        let fd = open(file.path, O_RDONLY | O_NOFOLLOW | O_NONBLOCK)
        guard fd >= 0 else {
            if errno == ENOENT { loaded = true; return }
            throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO)
        }
        let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        defer { try? handle.close() }
        var info = stat()
        guard fstat(fd, &info) == 0, info.st_mode & S_IFMT == S_IFREG, info.st_size <= limit + 64 else {
            throw CocoaError(.fileReadCorruptFile)
        }
        let data = try handle.read(upToCount: limit + 64) ?? Data()
        let box = try AES.GCM.SealedBox(combined: data)
        let clear = try AES.GCM.open(box, using: key(create: false))
        let saved = try JSONDecoder().decode([StoredCookie].self, from: clear)
        guard saved.count <= 1600, saved.allSatisfy({ $0.valid && $0.expires > 0 })
        else { throw CocoaError(.fileReadCorruptFile) }
        // The archive appends updates in order. Keep the last choice
        // when multiple hosts previously saved the same Domain cookie.
        for cookie in saved.compactMap(\.scoped) {
            if !cookie.domain.isEmpty { records.removeAll { $0.matches(cookie) } }
            records.append(cookie)
        }
        unavailable = false
        loaded = true
    }

    private func removeFile() throws {
        if unlink(file.path) != 0 && errno != ENOENT {
            throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO)
        }
    }

    private func save() throws {
        if records.isEmpty { try removeFile(); return }
        var data = try JSONEncoder().encode(records)
        // Bound the archive and leave room on the pipe for form data.
        while data.count > limit {
            records.removeFirst(max(1, records.count / 10))
            data = try JSONEncoder().encode(records)
        }
        let box = try AES.GCM.seal(data, using: key(create: true))
        guard let encrypted = box.combined else { throw CocoaError(.fileWriteUnknown) }
        let fs = FileManager.default
        try fs.createDirectory(at: directory, withIntermediateDirectories: true,
                               attributes: [.posixPermissions: 0o700])
        try fs.setAttributes([.posixPermissions: 0o700], ofItemAtPath: directory.path)
        try encrypted.write(to: file, options: .atomic)
        try fs.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
    }

    struct Snapshot {
        let revision, epoch: Int
        let records: [StoredCookie]?
    }

    var currentEpoch: Int { queue.sync { epoch } }

    func records(for origin: String, epoch started: Int) -> [StoredCookie] {
        let saved = snapshot(since: nil)
        guard saved.epoch == started else { return [] }
        return saved.records?.filter { $0.applies(to: origin) } ?? []
    }

    static func origin(_ address: String) -> String? {
        guard let url = URL(string: address), url.scheme?.lowercased() == "https",
              let host = url.host?.lowercased(), !host.isEmpty, url.user == nil, url.password == nil else { return nil }
        let port = url.port.flatMap { $0 == 443 ? nil : ":\($0)" } ?? ""
        return "https://" + host + port
    }

    func snapshot(since previous: Int?, now: Date = Date()) -> Snapshot {
        queue.sync {
            do {
                try read()
                let count = records.count
                records.removeAll { $0.expires <= Int64(now.timeIntervalSince1970 * 1000) }
                if count != records.count {
                    revision += 1
                    try save()
                }
            } catch { unavailable = true }
            return Snapshot(revision: revision, epoch: epoch,
                            records: !loaded || previous == revision ? nil : records)
        }
    }

    // Ignore responses from navigations started before Clear Browsing Data.
    func apply(_ changes: [StoredCookie], epoch started: Int, now: Date = Date()) {
        queue.sync {
            guard started == epoch, loaded, !changes.isEmpty else { return }
            let cutoff = Int64(now.timeIntervalSince1970 * 1000)
            records.removeAll { $0.expires <= cutoff }
            for change in changes where change.valid {
                guard let cookie = change.scoped else { continue }
                records.removeAll { $0.matches(cookie) }
                guard cookie.expires > cutoff else { continue }
                let sameOrigin = records.indices.filter { records[$0].origin == cookie.origin }
                if sameOrigin.count >= 50 { records.remove(at: sameOrigin[0]) }
                if sameOrigin.isEmpty && Set(records.map(\.origin)).count >= 32 {
                    let oldest = records[0].origin
                    records.removeAll { $0.origin == oldest }
                }
                records.append(cookie)
            }
            revision += 1
            do { try save(); unavailable = false }
            catch { unavailable = true }
        }
    }

    var hasError: Bool { queue.sync { unavailable } }

    func remove(_ info: CookieInfo, expires: Int64) throws {
        try queue.sync {
            try read()
            guard let i = records.firstIndex(where: { $0.info == info && $0.expires == expires }) else { return }
            let old = records.remove(at: i)
            do { try save() } catch {
                records.insert(old, at: i)
                throw error
            }
            revision += 1
        }
    }

    func clear() throws {
        try queue.sync {
            epoch += 1
            revision += 1
            records.removeAll()
            // Clearing cookies leaves the same Keychain item in use.
            loaded = true
            try removeFile()
            unavailable = false
        }
    }
}
