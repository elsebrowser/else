import AppKit

// Includes old and replacement surfaces until the reflow transaction finishes.
// Only pixels needed by a visible viewport can exceed the retained target.
@MainActor
final class TileMemory {
    static let shared = TileMemory()
    private let surfaces = NSHashTable<TileSurface>.weakObjects()
    private(set) var retainedLimit, flightLimit: Int
    private(set) var inFlight = 0
    private(set) var peakFlight = 0
    private struct Waiter {
        let bytes: Int
        let continuation: CheckedContinuation<Void, Never>
    }
    private var waiting: [Waiter] = []
    var retained: Int { surfaces.allObjects.reduce(0) { $0 + $1.retainedBytes } }

    init(retained: Int = 160 << 20, inFlight: Int = 32 << 20) {
        retainedLimit = retained
        flightLimit = inFlight
    }

    func register(_ surface: TileSurface) {
        surfaces.add(surface)
        // The supervisor publishes the same global limits for every tab.
        // Custom pools have their own capacities for isolated host tests.
        guard self === Self.shared, let plan = surface.layoutInfo.prefetch else { return }
        retainedLimit = plan.retainedBytes
        flightLimit = plan.flightBytes
    }

    func rebalance() {
        let all = surfaces.allObjects
        var excess = all.reduce(0) { $0 + $1.retainedBytes } - retainedLimit
        guard excess > 0 else { return }
        for view in all.sorted(by: { $0.lastUse < $1.lastUse }) {
            let old = view.retainedBytes
            view.trim(to: max(0, old - excess))
            excess -= old - view.retainedBytes
            if excess <= 0 { break }
        }
    }

    // A cancelled paint keeps its reservation until its pipe reply drains.
    func reserve(_ bytes: Int) async {
        precondition(bytes > 0 && bytes <= flightLimit)
        await withCheckedContinuation { continuation in
            waiting.append(Waiter(bytes: bytes, continuation: continuation))
            admit()
        }
    }

    func release(_ bytes: Int) {
        inFlight -= bytes
        precondition(inFlight >= 0)
        admit()
    }

    private func admit() {
        while let next = waiting.first, next.bytes <= flightLimit - inFlight {
            waiting.removeFirst()
            inFlight += next.bytes
            peakFlight = max(peakFlight, inFlight)
            next.continuation.resume()
        }
    }
}
