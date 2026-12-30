import Foundation

struct UploadReadError: LocalizedError {
    var errorDescription: String? { "Could not read the selected files. Check their sizes and select them again." }
}

// Owned by ProcessEngine's serial writer. Keep only one file and one chunk
// open at a time. A blocked pipe write applies backpressure to disk reads.
final class UploadWriter {
    private var files: ArraySlice<Submission.Upload>
    private var handle: FileHandle?
    private var remaining = 0
    private let total: Int
    private var sent = 0
    private var percent = -1

    init?(_ submission: Submission?) {
        let selected = submission?.fields.compactMap(\.file).filter { $0.size > 0 } ?? []
        guard !selected.isEmpty else { return nil }
        files = selected[...]
        total = selected.reduce(0) { $0 + $1.size }
    }

    deinit { try? handle?.close() }

    private func readChunk() throws -> Data {
        if handle == nil {
            guard let file = files.popFirst(), let url = file.url else { throw CocoaError(.fileReadUnknown) }
            let opened = try FileHandle(forReadingFrom: url)
            handle = opened
            guard try opened.seekToEnd() == UInt64(file.size) else { throw CocoaError(.fileReadUnknown) }
            try opened.seek(toOffset: 0)
            remaining = file.size
        }
        guard let bytes = try handle?.read(upToCount: min(remaining, Submission.Upload.chunkSize)), !bytes.isEmpty
        else { throw CocoaError(.fileReadUnknown) }
        remaining -= bytes.count
        if remaining == 0 {
            try handle?.close()
            handle = nil
        }
        return bytes
    }

    // A zero-length chunk discards the unsent remainder. Never send one
    // after the declared length, where it would be parsed as a new command.
    static func abort(_ pipe: FileHandle) throws {
        try pipe.write(contentsOf: Data(count: 4))
    }

    func writeNext(to pipe: FileHandle, progress: LoadProgress?) throws -> Bool {
        let bytes: Data
        do { bytes = try readChunk() }
        catch {
            try Self.abort(pipe)
            throw UploadReadError()
        }
        var length = UInt32(bytes.count).bigEndian
        try withUnsafeBytes(of: &length) { try pipe.write(contentsOf: $0) }
        try pipe.write(contentsOf: bytes)
        sent += bytes.count
        let current = sent * 100 / total
        if current != percent, let progress {
            percent = current
            DispatchQueue.main.async { progress(.uploading(current)) }
        }
        return sent < total
    }
}
