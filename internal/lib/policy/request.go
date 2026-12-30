//go:build !renderer

package policy

import (
	"net/url"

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
	if rule := localRule(u, rules); rule != "" {
		return rule
	}
	return networkRules().match(u, hostname(origin), types[kind])
}

func (f *filters) match(u *url.URL, origin string, kind uint16) string {
	return f.matchURL(u, origin, kind, site)
}
