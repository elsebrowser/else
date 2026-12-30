import AppKit

extension Smoke {
    static func checkDownloads(_ executable: URL, address: String) async throws {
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
        precondition(offers == ["photo.png 42 \(URL(string: address)?.host ?? "")"])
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
