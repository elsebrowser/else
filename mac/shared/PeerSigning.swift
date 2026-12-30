import Foundation
import Security

// Embedded NSXPCListener.service() listeners must configure the accepted
// connection itself. Check both directions before any messages are handled.
public enum PeerSigning {
    #if SMOKE_TEST
    public static let app = "com.elsebrowser.Else.Smoke"
    #else
    public static let app = "com.elsebrowser.Else"
    #endif
    public static let engine = "com.elsebrowser.Else.EngineService"
    public static let workers = "com.elsebrowser.Else.WorkerService"

    public static func configure(_ connection: NSXPCConnection, expecting identifier: String) -> Bool {
        guard #available(macOS 13, *),
              let rule = requirement(for: identifier, from: Bundle.main.bundleURL) else { return false }
        connection.setCodeSigningRequirement(rule)
        return true
    }

    static func requirement(for identifier: String, from bundle: URL) -> String? {
        guard [app, engine, workers].contains(identifier),
              let own = signingInfo(bundle),
              let team = own[kSecCodeInfoTeamIdentifier] as? String,
              !team.isEmpty, team.utf8.allSatisfy({ (65...90).contains($0) || (48...57).contains($0) })
        else { return nil }
        return "identifier \"\(identifier)\" and anchor apple generic and certificate leaf[subject.OU] = \"\(team)\""
    }

    private static func signingInfo(_ bundle: URL) -> NSDictionary? {
        var code: SecStaticCode?
        var info: CFDictionary?
        guard SecStaticCodeCreateWithPath(bundle as CFURL, [], &code) == errSecSuccess, let code,
              SecCodeCopySigningInformation(code, SecCSFlags(rawValue: kSecCSSigningInformation), &info) == errSecSuccess
        else { return nil }
        return info as NSDictionary?
    }
}
