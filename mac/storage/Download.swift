import Foundation

// Owned by the pipe reader. Keep draining chunks after a disk error so the
// next response starts on a header boundary.
final class Download {
    let id: Int64
    private let temporary: URL
    private let name: String
    private var file: FileHandle?
    private var failure: Error?
    private var left: Int

    struct TooLarge: LocalizedError {
        var errorDescription: String? { "The file is too large" }
    }

    #if SMOKE_TEST
    static let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
    #else
    static let directory = URL.downloadsDirectory
    #endif

    static let limit = 512 << 20

    // The name is the server's. Keep its last part, without control characters or a leading dot.
    static func clean(_ suggestion: String) -> String {
        let leaf = suggestion.components(separatedBy: CharacterSet(charactersIn: "/\\:")).last ?? ""
        let clean = leaf.components(separatedBy: .controlCharacters).joined()
            .trimmingCharacters(in: .whitespacesAndNewlines.union(CharacterSet(charactersIn: ".")))
        return clean.isEmpty ? "Download" : clean
    }

    init(id: Int64, suggestion: String, limit: Int = Download.limit) {
        self.id = id
        left = limit
        name = Self.clean(suggestion)
        temporary = Self.directory.appendingPathComponent(".\(UUID().uuidString).download")
        let fd = open(temporary.path, O_WRONLY | O_CREAT | O_EXCL, 0o600)
        if fd < 0 {
            failure = POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO)
        } else {
            file = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        }
    }

    deinit {
        if file != nil { try? FileManager.default.removeItem(at: temporary) }
    }

    func append(_ data: Data) {
        guard failure == nil else { return }
        // The engine applies the same limit. Checked again here as the engine reads web content.
        guard data.count <= left else {
            failure = TooLarge()
            return
        }
        left -= data.count
        do { try file?.write(contentsOf: data) } catch { failure = error }
    }

    func finish() throws -> URL {
        if let failure { throw failure }
        try file?.close()
        let stem = (name as NSString).deletingPathExtension
        let suffix = name.dropFirst(stem.count)
        var number = 1
        while true {
            let candidate = number == 1 ? name : "\(stem) (\(number))\(suffix)"
            let destination = temporary.deletingLastPathComponent().appendingPathComponent(candidate)
            // Atomic even if two tabs choose the same name at once.
            if renamex_np(temporary.path, destination.path, UInt32(RENAME_EXCL)) == 0 {
                file = nil
                return destination
            }
            guard errno == EEXIST else { throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO) }
            number += 1
        }
    }
}
