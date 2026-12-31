package weburl

// IsHelpPage recognises only the manual pages bundled with the browser.
func IsHelpPage(address string) bool {
	switch address {
	case "about:help", "about:help/tabs", "about:help/reading", "about:help/library", "about:help/feeds",
		"about:help/privacy", "about:help/cookies", "about:help/commands", "about:help/shortcuts":
		return true
	}
	return false
}
