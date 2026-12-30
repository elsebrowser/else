import AppKit

extension Smoke {
    static func checkDownloads(_ executable: URL, address: String) async throws {
        precondition(Download.source("https://café.example:8443") == "xn--caf-dma.example:8443")
        precondition(Download.source("https://example.org@other.invalid") == nil)
        precondition(Download.clean("../.résumé.pdf") == "résumé.pdf")
        precondition(Download.clean("a\u{202E}b\u{2028}c\u{2029}\u{200B}.zip") == "abc.zip")
        precondition(Download.clean(" .\u{2066}.. ") == "Download")
        let long = Download.clean(String(repeating: "界", count: 100) + ".zip")
        precondition(long.utf8.count <= 240 && long.hasSuffix(".zip") && Download.clean(long) == long)
        precondition(Download.clean("x." + String(repeating: "a", count: 256)) == "Download")
        let directory = Download.directory
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: directory) }
        // An interrupted stream drops the unfinished download without publishing it.
        do {
            let partial = Download(id: 1, suggestion: "interrupted.zip")
            partial.append(Data([1, 2, 3]))
        }
        // A stream past the size limit is refused, and no later chunk is written.
        do {
            let large = Download(id: 2, suggestion: "large.zip", limit: 3)
            large.append(Data([1, 2, 3]))
            large.append(Data([4]))
            large.append(Data([5]))
            precondition((try? large.finish()) == nil)
        }
        let leftovers = try FileManager.default.contentsOfDirectory(atPath: directory.path)
        precondition(leftovers.isEmpty)
        let browser = Browser(engine: ProcessEngine(executable: executable))
        defer { browser.window.close() }
        browser.openAddress(address + "/")
        let page = try await ready(browser)
        // Nothing is saved until the user agrees, having seen the name and size.
        var offers = [String]()
        var agree = false
        browser.downloadChoice = { name, host, size in
            offers.append("\(name) \(size ?? 0) \(host)")
            return agree
        }
        browser.follow(address + "/photo.png")
        let declined = try await ready(browser)
        precondition(page === declined && browser.status.stringValue == "Download cancelled")
        precondition(offers == ["photo.png 42 \(address.components(separatedBy: "://").last ?? "")"])
        let unsaved = try FileManager.default.contentsOfDirectory(atPath: directory.path)
        precondition(unsaved.isEmpty)
        agree = true
        for (path, name) in [("pdf", "résumé.pdf"), ("pdf", "résumé (2).pdf"), ("photo.png", "photo.png"),
                             ("doc.docx", "doc.docx"), ("big.zip", "big.zip"), ("broken.zip", "")] {
            browser.follow(address + "/" + path)
            let restored = try await ready(browser)
            precondition(page === restored && !page.isHidden && browser.address.stringValue == address + "/")
            precondition(browser.button("Back")?.isEnabled == false)
            if name.isEmpty {
                precondition(browser.status.stringValue.contains("Download failed"))
            } else {
                let data = try Data(contentsOf: directory.appendingPathComponent(name))
                precondition(data == Data(repeating: 10, count: path == "big.zip" ? 5 << 20 : 42))
            }
        }
        let files = try FileManager.default.contentsOfDirectory(atPath: directory.path)
        precondition(files.count == 5)
    }
}
