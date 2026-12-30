import AppKit

// Other worktrees can have running copies with the same bundle identifier.
let target = URL(fileURLWithPath: CommandLine.arguments[1]).resolvingSymlinksInPath()
let copies = NSWorkspace.shared.runningApplications.filter {
    $0.bundleURL?.resolvingSymlinksInPath().path == target.path
}

func waitForExit(seconds: TimeInterval) {
    let deadline = Date(timeIntervalSinceNow: seconds)
    while copies.contains(where: { !$0.isTerminated }) && Date() < deadline {
        RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.05))
    }
}

for app in copies { app.terminate() }
waitForExit(seconds: 5)
for app in copies where !app.isTerminated { app.forceTerminate() }
waitForExit(seconds: 2)
if copies.contains(where: { !$0.isTerminated }) {
    FileHandle.standardError.write(Data("Could not quit \(target.path). Build stopped before replacing it.\n".utf8))
    exit(1)
}
