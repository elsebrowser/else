package weburl

import (
	"net/netip"
	"net/url"
	"strings"
)

// LocalHTTP is the development exception to HTTPS-only browsing.
func LocalHTTP(u *url.URL) bool {
	host := u.Hostname()
	ip, _ := netip.ParseAddr(host)
	return u.Scheme == "http" && (strings.EqualFold(host, "localhost") || ip.Zone() == "" && ip.IsLoopback())
}

// Resolve returns a supported absolute URL without fetching it.
// Plain HTTP references are confined to local HTTP documents.
func Resolve(base *url.URL, href string) *url.URL {
	return resolve(nil, base, href, false)
}

// ResolveLink upgrades legacy HTTP anchors only when the document is
// already served from the corresponding HTTPS origin. Never downgrade
// after a failed connection or change how subresources and forms resolve.
func ResolveLink(document, base *url.URL, href string) *url.URL {
	link := resolve(document, base, href, false)
	// DuckDuckGo's HTML results send readers through a page that calls
	// location.replace. Use the destination already present in the anchor
	// so the browser can show it and check it like any other clicked link.
	if link == nil || link.Path != "/l/" || link.RawPath != "" ||
		!SameOrigin(link, &url.URL{Scheme: "https", Host: "duckduckgo.com"}) ||
		!SameOrigin(document, &url.URL{Scheme: "https", Host: "html.duckduckgo.com"}) ||
		(document.Path != "/html" && document.Path != "/html/") {
		return link
	}
	query, err := url.ParseQuery(link.RawQuery)
	if err != nil || len(query["uddg"]) != 1 {
		return link
	}
	if target := Resolve(nil, query.Get("uddg")); target != nil && target.User == nil {
		return target
	}
	return link
}

// Upgrade is the enforced upgrade-insecure-requests policy for a document.
// Apply it to fetch targets, never to the DOM attribute or a typed address.
type Upgrade bool

func (upgrade Upgrade) Resolve(base *url.URL, href string) *url.URL {
	return resolve(nil, base, href, upgrade)
}

// Target also handles redirect locations without changing the original URL.
func (upgrade Upgrade) Target(u *url.URL) *url.URL {
	if !upgrade || u == nil || u.Scheme != "http" || u.User != nil || u.Hostname() == "" || u.Opaque != "" {
		return u
	}
	next := *u
	next.Scheme = "https"
	if next.Port() == "80" {
		next.Host = strings.TrimSuffix(next.Host, ":80")
	}
	return &next
}

func resolve(document, base *url.URL, href string, upgrade Upgrade) *url.URL {
	ref, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return nil
	}
	if base != nil {
		ref = base.ResolveReference(ref)
	}
	if ref.Hostname() == "" || ref.Opaque != "" {
		return nil
	}
	ref = upgrade.Target(ref)
	if document != nil && document.Scheme == "https" && ref.Scheme == "http" && ref.User == nil {
		ref = Upgrade(true).Target(ref)
		if SameOrigin(document, ref) {
			return ref
		}
		return nil
	}
	if ref.Scheme == "https" || (base != nil && LocalHTTP(base) && LocalHTTP(ref)) {
		return ref
	}
	return nil
}

// SameOrigin compares the document and target, independently of any HTML base.
func SameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil || a.User != nil || b.User != nil || a.Hostname() == "" || a.Scheme != b.Scheme || (a.Scheme != "http" && a.Scheme != "https") {
		return false
	}
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if u.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	return strings.ToLower(a.Hostname()) == strings.ToLower(b.Hostname()) && port(a) == port(b)
}

// ChallengeHosts permits classic scripts and isolated frames. A nil list
// selects the defaults. An explicitly empty list disables all exceptions.
type ChallengeHosts []string

func (hosts ChallengeHosts) Effective() ChallengeHosts {
	if hosts == nil {
		return ChallengeHosts{"challenges.cloudflare.com", "ct.captcha-delivery.com", "geo.captcha-delivery.com", "static.captcha-delivery.com"}
	}
	return hosts
}

func (hosts ChallengeHosts) Allows(u *url.URL) bool {
	for _, host := range hosts.Effective() {
		if u != nil && strings.EqualFold(u.Hostname(), host) && SameOrigin(u, &url.URL{Scheme: "https", Host: host}) {
			return true
		}
	}
	return false
}

// AllowedTab limits script-requested native tabs. Opening documentation
// grants no permission to embed or execute scripts from that origin.
func AllowedTab(address string) bool {
	if len(address) > 8192 {
		return false
	}
	u, err := url.Parse(address)
	return err == nil && (SameOrigin(u, &url.URL{Scheme: "https", Host: "challenges.cloudflare.com"}) || SameOrigin(u, &url.URL{Scheme: "https", Host: "developers.cloudflare.com"}))
}

// DataURL returns an address that holds its own data, or nil for any other.
func DataURL(address string) *url.URL {
	if len(address) < 5 || !strings.EqualFold(address[:5], "data:") {
		return nil
	}
	return &url.URL{Scheme: "data", Opaque: address[5:]}
}
