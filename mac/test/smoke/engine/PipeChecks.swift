import Foundation

extension Smoke {
    // Only the standalone test executable can be its own subprocess.
    // The app bundle has a separate copy signed with helper entitlements.
    static var pipePeer: URL {
        let bundle = Bundle.main
        if bundle.bundleURL.pathExtension == "app" {
            return bundle.bundleURL.appendingPathComponent("Contents/Helpers/pipe-peer")
        }
        return bundle.executableURL!
    }

    static func checkDisconnect(_ engine: ProcessEngine) async throws {
        let request = Request(generation: 10, type: "reload", url: "else:welcome", width: 480, scale: 1)
        func expectDisconnect(_ session: ProcessEngine) async throws {
            do {
                _ = try await session.load(request)
                fatalError("Unexpected reply from disconnected engine")
            } catch is EngineDisconnected {
                precondition(session.processID == nil)
            }
        }

        let truncated = ProcessEngine(executable: pipePeer)
        defer { truncated.close() }
        try await expectDisconnect(truncated)

        let old = engine.testProcess!
        old.terminate()
        try await expectDisconnect(engine)
        // Neither kind of history request should launch an empty session.
        for traversal in [Request(action: "back", type: "layout", url: request.url, width: 480, scale: 1),
                          Request(type: "forward", url: request.url, width: 480, scale: 1)] {
            do {
                _ = try await engine.load(traversal)
                fatalError("Traversal succeeded after disconnect")
            } catch is EngineDisconnected {
                precondition(engine.processID == nil)
            }
        }
        guard case .rgba(_, let frame) = try await engine.load(request) else {
            fatalError("Reload failed after helper exit")
        }
        precondition(frame.url == request.url && !frame.back && engine.testProcess !== old)
    }

    // Run with --bench-transfer after the helper path. Use warm, identical
    // requests to isolate delivery and avoid timing network or reflow.
    static func benchmarkTransfer(_ executable: URL) async throws {
        let engine = ProcessEngine(executable: executable)
        defer { engine.close() }
        for (width, viewport) in [(256, 86), (512, 171), (960, 0)] {
            var request = Request(
                viewport: viewport, generation: 1, url: "else:welcome", width: width, scale: 2)
            var samples: [Double] = []
            var metrics = PageMetrics()
            for trial in 0..<33 {
                guard case .rgba(let data, let frame) = try await engine.load(request),
                    let seconds = frame.transfer, seconds > 0
                else { fatalError("Missing frame transfer timing") }
                metrics.bytes = data.count
                if trial >= 2 { samples.append(seconds) }
                request.pixelsOnly = true
            }
            samples.sort()
            metrics.transfer = samples[15]
            print(String(format: "%.3f MiB, median %.2f ms, p95 %.2f ms, %.0f MiB/s",
                Double(metrics.bytes) / 1_048_576, samples[15] * 1000, samples[29] * 1000,
                metrics.transferMiBPerSecond!))
        }
    }

    // The smoke binary also serves as a pipe peer. Force an order that a real
    // worker pool is free to produce, but cannot guarantee on every run.
    static func serveTestPipe() throws {
        alarm(10)
        let output = FileHandle.standardOutput
        func read() throws -> [String: Any] {
            guard let line = readLine() else { throw EngineDisconnected() }
            return try JSONSerialization.jsonObject(with: Data(line.utf8)) as! [String: Any]
        }
        func header(_ req: [String: Any], _ fields: [String: Any]) throws -> Data {
            var base: [String: Any] = ["url": "", "title": "", "top": 0, "target": 0,
                "back": false, "forward": false, "documentHeight": 128, "width": 128, "height": 128,
                "layoutID": 1, "requestID": req["requestID"]!, "scale": 1]
            base.merge(fields) { _, new in new }
            return try JSONSerialization.data(withJSONObject: base) + Data([10])
        }
        func pixels(_ req: [String: Any]) throws -> Data {
            let x = req["column"] as! Int, y = req["row"] as! Int
            let box = ["Min": ["X": x * 64, "Y": y * 64], "Max": ["X": (x+1)*64, "Y": (y+1)*64]]
            let tile: [String: Any] = ["css": box, "pixels": box, "tileSize": 64, "column": x, "row": y, "opaque": true]
            let data = Data(repeating: UInt8(10 + x + 2*y), count: 64 * 64 * 4)
            return try header(req, ["type": "tile", "width": 64, "height": 64, "bytes": data.count, "tile": tile]) + data
        }
        let layout = try read()
        if layout["url"] as? String == "https://startup.invalid/" {
            let startup = ["engineProtocol": "renderer-v11", "rendererProtocol": "renderer-v10", "failure": "versionMismatch"]
            output.write(try header(layout, ["type": "error", "text": "restricted renderer failed startup checks",
                                             "rendererStartup": startup]))
            let query = try read()
            precondition(query["type"] as? String == "rendererFailure")
            let crash = try JSONSerialization.data(withJSONObject: ["text": "renderer stderr", "date": 1234000])
            output.write(try header(["requestID": 0], ["type": "rendererFailure", "bytes": crash.count]) + crash)
            return
        }
        if layout["url"] as? String == "https://consent.example.org/save" {
            precondition(layout["submission"] != nil && layout["storedCookies"] == nil && layout["scopedCookies"] as? Bool == true)
            for host in ["consent", "www"] {
                let origin = "https://\(host).example.org"
                output.write(try header(layout, ["type": "cookieQuery", "url": origin]))
                let reply = try read()
                precondition(reply["type"] as? String == "cookieReply" && reply["url"] as? String == origin)
                let records = reply["storedCookies"] as? [[String: Any]]
                precondition(records?.count == 1 && records?.first?["Value"] as? String == host)
            }
            let shared: [String: Any] = ["Origin": "https://example.org", "Domain": "example.org",
                "Path": "/", "Name": "choice", "Value": "updated", "Quoted": false, "Secure": true,
                "HTTPOnly": false, "Strict": false, "Expires": 253402300799999]
            output.write(try header(layout, ["type": "error", "text": "checked form redirect cookies",
                                             "cookieChanges": [shared]]))
            return
        }
        if layout["url"] as? String == "https://cookies.invalid/" {
            precondition(layout["storedCookies"] == nil && layout["scopedCookies"] as? Bool == true)
            output.write(try header(layout, ["type": "cookieQuery", "url": "https://cookies.invalid"]))
            let reply = try read()
            precondition(reply["type"] as? String == "cookieReply" && reply["url"] as? String == "https://cookies.invalid")
            guard let records = reply["storedCookies"] as? [[String: Any]],
                records.count == 1, records.first?["Value"] as? String == "private-value"
            else { fatalError("Missing restored cookie") }
            var deletion = records[0]
            deletion["Expires"] = 0
            deletion["Value"] = ""
            output.write(try header(layout, ["type": "error", "text": "failed after logout", "cookieChanges": [deletion]]))
            return
        }
        guard layout["scheduling"] as? String == TileLayout.scheduling else {
            output.write(Data("{".utf8))  // Truncated response for checkDisconnect.
            return
        }
        precondition(layout["progress"] as? Bool == true)
        // Interim updates can share a read with the final layout header.
        var packet = try header(layout, ["type": "progress", "completed": 1])
        packet += try header(layout, ["type": "progress", "consoleLine": ["text": "early", "spans": []]])
        let row: [String: Any] = ["url": "https://example.invalid/", "kind": "Script", "error": "",
                                  "status": 200, "bytes": 12, "start": 0, "duration": 1]
        packet += try header(layout, ["type": "progress", "completed": 3, "exchange": row])
        output.write(packet + (try header(layout, ["type": "layout", "scheduling": TileLayout.scheduling,
            "zoom": 1, "documentWidth": 128, "background": [255,255,255,255],
            "grid": ["columns": 2, "rows": 2, "tileSize": 64]])))
        let batch = try (0..<4).map { _ in try read() }
        for req in batch.reversed() { output.write(try pixels(req)) }

        // A visible request acts as a barrier so the parent knows the other
        // tile is already on the wire before promoting and cancelling it.
        let pair = try [read(), read()]
        let slow = pair.first { $0["priority"] as? Int == 2 }!
        let fast = pair.first { $0["priority"] as? Int == 0 }!
        output.write(try pixels(fast))
        for kind in ["prioritize", "cancel"] {
            let control = try read()
            precondition(control["type"] as? String == kind && control["requestID"] == nil)
            precondition(control["requestIDs"] as? [Int] == [slow["requestID"] as! Int])
        }
        // The cancelled reply is already in transit. Its binary bytes must be drained.
        output.write(try pixels(slow))
        output.write(try pixels(read()))
        for _ in 0..<4 { _ = try read() }
        // Simulate a helper failure with all four slots occupied.
    }

    static func checkStartupReport() async throws {
        let exit = RendererStartup(engineProtocol: "renderer-v11", rendererProtocol: nil, failure: "unexpectedExit")
        let download = URL(fileURLWithPath: "/Users/test/Downloads/Else.app")
        precondition(exit.installationAdvice(at: download)?.contains("Applications") == true)
        precondition(exit.installationAdvice(at: URL(fileURLWithPath: "/private/tmp/AppTranslocation/id/d/Else.app")) != nil)
        precondition(exit.installationAdvice(at: URL(fileURLWithPath: "/Applications/Else.app")) == nil)
        let engine = ProcessEngine(executable: pipePeer)
        defer { engine.close() }
        let request = Request(type: "layout", url: "https://startup.invalid/", width: 128, scale: 1)
        do {
            _ = try await engine.load(request)
            fatalError("Expected a startup failure")
        } catch {
            precondition(error.localizedDescription == "restricted renderer failed startup checks")
        }
        let diagnostics = await engine.rendererDiagnostics()
        precondition(diagnostics.startup == RendererStartup(engineProtocol: "renderer-v11",
                                                           rendererProtocol: "renderer-v10", failure: "versionMismatch"))
        precondition(diagnostics.startup?.installationAdvice(at: download) == nil)
        precondition(diagnostics.crash == BugReport.Crash(text: "renderer stderr", date: Date(timeIntervalSince1970: 1234)))
        let other = ProcessEngine(executable: pipePeer)
        let separate = await other.rendererDiagnostics()
        precondition(separate.startup == nil && separate.crash == nil && other.processID == nil)
    }

    static func checkConcurrentPipe() async throws {
        let delayed = ProcessEngine(executable: pipePeer)
        let gate = DispatchSemaphore(value: 0)
        delayed.delayWriter(until: gate)
        let start = SuspendingClock.now
        delayed.close()
        gate.signal()
        precondition(SuspendingClock.now - start < .seconds(1))
        let engine = ProcessEngine(executable: pipePeer)
        defer { engine.close() }
        engine.prepare()
        guard let prepared = engine.testPreparedPID else { fatalError("Engine did not start before navigation") }
        let request = Request(scheduling: TileLayout.scheduling, type: "layout", url: "", width: 128, scale: 1)
        var counts: [Int] = []
        var lines: [String] = [], rows: [String] = []
        let result = try await engine.load(request) { update in
            switch update {
            case .received(let n): counts.append(n)
            case .exchange(let row): rows.append(row.url)
            case .consoleLine(let line): lines.append(line.text)
            case .uploading: fatalError("Unexpected upload")
            }
        }
        guard case .layout(_, let layout) = result, layout.concurrent
        else { fatalError("Missing negotiated layout") }
        precondition(engine.processID == prepared)
        precondition(counts == [1, 3] && lines == ["early"] && rows == ["https://example.invalid/"])
        let commands = (0..<4).map { i in
            Request(tile: layout.tile(.init(column: i % 2, row: i / 2)), type: "tile", url: "", width: 0, scale: 1)
        }
        let first = commands.map { command in Task { try await engine.load(command) } }
        for (index, task) in first.enumerated() {
            guard case .rgba(let data, _) = try await task.value else { fatalError("Missing pixels") }
            precondition(data.first == UInt8(10 + index))
        }
        var low = commands[1]
        low.tile?.priority = 2
        let slow = Task { try await engine.load(low) }
        _ = try await engine.load(commands[0])
        engine.prioritize(low.tile!, priority: 0)
        slow.cancel()
        do {
            _ = try await slow.value
            fatalError("Displayed a cancelled tile")
        } catch is CancellationError {}
        guard case .rgba(let data, _) = try await engine.load(commands[3]), data.first == 13
        else { fatalError("Lost pipe framing") }
        let last = commands.map { command in Task { try await engine.load(command) } }
        for task in last {
            do {
                _ = try await task.value
                fatalError("Lost helper returned a tile")
            } catch is EngineDisconnected {}
        }
        precondition(engine.processID == nil)
    }
}
