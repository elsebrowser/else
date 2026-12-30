package policy

import (
	_ "embed"
	"net/url"
	"path"
	"strings"
)

//go:embed blocklist.txt
var blocklist string

// AdditionalRules returns the bundled rules displayed in settings.
func AdditionalRules() string { return strings.TrimSpace(blocklist) }

var resourceRules = strings.Fields(blocklist)

// localRule matches domains and their subdomains. Shared hosts can
// specify a path pattern to block only a tracking endpoint.
func localRule(u *url.URL, rules []string) string {
	if rules == nil {
		rules = resourceRules
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	for _, rule := range rules {
		domain, pattern, scoped := strings.Cut(rule, "/")
		if host != domain && !strings.HasSuffix(host, "."+domain) {
			continue
		}
		if !scoped {
			return rule
		}
		if match, _ := path.Match("/"+pattern, strings.TrimRight(u.Path, "/")); match {
			return rule
		}
	}
	return ""
}

//go:embed cosmetic.txt
var cosmetic string
