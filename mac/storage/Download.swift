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

    static func source(_ address: String) -> String? {
        guard let origin = URL(string: address), let host = origin.host, !host.isEmpty,
              origin.user == nil, origin.password == nil else { return nil }
        return host + (origin.port.map { ":\($0)" } ?? "")
    }

    // The name is the server's. Keep its last part, without control characters or a leading dot.
    static func clean(_ suggestion: String) -> String {
        let leaf = suggestion.components(separatedBy: CharacterSet(charactersIn: "/\\:")).last ?? ""
        let hidden = CharacterSet.controlCharacters.union(.newlines)
        let visible = leaf.unicodeScalars.filter { !hidden.contains($0) && !$0.properties.isDefaultIgnorableCodePoint }
        let clean = String(visible).trimmingCharacters(in: .whitespacesAndNewlines.union(CharacterSet(charactersIn: ".")))
        guard !clean.isEmpty else { return "Download" }

        // Leave space for a collision number. Never cut off the final extension.
        let limit = 240
        guard clean.utf8.count > limit else { return clean }
        let split = clean.lastIndex(of: ".") ?? clean.endIndex
        let suffix = clean[split...]
        var left = limit - suffix.utf8.count
        guard left >= "Download".utf8.count else { return "Download" }
        var stem = ""
        for character in clean[..<split] {
            let count = character.utf8.count
            if count > left { break }
            left -= count
            stem.append(character)
        }
        return (stem.isEmpty ? "Download" : stem) + suffix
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
