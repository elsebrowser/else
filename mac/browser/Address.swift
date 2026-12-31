import Darwin
import Foundation

// Only classify text submitted by the user. Never retry a failed load as a search.
func addressDestination(_ input: String) -> String? {
    let text = input.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !text.isEmpty else { return nil }

    // Leave explicit schemes, local paths and credentials to normal URL handling.
    let authority = text.prefix { !"/?#".contains($0) }
    if text.starts(with: /^[A-Za-z][A-Za-z0-9+.\-]*:/) ||
        text.hasPrefix("/") || text.hasPrefix("~/") || text.hasPrefix("./") || text.hasPrefix("../") ||
        (authority.contains("@") && !authority.contains(where: \.isWhitespace)) ||
        hasAddressHost(authority) {
        return canonicalAddress(text)
    }

    let allowed = CharacterSet.alphanumerics.union(CharacterSet(charactersIn: "-._~"))
    guard let query = text.addingPercentEncoding(withAllowedCharacters: allowed) else { return nil }
    return "https://html.duckduckgo.com/html/?q=" + query
}

private func hasAddressHost(_ authority: Substring) -> Bool {
    // Foundation converts internationalized names to ASCII before label checks.
    guard var host = URL(string: "https://" + authority)?.host else { return false }
    if host.hasSuffix(".") { host.removeLast() }
    if host.lowercased() == "localhost" || host.contains(":") { return true }
    guard host.contains("."), host.utf8.count <= 253 else { return false }
    if host.split(separator: ".").last?.allSatisfy(\.isNumber) == true {
        var ip = in_addr()
        return inet_pton(AF_INET, host, &ip) == 1
    }
    return host.split(separator: ".", omittingEmptySubsequences: false).allSatisfy { label in
        label.utf8.count <= 63 && label.first != "-" && label.last != "-" &&
            label.wholeMatch(of: /[A-Za-z0-9-]+/) != nil
    }
}

// A page's title is shown in the window, the status bar, history and
// suggestions. It is one line of a sensible length, with nothing that changes
// the direction or the look of the text around it.
func pageTitle(_ title: String) -> String {
    let hidden: Set<Unicode.Scalar> = ["\u{200E}", "\u{200F}", "\u{061C}", "\u{2028}", "\u{2029}"]
    let scalars = title.unicodeScalars.lazy.map { scalar -> Unicode.Scalar in
        scalar.properties.generalCategory == .control ? " " : scalar
    }.filter { scalar in
        !(0x202A...0x202E).contains(scalar.value) && !(0x2066...0x2069).contains(scalar.value) && !hidden.contains(scalar)
    }
    var text = String.UnicodeScalarView()
    text.append(contentsOf: scalars.prefix(1024))
    let words = String(text).split(whereSeparator: \.isWhitespace)
    return String(words.joined(separator: " ").prefix(200))
}

// Show international hostnames in ASCII and escape invisible URL characters.
// The field keeps the original value for navigation and editing.
func addressDisplay(_ address: String) -> String {
    guard address.utf8.contains(where: { $0 < 32 || $0 >= 127 }),
          let url = URL(string: address), url.host != nil else { return address }
    return url.absoluteString
}
