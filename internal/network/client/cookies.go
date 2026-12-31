package client

import (
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"
)

// Each helper owns a tab. Keep session data in memory, isolated even
// between ports on the same host. The CLI never enables it.
type sessionCookies map[string]*originJars

// cookiejar omits SameSite and HttpOnly when returning cookies. Mirror
// the subsets eligible for cross-site navigation and script access.
type originJars struct {
	all, lax, script *cookiejar.Jar
	keys             []cookieKey
	saved            map[cookieKey]StoredCookie
	session          map[cookieKey]CookieInfo
	updated          time.Time
}

type cookieKey struct{ name, domain, path string }

const (
	maxCookieBytes   = 4096
	maxOriginCookies = 50
	maxCookieOrigins = 32

	// MaxStoredCookies bounds a native lookup that spans multiple jars.
	MaxStoredCookies = maxCookieOrigins * maxOriginCookies
)

func originKey(u *url.URL) string {
	if u == nil {
		return ""
	}
	host := strings.ToLower(u.Host)
	if u.Scheme == "https" {
		host = strings.TrimSuffix(host, ":443")
	} else if u.Scheme == "http" {
		host = strings.TrimSuffix(host, ":80")
	}
	return u.Scheme + "://" + host
}

// Keep host-only and explicit Domain cookies in separate jars, even at
// the apex. A sibling must never replace a host-only cookie there.
func cookieScope(origin, domain string) string {
	if domain != "" {
		return "domain:" + origin
	}
	return origin
}

func domainOrigin(u *url.URL, domain string) string {
	host := domain
	if port := u.Port(); port != "" && port != "443" {
		host = net.JoinHostPort(domain, port)
	}
	return "https://" + host
}

// Visit the exact host first, then progressively broader DNS scopes.
func cookieScopes(u *url.URL) []string {
	if u == nil || u.Scheme != "https" {
		return nil
	}
	scopes := []string{originKey(u)}
	host := strings.ToLower(u.Hostname())
	if net.ParseIP(host) != nil {
		return scopes
	}
	suffix, _ := publicsuffix.PublicSuffix(host)
	for host != "" && host != suffix {
		scopes = append(scopes, cookieScope(domainOrigin(u, host), host))
		_, host, _ = strings.Cut(host, ".")
	}
	return scopes
}

func (c *Client) SetCookies(enabled bool, previous *url.URL) {
	c.previous = previous
	if !enabled {
		c.cookies = nil
	} else if c.cookies == nil {
		c.cookies = make(sessionCookies)
		c.cookieMu = new(sync.Mutex)
	}
}

// Only fixed reasons may reach the Network panel. Never include cookie data.
func (j sessionCookies) store(u *url.URL, cookies []*http.Cookie) (accepted int, reasons []string) {
	return j.storeFrom(u, cookies, false)
}

func (j sessionCookies) storeFrom(u *url.URL, cookies []*http.Cookie, script bool) (accepted int, reasons []string) {
	if len(cookies) == 0 {
		return 0, nil
	}
	if u.Scheme != "https" {
		return 0, []string{"HTTPS required"}
	}
	reject := func(reason string) {
		if !slices.Contains(reasons, reason) {
			reasons = append(reasons, reason)
		}
	}
	for _, cookie := range cookies {
		origin := originKey(u)
		if len(cookie.Raw) > maxCookieBytes {
			reject("size limit")
			continue
		}
		name := strings.ToLower(cookie.Name)
		hostPrefix := strings.HasPrefix(name, "__host-")
		httpPrefix := strings.HasPrefix(name, "__http-") || strings.HasPrefix(name, "__host-http-")
		if !cookie.Secure && (hostPrefix || httpPrefix || strings.HasPrefix(name, "__secure-") ||
			cookie.SameSite == http.SameSiteNoneMode || cookie.Partitioned) {
			reject("missing Secure")
			continue
		}
		if hostPrefix && (cookie.Path != "/" || cookie.Domain != "") || httpPrefix && !cookie.HttpOnly {
			reject("invalid cookie prefix attributes")
			continue
		}
		// Use the same default path for quota accounting and all jars.
		path := cookie.Path
		if !strings.HasPrefix(path, "/") {
			path = "/"
			if i := strings.LastIndexByte(u.Path, '/'); i > 0 {
				path = u.Path[:i]
			}
		}
		if len(origin)+len(cookie.Name)+len(cookie.Value)+len(cookie.Domain)+len(path) > maxCookieBytes {
			reject("size limit")
			continue
		}

		copyCookie := *cookie
		// Ordinary HTTPS responses and script assignments may omit Secure.
		copyCookie.Secure = true
		copyCookie.Path = strings.Clone(path)
		cookie = &copyCookie
		if cookie.Domain != "" {
			// Ask the standard jar to check Domain and public suffixes before
			// recording anything for persistence, including deletions.
			probe, _ := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
			probe.SetCookies(u, []*http.Cookie{{Name: "check", Value: "1", Domain: cookie.Domain, Path: "/"}})
			if len(probe.Cookies(u)) == 0 {
				reject("invalid domain")
				continue
			}
			cookie.Domain = strings.TrimPrefix(strings.ToLower(cookie.Domain), ".")
			suffix, _ := publicsuffix.PublicSuffix(cookie.Domain)
			if cookie.Partitioned || net.ParseIP(u.Hostname()) != nil || suffix == cookie.Domain {
				cookie.Domain = ""
			} else {
				origin = domainOrigin(u, cookie.Domain)
			}
		}
		if cookie.MaxAge > 0 {
			// Compute an absolute expiry once. A restart must not renew Max-Age.
			now := time.Now()
			seconds := min(int64(cookie.MaxAge), 253402300799-now.Unix())
			cookie.Expires = time.Unix(now.Unix()+seconds, int64(now.Nanosecond())).UTC()
			cookie.MaxAge = 0
		}
		key := cookieKey{cookie.Name, cookie.Domain, cookie.Path}
		deleting := cookie.MaxAge < 0 || cookie.MaxAge == 0 && !cookie.Expires.IsZero() && !cookie.Expires.After(time.Now())
		scope := cookieScope(origin, cookie.Domain)
		pair := j[scope]
		if script && pair != nil {
			saved := pair.saved[key]
			if pair.session[key].HTTPOnly || saved.HTTPOnly && saved.Expires > time.Now().UnixMilli() {
				continue
			}
		}
		// A valid deletion is accepted even when the cookie is already gone.
		accepted++
		if pair == nil {
			if deleting {
				continue
			}
			if len(j) >= maxCookieOrigins {
				oldest := ""
				for k, jars := range j {
					if oldest == "" || jars.updated.Before(j[oldest].updated) {
						oldest = k
					}
				}
				delete(j, oldest)
			}
			options := &cookiejar.Options{PublicSuffixList: publicsuffix.List}
			all, _ := cookiejar.New(options)
			lax, _ := cookiejar.New(options)
			visible, _ := cookiejar.New(options)
			pair = &originJars{all: all, lax: lax, script: visible, saved: make(map[cookieKey]StoredCookie)}
			j[scope] = pair
		}
		pair.updated = time.Now()
		if i := slices.Index(pair.keys, key); i >= 0 {
			pair.keys = slices.Delete(pair.keys, i, i+1)
		}
		delete(pair.saved, key)
		delete(pair.session, key)
		if !deleting {
			if len(pair.keys) >= maxOriginCookies {
				oldest := pair.keys[0]
				delete(pair.saved, oldest)
				delete(pair.session, oldest)
				remove := []*http.Cookie{{Name: oldest.name, Domain: oldest.domain, Path: oldest.path, MaxAge: -1, Secure: true}}
				pair.all.SetCookies(u, remove)
				pair.lax.SetCookies(u, remove)
				pair.script.SetCookies(u, remove)
				pair.keys = slices.Delete(pair.keys, 0, 1)
			}
			pair.keys = append(pair.keys, key)
			if cookie.Expires.IsZero() {
				if pair.session == nil {
					pair.session = make(map[cookieKey]CookieInfo)
				}
				pair.session[key] = CookieInfo{
					Origin: origin, Name: cookie.Name, Domain: cookie.Domain, Path: cookie.Path,
					HTTPOnly: cookie.HttpOnly, Strict: cookie.SameSite == http.SameSiteStrictMode,
				}
			} else {
				pair.saved[key] = StoredCookie{
					Origin: origin, Name: cookie.Name, Domain: cookie.Domain, Path: cookie.Path,
					Value: cookie.Value, Quoted: cookie.Quoted, Secure: true, HTTPOnly: cookie.HttpOnly,
					Strict: cookie.SameSite == http.SameSiteStrictMode, Expires: cookie.Expires.UnixMilli(),
				}
			}
		}
		pair.all.SetCookies(u, []*http.Cookie{cookie})
		// Replacing a visible cookie with an HttpOnly one removes its script copy.
		visible := *cookie
		if cookie.HttpOnly {
			visible.MaxAge = -1
		}
		pair.script.SetCookies(u, []*http.Cookie{&visible})
		if cookie.SameSite == http.SameSiteStrictMode {
			// Replacing a Lax cookie with a Strict one also removes its Lax copy.
			remove := *cookie
			remove.MaxAge = -1
			cookie = &remove
		}
		pair.lax.SetCookies(u, []*http.Cookie{cookie})
	}
	return accepted, reasons
}

type cookieTransport struct {
	http.RoundTripper
	load              func(*url.URL) error
	mu                *sync.Mutex
	jars              sessionCookies
	top               string
	document, crossed bool
	sent, accepted    int
	rejected          string // per exchange, reset on redirect
}

// Use the same scopes for outgoing requests, history and document.cookie.
func (j sessionCookies) matching(u *url.URL, crossed, script bool) []*http.Cookie {
	var cookies []*http.Cookie
	for _, scope := range cookieScopes(u) {
		pair := j[scope]
		if pair == nil {
			continue
		}
		jar := pair.all
		if script {
			jar = pair.script
		} else if crossed {
			jar = pair.lax
		}
		cookies = append(cookies, jar.Cookies(u)...)
	}
	return cookies
}

func (j sessionCookies) withCookies(req *http.Request, crossed bool) (*http.Request, int) {
	if crossed && req.Method != http.MethodGet {
		return req, 0
	}
	cookies := j.matching(req.URL, crossed, false)
	if len(cookies) == 0 {
		return req, 0
	}
	req = req.Clone(req.Context())
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	return req, len(cookies)
}

func (t *cookieTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.sent, t.accepted, t.rejected = 0, 0, ""
	origin := originKey(req.URL)
	if !t.document && t.top != origin {
		resp, err := t.RoundTripper.RoundTrip(req)
		if err == nil && len(resp.Header.Values("Set-Cookie")) > 0 {
			t.rejected = "cross-origin resource"
		}
		return resp, err
	}
	if t.top == "" {
		t.top = origin
	}
	if t.top != origin {
		t.crossed = true
	}
	t.mu.Lock()
	if t.load != nil {
		if err := t.load(req.URL); err != nil {
			t.mu.Unlock()
			return nil, err
		}
	}
	req, t.sent = t.jars.withCookies(req, t.crossed)
	t.mu.Unlock()
	resp, err := t.RoundTripper.RoundTrip(req)
	if err == nil {
		t.mu.Lock()
		defer t.mu.Unlock()
		cookies := resp.Cookies()
		var reasons []string
		t.accepted, reasons = t.jars.store(req.URL, cookies)
		if len(cookies) < len(resp.Header.Values("Set-Cookie")) {
			reasons = append(reasons, "unparsed Set-Cookie")
		}
		t.rejected = strings.Join(reasons, ", ")
	}
	return resp, err
}

// CookiesEnabled reflects the tab preference for the bound document.
func (r *Resources) CookiesEnabled() bool {
	return r.client.cookies != nil && r.origin != nil && r.origin.Scheme == "https"
}

// DocumentCookie never accepts a worker-supplied origin or exposes HttpOnly data.
func (r *Resources) DocumentCookie(write bool, value string) string {
	if !r.CookiesEnabled() {
		return ""
	}
	c, u := r.client, r.origin
	c.cookieMu.Lock()
	defer c.cookieMu.Unlock()
	if c.loadCookies != nil && c.loadCookies(u) != nil {
		return ""
	}
	if write {
		if len(value) > maxCookieBytes || strings.ContainsAny(value, "\r\n\x00") {
			return ""
		}
		cookie, err := http.ParseSetCookie(strings.TrimSpace(value))
		if err != nil || cookie.HttpOnly {
			return ""
		}
		c.cookies.storeFrom(u, []*http.Cookie{cookie}, true)
		return ""
	}
	var fields []string
	for _, cookie := range c.cookies.matching(u, false, true) {
		fields = append(fields, cookie.String())
	}
	return strings.Join(fields, "; ")
}
