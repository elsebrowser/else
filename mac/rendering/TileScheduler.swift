import Foundation

// One scheduler covers a single surface. Viewport changes update its demand
// while the helper is still working. Keep cancelled slots until their replies.
@MainActor
final class TileScheduler {
    private struct Flight {
        let tile: TileRequest
        var priority: Int
        let task: Task<Void, Never>
    }

    private let surface: TileSurface
    private let engine: Engine
    private let paint: (TileRequest, TileIndex) async throws -> Void
    private var flights: [TileIndex: Flight] = [:]
    private var busy: Set<TileIndex> = []
    private var completion: CheckedContinuation<Void, Error>?

    init(surface: TileSurface, engine: Engine,
        paint: @escaping (TileRequest, TileIndex) async throws -> Void) {
        self.surface = surface
        self.engine = engine
        self.paint = paint
    }

    func run() async throws {
        try Task.checkCancellation()
        try await withCheckedThrowingContinuation { continuation in
            completion = continuation
            refresh()
        }
    }

    func cancel() { finish(.failure(CancellationError())) }

    private func finish(_ result: Result<Void, Error>) {
        for flight in flights.values { flight.task.cancel() }
        flights.removeAll()
        completion?.resume(with: result)
        completion = nil
    }

    func refresh() {
        guard completion != nil else { return }
        for (key, flight) in flights where !flight.task.isCancelled {
            guard let priority = surface.priority(of: key) else {
                flight.task.cancel()
                continue
            }
            if priority != flight.priority {
                engine.prioritize(flight.tile, priority: priority)
                flights[key]?.priority = priority
            }
        }
        fill()
    }

    private func fill() {
        let layout = surface.layoutInfo
        let limit = layout.concurrent ? TileLayout.maxInFlight : 1
        for key in surface.demand {
            if flights.count >= limit { break }
            guard flights[key] == nil, !surface.containsTile(key), !busy.contains(key),
                let priority = surface.priority(of: key) else { continue }
            var tile = layout.tile(key)
            tile.priority = priority
            let task = Task { [tile] in
                do {
                    try Task.checkCancellation()
                    try await paint(tile, key)
                    completed(key, error: nil)
                } catch {
                    completed(key, error: error)
                }
            }
            flights[key] = Flight(tile: tile, priority: priority, task: task)
        }
        if flights.isEmpty { finish(.success(())) }
    }

    private func completed(_ key: TileIndex, error: Error?) {
        guard let flight = flights.removeValue(forKey: key) else { return }
        if !flight.task.isCancelled, error is TileBusy {
            // A full queue frees space on another completion. If all jobs were
            // rejected, back off briefly instead of spinning on the pipe.
            busy.insert(key)
            if flights.isEmpty {
                let task = Task {
                    try? await Task.sleep(for: .milliseconds(10))
                    self.completed(key, error: nil)
                }
                flights[key] = Flight(tile: flight.tile, priority: flight.priority, task: task)
                return
            }
        } else {
            busy.removeAll()
            if !flight.task.isCancelled, let error, !(error is CancellationError) {
                finish(.failure(error))
                return
            }
        }
        fill()
    }
}
