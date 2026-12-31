func isHelpPage(_ address: String) -> Bool {
    switch address {
    case "else:help", "else:help/tabs", "else:help/reading", "else:help/library", "else:help/feeds",
         "else:help/privacy", "else:help/cookies", "else:help/commands", "else:help/shortcuts": true
    default: false
    }
}

// Pages built into the engine, which need no network, cookies or history.
func isBundledPage(_ address: String) -> Bool {
    switch address {
    case "else:welcome", "else:about", "else:commands", "else:settings", "else:favourites", "else:rss", "else:history": true
    default: isHelpPage(address)
    }
}

// Only typed addresses and saved sessions accept the original spelling.
func canonicalAddress(_ address: String) -> String {
    guard address.hasPrefix("about:") else { return address }
    if address == "about:else" { return "else:about" }
    let candidate = "else:" + address.dropFirst(6)
    return candidate != "else:about" && isBundledPage(candidate) ? candidate : address
}
