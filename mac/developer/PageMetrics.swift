import Foundation

struct DisplayFrames {
    private var previous: TimeInterval?
    private(set) var interval: TimeInterval?
    private(set) var longest: TimeInterval?
    private(set) var missed = 0

    mutating func record(timestamp: TimeInterval, period: TimeInterval) {
        defer { previous = timestamp }
        guard let previous, period > 0, timestamp > previous else { return }
        let elapsed = timestamp - previous
        interval = elapsed
        longest = max(longest ?? 0, elapsed)
        missed += max(0, Int((elapsed / period).rounded()) - 1)
    }
}

struct PageMetrics {
    var navigationStart: TimeInterval = 0
    var navigation: TimeInterval?
    var roundTrip: TimeInterval?
    var reloadLayout: String?
    var timing: Timings?
    var transfer: TimeInterval?
    var update: TimeInterval?
    var bytes = 0
    var lastPaint: TimeInterval?
    var load = PageLoad()

    mutating func recordFrame(_ frame: Frame, started: TimeInterval, received: TimeInterval) {
        roundTrip = received - started
        bytes = frame.bytes ?? 0
        load.record(frame.timing)
        if let result = frame.reloadLayout { reloadLayout = result }
        timing = frame.timing
        transfer = frame.transfer
    }

    mutating func recordTile(
        _ frame: Frame, bytes: Int, started: TimeInterval, received: TimeInterval, installed: TimeInterval
    ) {
        update = installed - received
        load.record(frame.timing)
        timing?.paint = frame.timing?.paint ?? 0
        lastPaint = received
        timing?.queue = frame.timing?.queue
        roundTrip = received - started
        self.bytes = bytes
        transfer = frame.transfer
    }

    // Effective delivery rate includes decoding the header and collecting
    // the payload in Swift. It excludes engine painting and AppKit updates.
    var transferMiBPerSecond: Double? {
        guard bytes > 0, let transfer, transfer.isFinite, transfer > 0 else { return nil }
        return Double(bytes) / 1_048_576 / transfer
    }
}

// Keep page peaks even when later scroll paints replace the current timings.
struct PageLoad {
    private(set) var layout = 0.0
    private(set) var paint = 0.0
    private(set) var geometry = 0.0
    private(set) var resident: UInt64 = 0
    private(set) var sustainedCPU = 0
    private var lastSample: TimeInterval?
    private var busy = 0.0
    private var veryBusy = 0.0

    mutating func record(_ timing: Timings?) {
        guard let timing else { return }
        layout = max(layout, timing.layout / 1e6)
        paint = max(paint, timing.paint / 1e6)
        geometry = max(geometry, timing.geometry / 1e6)
    }

    mutating func sample(cpu: Double?, bytes: UInt64, at now: TimeInterval) {
        resident = max(resident, bytes)
        let elapsed = now - (lastSample ?? now)
        lastSample = now
        // Don't bridge a navigation, a new process or a gap in the one-second samples.
        guard let cpu, elapsed > 0, elapsed <= 2 else {
            busy = 0
            veryBusy = 0
            return
        }
        busy = cpu >= 90 ? busy + elapsed : 0
        veryBusy = cpu >= 180 ? veryBusy + elapsed : 0
        if busy >= 5 { sustainedCPU = max(sustainedCPU, 90) }
        if veryBusy >= 5 { sustainedCPU = 180 }
    }

    var alerts: (warning: String, severe: String) {
        var warning: [String] = []
        var severe: [String] = []
        func add(_ value: Double, _ low: Double, _ high: Double, _ text: @autoclosure () -> String) {
            if value >= high { severe.append(text()) }
            else if value >= low { warning.append(text()) }
        }
        add(layout, 250, 1000, String(format: "Layout %.0f ms", layout))
        add(paint, 100, 500, String(format: "Paint %.0f ms", paint))
        add(geometry, 100, 500, String(format: "Geometry %.0f ms", geometry))
        let mib = Double(resident) / 1_048_576
        add(mib, 256, 512, String(format: "Go RSS %.1f MiB", mib))
        add(Double(sustainedCPU), 90, 180, "Go CPU ≥ \(sustainedCPU)% for 5 s")
        return (warning.joined(separator: "  ·  "), severe.joined(separator: "  ·  "))
    }
}
