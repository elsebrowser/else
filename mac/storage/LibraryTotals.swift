import Foundation

struct LibraryStats: Codable, Equatable, Sendable {
    var downloaded = 0
    var revalidated = 0
    var verified = 0
    var reused = 0
    var blocked = 0
    var savedBytes = 0
}

// Preserve the totals from the earlier catalogue-only cache.
extension LibraryStats {
    init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        downloaded = try values.decodeIfPresent(Int.self, forKey: .downloaded) ?? 0
        revalidated = try values.decodeIfPresent(Int.self, forKey: .revalidated) ?? 0
        verified = try values.decode(Int.self, forKey: .verified)
        reused = try values.decode(Int.self, forKey: .reused)
        blocked = try values.decode(Int.self, forKey: .blocked)
        savedBytes = try values.decode(Int.self, forKey: .savedBytes)
    }
}

// Tab readers share one store. Keep only counts in the current user's defaults.
final class LibraryTotals: @unchecked Sendable {
    private static let key = "VerifiedLibraryTotals"
    private let defaults: UserDefaults
    private let lock = NSLock()
    private var totals: LibraryStats

    init(_ defaults: UserDefaults) {
        self.defaults = defaults
        totals = defaults.data(forKey: Self.key).flatMap {
            try? JSONDecoder().decode(LibraryStats.self, from: $0)
        } ?? LibraryStats()
    }

    var snapshot: LibraryStats { lock.withLock { totals } }

    func add(_ delta: LibraryStats) {
        lock.withLock {
            var next = totals
            for field in [\LibraryStats.downloaded, \.revalidated, \.verified, \.reused, \.blocked, \.savedBytes] {
                let count = delta[keyPath: field]
                guard count >= 0, next[keyPath: field] <= Int.max - count else { return }
                next[keyPath: field] += count
            }
            totals = next
            defaults.set(try? JSONEncoder().encode(totals), forKey: Self.key)
        }
    }

    func clear() {
        lock.withLock {
            totals = LibraryStats()
            defaults.removeObject(forKey: Self.key)
        }
    }
}
