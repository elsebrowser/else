import Foundation

enum FeedRefresh: Int {
    case manual, hourly, daily, weekly

    var interval: TimeInterval? {
        switch self {
        case .manual: nil
        case .hourly: 3600
        case .daily: 86400
        case .weekly: 604800
        }
    }
}

@MainActor
final class FeedReader {
    let store: FeedStore
    private let defaults: UserDefaults
    private let makeEngine: @MainActor () -> Engine
    weak var app: Application?
    private(set) var engine: Engine?
    private(set) var task: Task<Void, Never>?
    private(set) var automatic = false
    private(set) var failures = Set<String>()
    var refreshing: Bool { task != nil }

    init(directory: URL, defaults: UserDefaults, makeEngine: @escaping @MainActor () -> Engine) {
        store = FeedStore(directory: directory)
        self.defaults = defaults
        self.makeEngine = makeEngine
    }

    var schedule: FeedRefresh {
        get { FeedRefresh(rawValue: defaults.integer(forKey: "FeedRefresh")) ?? .manual }
        set {
            defaults.set(newValue.rawValue, forKey: "FeedRefresh")
            if newValue == .manual && automatic {
                cancel()
                app?.feedsChanged()
            }
            app?.refreshSettings()
        }
    }

    var nextRefresh: Date? {
        guard let interval = schedule.interval else { return nil }
        let last = defaults.object(forKey: "LastFeedRefresh") as? Date ?? .distantPast
        return last.addingTimeInterval(interval)
    }

    func toggle(_ address: String, feed: Feed?) throws {
        try store.change { list in
            if let index = list.firstIndex(where: { $0.address == address }) {
                list.remove(at: index)
            } else if let feed {
                list.insert(Subscription(address: address, feed: feed), at: 0)
            }
        }
        failures.remove(address)
        if store.subscriptions.isEmpty { close() }
        app?.feedsChanged()
    }

    func refreshIfDue() {
        if let nextRefresh, Date() >= nextRefresh { refresh(automatic: true) }
    }

    private func cancel() {
        task?.cancel()
        task = nil
        automatic = false
        engine?.stopLoading()
    }

    func close() {
        cancel()
        engine?.close()
        engine = nil
    }

    // A separate, cookie-free engine keeps HTTP validators between checks.
    func refresh(automatic: Bool = false) {
        guard !refreshing, !store.subscriptions.isEmpty else { return }
        defaults.set(Date(), forKey: "LastFeedRefresh")
        self.automatic = automatic
        let engine = self.engine ?? makeEngine()
        self.engine = engine
        let addresses = store.subscriptions.map(\.address)
        task = Task {
            var updates: [String: Feed] = [:]
            for address in addresses where store.contains(address) {
                guard !Task.isCancelled else { return }
                let request = Request(native: true, cookies: false, userAgent: app?.userAgentOverride,
                                      denyRules: app?.denyRules, disableJavaScript: true, type: "rss",
                                      url: address, width: 0, scale: 1)
                let result = try? await engine.load(request)
                // A cancelled batch must never publish results or clear a newer task.
                guard !Task.isCancelled else { return }
                guard store.contains(address) else { continue }
                if case .feed(let feed) = result {
                    updates[address] = feed
                    failures.remove(address)
                } else {
                    failures.insert(address)
                }
            }
            guard !Task.isCancelled else { return }
            do {
                try store.change { list in
                    for i in list.indices {
                        if let feed = updates[list[i].address] { list[i].merge(feed) }
                    }
                }
            } catch { app?.currentBrowser?.showResult("Couldn’t update feeds", error.localizedDescription) }
            self.automatic = false
            task = nil
            app?.feedsChanged()
        }
        app?.feedsChanged()
    }
}
