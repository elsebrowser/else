import Foundation
import Security

if #available(macOS 13, *) {
    let rejected = NSError(domain: NSCocoaErrorDomain, code: NSXPCConnectionCodeSigningRequirementFailure)
    let failure = EngineDisconnected.startup(rejected)
    precondition(failure.signingFailure && failure.localizedDescription.contains("MAC_IDENTITY"))
    precondition(!failure.localizedDescription.contains("⌘R"))
    let unrelated = NSError(domain: NSPOSIXErrorDomain, code: rejected.code)
    precondition(!EngineDisconnected.startup(unrelated).signingFailure)
    let interrupted = NSError(domain: NSCocoaErrorDomain, code: NSXPCConnectionInterrupted)
    precondition(EngineDisconnected.startup(interrupted).localizedDescription.contains("⌘R"))
}

// Evaluate the same rules as XPC against the actual signed bundles. Always
// include a wrong-role control so a permissive rule cannot pass this test.
func check(_ source: URL, _ name: String, _ expected: URL, _ other: URL) throws {
    guard let text = PeerSigning.requirement(for: name, from: source) else {
        throw CocoaError(.fileReadCorruptFile)
    }
    var requirement: SecRequirement?
    guard SecRequirementCreateWithString(text as CFString, [], &requirement) == errSecSuccess,
          let requirement else { throw CocoaError(.fileReadCorruptFile) }
    func matches(_ url: URL) throws -> Bool {
        var code: SecStaticCode?
        guard SecStaticCodeCreateWithPath(url as CFURL, [], &code) == errSecSuccess,
              let code else { throw CocoaError(.fileReadUnknown) }
        return SecStaticCodeCheckValidity(code, [], requirement) == errSecSuccess
    }
    guard try matches(expected), try !matches(other) else { throw CocoaError(.fileReadNoPermission) }
}

let app = URL(fileURLWithPath: CommandLine.arguments[1], isDirectory: true).standardizedFileURL
let services = app.appendingPathComponent("Contents/XPCServices")
let engine = services.appendingPathComponent(PeerSigning.engine + ".xpc")
let workers = services.appendingPathComponent(PeerSigning.workers + ".xpc")
try check(app, PeerSigning.engine, engine, workers)
try check(app, PeerSigning.workers, workers, engine)
try check(engine, PeerSigning.app, app, workers)
try check(workers, PeerSigning.app, app, engine)
print("PASS \(app.lastPathComponent) bidirectional XPC signing requirements")
