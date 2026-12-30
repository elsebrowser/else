package client

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/elsebrowser/else/internal/lib/policy"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/lib/weburl"

	"golang.org/x/net/publicsuffix"
)

// Check the document origin, never a stylesheet or HTML base URL.
// Public connections are additionally restricted at dial time.
func (r *Resources) allowed(u *url.URL, kind ResourceKind) bool {
	return r.blockReason(u, kind, true) == ""
}

// ScriptBlockReason explains a refused request without reporting a filter hit twice.
func (r *Resources) ScriptBlockReason(u *url.URL, kind ResourceKind) string {
	return r.blockReason(u, kind, false)
}

func (r *Resources) blockReason(u *url.URL, kind ResourceKind, report bool) string {
	if kind == Font && r.client.TrustedFontsOnly {
		return "trusted fonts only"
	}
	switch kind {
	case Image, Sheet, Font, Frame, Markdown, JSON, Script, Fetch, Video, VideoSize, Module, SharedImage:
	default:
		return "unsupported resource type"
	}
	if r.origin == nil || r.origin.User != nil || r.origin.Hostname() == "" || r.origin.Opaque != "" || u == nil || u.User != nil {
		return "invalid origin"
	}
	if reason := destinationError(u); reason != "" {
		return reason
	}
	if r.origin.Scheme != "https" && !weburl.LocalHTTP(r.origin) {
		return "insecure origin"
	}
	if (kind == Script || kind == Module) && !r.Policies.Request(r.origin, u) || kind == Fetch && !r.Policies.Connect(r.origin, u) {
		return "the page’s security policy"
	}
	if names := policyDirectives[kind]; names != nil && !r.Policies.Load(r.origin, u, names...) {
		return "the page’s security policy"
	}
	if r.blockedByDomain(u, kind, report) {
		return "domain blocking"
	}
	// Only the top document can embed a foreign challenge frame. An
	// isolated child can also load display assets from listed hosts.
	display := r.challengeChild && (kind == Sheet || kind == Font || kind == Image || kind == SharedImage)
	if (kind == Script || kind == Frame && !r.challengeChild || display) && !LocalDestination(r.origin) && !LocalDestination(u) && r.ChallengeHosts.Allows(u) {
		return ""
	}
	if r.challengeChild && !weburl.SameOrigin(r.origin, u) {
		return "isolated frame policy"
	}
	if kind == Frame || kind == Markdown || kind == JSON || LocalDestination(r.origin) {
		if !weburl.SameOrigin(r.origin, u) {
			return "same-origin policy"
		}
		return ""
	}
	// The optional site boundary is independent of response checks like CORS.
	if (kind == Script || kind == Fetch) && !r.disableCrossSiteBlocking && !sameSite(r.origin, u) {
		return "cross-site policy (see Settings → Cross-site requests or Additional rules)"
	}
	if u.Scheme != "https" || LocalDestination(u) {
		return "insecure or local destination"
	}
	return ""
}

// policyDirectives are the parts of a page's Content-Security-Policy that say
// where each kind of thing can come from.
var policyDirectives = map[ResourceKind][]string{
	Image:       {"img-src", "default-src"},
	SharedImage: {"img-src", "default-src"},
	Sheet:       {"style-src-elem", "style-src", "default-src"},
	Font:        {"font-src", "default-src"},
	Video:       {"media-src", "default-src"},
	VideoSize:   {"media-src", "default-src"},
	Frame:       {"frame-src", "child-src", "default-src"},
}

var filterType = [...]string{Sheet: "stylesheet", Image: "image", SharedImage: "image", Video: "media", VideoSize: "media", Font: "font", Frame: "subdocument", Script: "script", Module: "script", Fetch: "xmlhttprequest", JSON: "xmlhttprequest", Markdown: "other"}

// ResourceFilter shares decisions between the sequential loader and visual
// filtering. The zero value starts a new page. Observers still see each block.
type ResourceFilter struct {
	denyRules []string
	decisions map[filterKey]string
}

type filterKey struct {
	origin, scheme, host, path, rawPath, query string
	forceQuery                                 bool
	kind                                       ResourceKind
}

func (r *Resources) Filter() *ResourceFilter { return &r.filter }

func (f *ResourceFilter) Rule(u, origin *url.URL, kind ResourceKind) string {
	k := filterKey{scheme: u.Scheme, host: u.Host, path: u.Path, rawPath: u.RawPath, query: u.RawQuery, forceQuery: u.ForceQuery, kind: kind}
	if origin != nil {
		k.origin = origin.Host
	}
	if rule, ok := f.decisions[k]; ok {
		return rule
	}
	rule := policy.BlockingRule(u, origin, filterType[kind], f.denyRules)
	// Blocked URLs don't consume the loader's request budget.
	if len(f.decisions) < MaxResourceRequests*2 {
		if f.decisions == nil {
			f.decisions = make(map[filterKey]string)
		}
		f.decisions[k] = rule
	}
	return rule
}

// BlockedByDomain records a matching rule before the origin check.
func (r *Resources) BlockedByDomain(u *url.URL, kind ResourceKind) bool {
	return r.blockedByDomain(u, kind, true)
}

func (r *Resources) blockedByDomain(u *url.URL, kind ResourceKind, report bool) bool {
	if r.client.DisableDomainBlocking {
		return false
	}
	rule := r.filter.Rule(u, r.origin, kind)
	if rule == "" {
		return false
	}
	if observe := r.client.OnRequest; report && observe != nil {
		info := RequestInfo{URL: DisplayURL(u.String()), Kind: resourceNames[kind], BlockedBy: rule}
		if !r.client.TraceStart.IsZero() {
			info.Start = time.Since(r.client.TraceStart)
		}
		r.callbacks.Lock()
		observe(info)
		r.callbacks.Unlock()
	}
	return true
}

// anonymous reports whether a kind is only used from another origin if that lets
// the page read it, and so says which page asks.
func anonymous(kind ResourceKind) bool {
	return kind == Font || kind == Module || kind == SharedImage
}

// Cross-origin fonts, modules and masks use anonymous CORS. Other images and CSS are display-only
// resources and honour the response's embedding restrictions.
func (r *Resources) accepts(req *http.Request, h http.Header, kind ResourceKind) bool {
	if kind == Frame {
		same := weburl.SameOrigin(r.origin, req.URL)
		if !same && !r.ChallengeHosts.Allows(req.URL) {
			return false
		}
		for _, value := range h.Values("X-Frame-Options") {
			if !same || !strings.EqualFold(strings.TrimSpace(value), "sameorigin") {
				return false
			}
		}
		return csp.Parse(h.Values("Content-Security-Policy")).Load(req.URL, r.origin, "frame-ancestors")
	}
	if anonymous(kind) || kind == Fetch {
		origin := req.Header.Get("Origin")
		if origin == "" {
			return weburl.SameOrigin(r.origin, req.URL)
		}
		values := h.Values("Access-Control-Allow-Origin")
		return len(values) == 1 && (values[0] == "*" || values[0] == origin)
	}
	if weburl.SameOrigin(r.origin, req.URL) {
		return true
	}
	switch strings.Join(h.Values("Cross-Origin-Resource-Policy"), ",") {
	case "same-origin":
		return false
	case "same-site":
		return sameSite(r.origin, req.URL)
	}
	return true
}

// sameSite is whether two hosts share the domain that someone registered.
func sameSite(x, y *url.URL) bool {
	a, b := strings.ToLower(x.Hostname()), strings.ToLower(y.Hostname())
	if a == b {
		return true
	}
	if net.ParseIP(a) != nil || net.ParseIP(b) != nil {
		return false
	}
	siteA, errA := publicsuffix.EffectiveTLDPlusOne(a)
	siteB, errB := publicsuffix.EffectiveTLDPlusOne(b)
	return errA == nil && errB == nil && siteA == siteB
}
