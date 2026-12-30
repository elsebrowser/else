import Foundation

// AVFoundation opens the movie by path. Keep an exclusive lock until the
// preview finishes. A killed decoder leaves an unlocked file for the next
// helper, even when several tabs are decoding at the same time.
final class MovieScratch {
    let url: URL
    private let file: FileHandle

    // Foundation's temporary directory ignores TMPDIR, which is the only
    // writable one when a sandboxed shell runs the helper.
    static var temporary: URL {
        if let dir = ProcessInfo.processInfo.environment["TMPDIR"], !dir.isEmpty {
            return URL(fileURLWithPath: dir, isDirectory: true)
        }
        return FileManager.default.temporaryDirectory
    }

    init(_ data: Data, ext: String, root: URL = MovieScratch.temporary) throws {
        let directory = root.appendingPathComponent("ElsePreviews", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        for name in try FileManager.default.contentsOfDirectory(atPath: directory.path) {
            let path = directory.appendingPathComponent(name)
            guard ["mov", "mp4"].contains(path.pathExtension),
                  UUID(uuidString: path.deletingPathExtension().lastPathComponent) != nil else { continue }
            let fd = open(path.path, O_RDONLY | O_EXLOCK | O_NONBLOCK | O_NOFOLLOW)
            if fd < 0 { continue }
            defer { close(fd) }
            var info = stat()
            if fstat(fd, &info) == 0, info.st_mode & S_IFMT == S_IFREG { unlink(path.path) }
        }
        url = directory.appendingPathComponent(UUID().uuidString).appendingPathExtension(ext)
        let fd = open(url.path, O_WRONLY | O_CREAT | O_EXCL | O_EXLOCK | O_CLOEXEC, 0o600)
        guard fd >= 0 else { throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO) }
        file = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        try file.write(contentsOf: data)
    }

    deinit { unlink(url.path) }
}
