import Foundation

let root = URL(fileURLWithPath: CommandLine.arguments[1], isDirectory: true)
let bytes = Data("synthetic preview".utf8)
let movie = try MovieScratch(bytes, ext: "mov", root: root)
if CommandLine.arguments.count == 3 {
    // Simulate a decoder crash without running Swift cleanup.
    withExtendedLifetime(movie) { _exit(0) }
}
let dir = movie.url.deletingLastPathComponent()
let sentinel = dir.appendingPathComponent("keep.mp4")
try bytes.write(to: sentinel)
let child = Process()
child.executableURL = Bundle.main.executableURL!
child.arguments = [root.path, "crash"]
try child.run()
child.waitUntilExit()
precondition(child.terminationStatus == 0)
let files = try FileManager.default.contentsOfDirectory(atPath: dir.path)
precondition(files.count == 3)
do {
    let next = try MovieScratch(bytes, ext: "mp4", root: root)
    let remaining = try FileManager.default.contentsOfDirectory(atPath: dir.path)
    precondition(Set(remaining) == [movie.url.lastPathComponent, next.url.lastPathComponent, "keep.mp4"])
}
let active = try Data(contentsOf: movie.url)
let final = try FileManager.default.contentsOfDirectory(atPath: dir.path)
precondition(active == bytes && final.count == 2)
print("PASS interrupted movie cleanup and active preview isolation")
