package weburl

// IsHelpPage recognises only the manual pages bundled with the browser.
func IsHelpPage(address string) bool {
	switch address {
	case "else:help", "else:help/tabs", "else:help/reading", "else:help/library", "else:help/feeds",
		"else:help/privacy", "else:help/cookies", "else:help/compatibility", "else:help/commands", "else:help/shortcuts":
		return true
	}
	return false
}

// IsElsePage matches the local documents served by the renderer.
func IsElsePage(address string) bool {
	switch address {
	case "else:welcome", "else:about", "else:privacy", "else:commands", "else:settings", "else:favourites", "else:rss", "else:history":
		return true
	}
	return IsHelpPage(address)
}
