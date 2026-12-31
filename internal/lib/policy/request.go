//go:build !renderer

package policy

import (
	"net/url"
	"slices"

	"golang.org/x/net/publicsuffix"
)

func site(host string) string {
	if d, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return d
	}
	return host
}

// WarmNetworkRules builds the same index that BlockingRule waits for on first use.
func WarmNetworkRules() { networkRules() }

// BlockingRule keeps Else's explicit tracking policy independent of
// EasyList exceptions. Only subresource loaders call this function.
func BlockingRule(u, origin *url.URL, kind string, rules []string) string {
	// An explicit exception from the network panel affects this host only.
	// Other resource policies (including cross-site checks) still apply.
	if len(rules) > 0 && slices.Contains(rules, "@@"+hostname(u)) {
		return ""
	}
	rule := localRule(u, rules)
	if rule != "" && rule != hostname(u) {
		return rule
	}
	// If an exact deny entry and EasyList both apply, report the rule
	// that would still block this request after removing the entry.
	if bundled := networkRules().match(u, hostname(origin), types[kind]); bundled != "" {
		return bundled
	}
	return rule
}

func (f *filters) match(u *url.URL, origin string, kind uint16) string {
	return f.matchURL(u, origin, kind, site)
}
