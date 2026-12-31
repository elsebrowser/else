import Foundation

// The writer owns the process and request table. The reader can block on a
// payload without preventing a cancellation or a replacement layout.
final class ProcessEngine: Engine, @unchecked Sendable {
    private struct Job {
        let id: Int64
        let request: Request
        let progress: LoadProgress?
        var queuedPriority: Int?
        var cookieEpoch: Int?
        var cookieOrigins: Set<String> = []
        let continuation: CheckedContinuation<Page, Error>
        var cancelled = false
        var uploadFailed = false
        var wireID: Int64 { request.type == "layout" || request.type == "tileStats" || request.tile != nil ? id : 0 }
    }

    private let writer = DispatchQueue(label: "Else.writer")
    private let reader = DispatchQueue(label: "Else.reader")
    private let executable: URL
    private let libraryTotals: LibraryTotals?
    private let cookieStore: CookieStore?
    private var cookieRevision: Int?
    private let lock = NSLock()
    private var active: (any EngineProcess)?
    // Keep the last identity across a pipe failure until the shared exit
    // notice arrives. Explicit unloads and new connections supersede it.
    private var supervisorPID: Int32?
    func lostSupervisor(_ pid: Int32) -> Bool {
        lock.withLock { supervisorPID == pid }
    }
    private var lastStartup: RendererStartup?
    private var nextID: Int64 = 0
    private var stoppedThrough: Int64 = 0
    private var closingThrough: Int64 = 0
    private var submitting: Int64?
    private var upload: UploadWriter?
    var processID: pid_t? {
        lock.withLock { active?.isRunning == true ? active?.processIdentifier : nil }
    }

    var rendererStartup: RendererStartup? { lock.withLock { lastStartup } }

    func rendererDiagnostics() async -> (startup: RendererStartup?, crash: BugReport.Crash?) {
        let request = Request(type: "rendererFailure", url: "", width: 0, scale: 1)
        let result = try? await load(request)
        let startup = rendererStartup
        if case .rendererFailure(let failure) = result { return (startup, failure) }
        return (startup, nil)
    }

    #if SMOKE_TEST
    private var tileBytes = 0
    var testPreparedPID: pid_t? { writer.sync { process?.processIdentifier } }
    var testTileBytes: Int { writer.sync { tileBytes } }
    var testProcess: (any EngineProcess)? { lock.withLock { active } }
    func delayWriter(until gate: DispatchSemaphore) {
        writer.async { _ = gate.wait(timeout: .now() + .seconds(2)) }
    }
    #endif

    private var discardGeneration: Int?

    // Queue behind any scoped cookie or upload exchange, ahead of a reload.
    func discardLayout(generation: Int) {
        writer.async {
            guard self.process?.isRunning == true else { return }
            self.discardGeneration = generation
            self.sendPending()
        }
    }

    private var trimPending = false

    func trim() {
        writer.async {
            guard self.upload == nil, self.tileControls, self.process?.isRunning == true else { return }
            // A scoped lookup expects its reply to be the next command.
            if self.sent.values.contains(where: { $0.cookieEpoch != nil }) {
                self.trimPending = true
                return
            }
            do { try self.write(["type": "trim"]) } // No reply.
            catch { self.failAll(error) }
        }
    }

    func trimSharedLayouts() -> Bool {
        lock.withLock {
            guard let connection = active as? EngineConnection, connection.isRunning else { return false }
            connection.trimSharedLayouts()
            return true
        }
    }

    func stopLoading() {
        lock.withLock {
            stoppedThrough = nextID
            if active?.isRunning == true { active?.interrupt(through: nextID) }
        }
    }

    private var process: (any EngineProcess)?
    private var input: FileHandle?
    private var stream: ReplyReader?
    private var session = 0
    private var hasPage = false
    private var flightLimit = 1
    private var concurrent = false
    private var tileControls = false
    private var waiting: [Job] = []
    private var sent: [Int64: Job] = [:]

    init(executable: URL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/else-engine"),
         cookieStore: CookieStore? = nil, libraryTotals: LibraryTotals? = nil) {
        self.libraryTotals = libraryTotals
        self.cookieStore = cookieStore
        self.executable = executable
    }

    private var preparationError: Error?

    // Queue startup ahead of the first load without sending a page request.
    // Report any failure on that load instead of making it wait twice.
    func prepare() {
        writer.async {
            guard self.process == nil else { return }
            do { try self.start() } catch { self.preparationError = error }
        }
    }

    private func start() throws {
        #if SMOKE_TEST
        if executable.lastPathComponent == "pipe-peer" { return try startDirectly() }
        #endif
        let child = try EngineConnection()
        let (input, output) = try child.start()
        attach(child, input: input, output: output)
    }

    #if SMOKE_TEST
    private func startDirectly() throws {
        let child = Process()
        let commands = Pipe()
        let events = Pipe()
        child.executableURL = executable
        // Do not expose shell credentials or the user's working directory.
        child.environment = ["PATH": "/usr/bin:/bin"]
        child.currentDirectoryURL = URL(fileURLWithPath: "/", isDirectory: true)
        child.standardInput = commands
        child.standardOutput = events
        child.standardError = FileHandle.standardError
        // The writer queue has no persistent run loop for Foundation's
        // termination notifications. Use the handler path so an exited
        // Process and its pipes aren't retained waiting for delivery.
        // failAll still owns teardown and completes outstanding requests.
        child.terminationHandler = { _ in }
        try child.run()
        attach(child, input: commands.fileHandleForWriting, output: events.fileHandleForReading)
    }
    #endif

    private func attach(_ child: any EngineProcess, input: FileHandle, output: FileHandle) {
        _ = fcntl(input.fileDescriptor, F_SETNOSIGPIPE, 1)
        lock.withLock {
            lastStartup = nil
            supervisorPID = child.processIdentifier
        }
        session += 1
        cookieRevision = nil
        process = child
        self.input = input
        stream = ReplyReader(output, session: session)
    }

    func load(_ request: Request, progress: LoadProgress?) async throws -> Page {
        let id = lock.withLock { nextID += 1; return nextID }
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                lock.withLock {
                    if Task.isCancelled {
                        continuation.resume(throwing: CancellationError())
                        return
                    }
                    writer.async {
                        self.waiting.append(Job(id: id, request: request, progress: progress, continuation: continuation))
                        self.sendPending()
                    }
                }
            }
        } onCancel: {
            guard request.tile != nil || request.submission != nil else { return }
            self.lock.withLock {
                // A full pipe can block the writer queue. Interrupt the
                // matching network request directly to release backpressure.
                if self.submitting == id, self.active?.isRunning == true { self.active?.interrupt(through: id) }
                self.writer.async { self.cancel(id) }
            }
        }
    }

    private func canSend(_ job: Job) -> Bool {
        if sent.isEmpty { return true }
        if job.request.submission != nil { return false }
        guard concurrent, sent.values.allSatisfy({ $0.request.tile != nil }) else { return false }
        if job.request.type == "layout" { return job.request.scheduling == TileLayout.scheduling }
        return job.request.tile != nil && sent.count < flightLimit
    }

    private func sendPending() {
        do {
            if let generation = discardGeneration {
                guard sent.isEmpty, upload == nil else { return }
                discardGeneration = nil
                var control = Request(type: "discard", url: "", width: 0, scale: 1)
                control.generation = generation
                try write(control)
            }
            while let job = waiting.first, canSend(job) {
                if lock.withLock({ job.id <= closingThrough }) { throw EngineDisconnected() }
                if job.request.submission != nil && lock.withLock({ job.id <= stoppedThrough }) {
                    waiting.removeFirst().continuation.resume(throwing: CancellationError())
                    continue
                }
                if let process, !process.isRunning { throw EngineDisconnected() }
                if let tile = job.request.tile, process == nil || tile.session != session {
                    waiting.removeFirst().continuation.resume(throwing: StaleLayout())
                    continue
                }
                if job.request.type == "frame" && process == nil {
                    waiting.removeFirst().continuation.resume(throwing: StaleLayout())
                    continue
                }
                if job.request.type == "tileStats" && !tileControls {
                    waiting.removeFirst().continuation.resume(throwing: StaleLayout())
                    continue
                }
                if job.request.type == "rendererFailure" && process == nil {
                    waiting.removeFirst().continuation.resume(returning: .rendererFailure(nil))
                    continue
                }
                if job.request.type == "sessionCookies" && process == nil {
                    waiting.removeFirst().continuation.resume(returning: .sessionCookies([]))
                    continue
                }
                // A new engine has no history. A queued Back or Forward after
                // a disconnect must report the lost session, not start a new one.
                let action = job.request.action ?? job.request.type
                if !hasPage && (action == "back" || action == "forward") {
                    waiting.removeFirst().continuation.resume(throwing: EngineDisconnected())
                    continue
                }
                if let preparationError { throw preparationError }
                if process == nil { try start() }
                let stopped = try lock.withLock {
                    guard job.id > closingThrough else { throw EngineDisconnected() }
                    active = process
                    return job.id <= stoppedThrough
                }
                // Stop can arrive before the first tab channel is attached.
                if stopped && (job.request.type == "layout" || job.request.submission != nil) {
                    waiting.removeFirst().continuation.resume(throwing: CancellationError())
                    continue
                }
                guard let stream else { throw EngineDisconnected() }
                sent[job.wireID] = waiting.removeFirst()
                var command = job.request
                command.operationID = job.id
                if var tile = command.tile {
                    tile.requestID = job.id
                    if let priority = job.queuedPriority { tile.priority = priority }
                    try write(tile)
                } else {
                    if CommandLine.arguments.contains("-no-js") {
                        command.disableJavaScript = true
                        command.javaScriptSites = nil
                    }
                    // Bundled pages need no saved cookies. History commands
                    // carry the current URL, not the destination chosen by Go.
                    let bundled = isBundledPage(command.url) && action != "back" && action != "forward"
                    if command.native == true, cookieStore != nil {
                        command.persistentFonts = true
                        command.persistentScripts = true
                    }
                    let transfer = UploadWriter(command.submission)
                    if command.native == true, command.cookies == true, !bundled, let cookieStore {
                        let epoch = cookieStore.currentEpoch
                        sent[job.wireID]?.cookieEpoch = epoch
                        command.scopedCookies = true
                        if transfer != nil, let origin = CookieStore.origin(command.url) {
                            sent[job.wireID]?.cookieOrigins.insert(origin)
                            command.storedCookies = cookieStore.records(for: origin, epoch: epoch)
                        }
                    } else if command.type == "clearData" || command.type == "clearCookies" || command.cookies == false {
                        cookieRevision = nil
                    }
                    if job.progress != nil { command.progress = true }
                    if command.type == "layout" || command.type == "tileStats" { command.requestID = job.id }
                    if command.submission != nil { lock.withLock { submitting = job.id } }
                    try write(command)
                    if let transfer {
                        upload = transfer
                        scheduleChunk(job.wireID)
                    }
                }
                // One read per command, independent of the order of replies.
                reader.async { self.readNext(stream) }
            }
        } catch { failAll(error) }
    }

    // Yield between chunks so cancellation and early HTTP responses can
    // interrupt an upload without interleaving other commands in its bytes.
    private func scheduleChunk(_ id: Int64) {
        writer.async {
            guard let upload = self.upload, let input = self.input, let job = self.sent[id] else { return }
            do {
                if job.cancelled || self.lock.withLock({ job.id <= self.stoppedThrough }) {
                    try self.abortUpload()
                } else if try upload.writeNext(to: input, progress: job.progress) {
                    self.scheduleChunk(id)
                } else {
                    self.upload = nil
                }
            } catch is UploadReadError {
                self.sent[id]?.uploadFailed = true
                self.upload = nil
            } catch { self.failAll(EngineDisconnected()) }
        }
    }

    private func abortUpload() throws {
        if upload != nil, let input { try UploadWriter.abort(input) }
        upload = nil
    }

    private func write(_ command: some Encodable) throws {
        guard let input else { throw EngineDisconnected() }
        let data = try encodeCommand(command)
        do { try input.write(contentsOf: data) } catch { throw EngineDisconnected() }
    }

    private func readNext(_ source: ReplyReader) {
        guard writer.sync(execute: { stream === source }) else { return }
        do {
            let (id, result) = try source.read(query: { id, origin in
                try self.writer.sync {
                    guard self.stream === source, let job = self.sent[id], let epoch = job.cookieEpoch,
                          self.upload == nil, let store = self.cookieStore,
                          CookieStore.origin(origin) == origin, job.cookieOrigins.count < 5,
                          !job.cookieOrigins.contains(origin) else { throw EngineDisconnected() }
                    self.sent[id]?.cookieOrigins.insert(origin)
                    let records = store.records(for: origin, epoch: epoch)
                    try self.write(Request(storedCookies: records, requestID: id,
                                           type: "cookieReply", url: origin, width: 0, scale: 1))
                }
            }, cookies: { id, changes in
                self.writer.sync {
                    guard self.stream === source, let epoch = self.sent[id]?.cookieEpoch else { return }
                    guard let origins = self.sent[id]?.cookieOrigins,
                          changes.allSatisfy({ cookie in origins.contains(where: cookie.applies(to:)) }) else { return }
                    self.cookieStore?.apply(changes, epoch: epoch)
                }
            }, libraries: { delta in
                self.libraryTotals?.add(delta)
            }, startup: { info in
                self.writer.sync {
                    guard self.stream === source else { return }
                    self.lock.withLock { self.lastStartup = info }
                }
            }) { id in
                self.writer.sync {
                    guard self.stream === source, let job = self.sent[id] else { return nil }
                    return (job.request, job.progress)
                }
            }
            writer.async {
                guard self.stream === source, let job = self.sent.removeValue(forKey: id) else { return }
                if self.trimPending { self.trimPending = false; self.trim() }
                if job.request.submission != nil { self.lock.withLock { self.submitting = nil } }
                do { try self.abortUpload() }
                catch {
                    job.continuation.resume(throwing: EngineDisconnected())
                    self.failAll(EngineDisconnected())
                    return
                }
                #if SMOKE_TEST
                if job.request.tile != nil, case .success(.rgba(let data, _)) = result {
                    self.tileBytes += data.count
                }
                #endif
                switch result {
                case .success(.layout(let frame, let layout)):
                    self.tileControls = frame.tileControls == true
                    self.concurrent = layout.concurrent
                    self.flightLimit = layout.flightLimit
                    self.hasPage = true
                case .success(.rgba(_, let frame)) where frame.type == "rgba":
                    self.hasPage = true
                    self.concurrent = false
                default: break
                }
                if job.cancelled { job.continuation.resume(throwing: CancellationError()) }
                else if job.uploadFailed { job.continuation.resume(throwing: UploadReadError()) }
                else { job.continuation.resume(with: result) }
                self.sendPending()
            }
        } catch {
            writer.async { if self.stream === source { self.failAll(error) } }
        }
    }

    private func cancel(_ id: Int64) {
        if let i = waiting.firstIndex(where: { $0.id == id }) {
            waiting.remove(at: i).continuation.resume(throwing: CancellationError())
            sendPending()
        } else if let job = sent.values.first(where: { $0.id == id && $0.request.submission != nil }) {
            sent[job.wireID]?.cancelled = true
        } else if sent[id]?.request.tile != nil {
            // Keep the slot until the terminal reply, even after sending cancel.
            sent[id]?.cancelled = true
            if concurrent {
                do { try write(TileControl(type: "cancel", requestIDs: [id])) }
                catch { failAll(error) }
            }
        }
    }

    func prioritize(_ tile: TileRequest, priority: Int) {
        writer.async {
            guard self.concurrent else { return }
            if let i = self.waiting.firstIndex(where: { $0.request.tile == tile }) {
                self.waiting[i].queuedPriority = priority
            } else if let job = self.sent.values.first(where: { !$0.cancelled && $0.request.tile == tile }) {
                do { try self.write(TileControl(type: "prioritize", requestIDs: [job.id], priority: priority)) }
                catch { self.failAll(error) }
            }
        }
    }

    private func failAll(_ error: Error) {
        preparationError = nil
        upload = nil
        stream = nil
        try? input?.close()
        input = nil
        process?.close()
        process = nil
        lock.withLock {
            active = nil
            submitting = nil
        }
        hasPage = false
        trimPending = false
        discardGeneration = nil
        tileControls = false
        concurrent = false
        let jobs = waiting + sent.values
        waiting.removeAll()
        sent.removeAll()
        for job in jobs { job.continuation.resume(throwing: error) }
    }

    func close() {
        // Detach immediately. Keep teardown ordered before a subsequent
        // reload, even when start or a pipe write is still in progress.
        lock.withLock {
            supervisorPID = nil
            closingThrough = nextID
            stoppedThrough = nextID
            if let connection = active as? EngineConnection {
                DispatchQueue.global().async { connection.close() }
            }
            active = nil
            writer.async { self.failAll(EngineDisconnected()) }
        }
    }
}
