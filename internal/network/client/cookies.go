package client

import (
	"cmp"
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
	return j.storeFrom(u, cookies, false, nil)
}

func (j sessionCookies) storeFrom(u *url.URL, cookies []*http.Cookie, script bool, redirect *formRedirectCookies) (accepted int, reasons []string) {
	if len(cookies) == 0 {
		return 0, nil
	}
	if u.Scheme != "https" {
		return 0, []string{"HTTPS required"}
	}
	origin := originKey(u)
	reject := func(reason string) {
		if !slices.Contains(reasons, reason) {
			reasons = append(reasons, reason)
		}
	}
	for _, cookie := range cookies {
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
		// Use the same default path for quota accounting and both jars.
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
		explicitSecure, explicitDomain := cookie.Secure, cookie.Domain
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
			if strings.EqualFold(cookie.Domain, u.Hostname()) {
				cookie.Domain = ""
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
		pair := j[origin]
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
			j[origin] = pair
		}
		pair.updated = time.Now()
		if i := slices.Index(pair.keys, key); i >= 0 {
			pair.keys = slices.Delete(pair.keys, i, i+1)
		}
		delete(pair.saved, key)
		delete(pair.session, key)
		// Only the final accepted update to this key in the 303 may travel.
		if redirect != nil {
			delete(redirect.fresh, key)
			if !deleting && explicitSecure && explicitDomain != "" && !cookie.Partitioned && cookie.SameSite != http.SameSiteStrictMode {
				// Storage normalizes a Domain equal to the source host to
				// host-only. Let the jar check the explicit scope for this hop.
				fresh := *cookie
				fresh.Domain = explicitDomain
				redirect.fresh[key] = &fresh
			}
		}
		if !deleting {
			if len(pair.keys) >= maxOriginCookies {
				oldest := pair.keys[0]
				if redirect != nil {
					delete(redirect.fresh, oldest)
				}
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
	pending           *formRedirectCookies
	redirected        *formRedirectCookies
	sent, accepted    int
	rejected          string // per exchange, reset on redirect
}

// A form POST can offer cookies to its immediate GET. Never consult the
// source's older cookies or import the result into the destination jars.
type formRedirectCookies struct {
	from          *url.URL
	fresh         map[cookieKey]*http.Cookie
	matched, sent int
}

func (r *formRedirectCookies) apply(target *url.URL, pair *originJars, cookies []*http.Cookie) []*http.Cookie {
	// Let the standard jar enforce path, domain and expiry at send time.
	jar, _ := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	for _, cookie := range r.fresh {
		jar.SetCookies(r.from, []*http.Cookie{cookie})
	}
	matches := jar.Cookies(target)
	r.matched = len(matches)
	// A fresh value may supersede the same Domain and Path for this GET.
	// Never shadow a host-only cookie or a differently scoped one.
	if pair != nil {
		matches = slices.DeleteFunc(matches, func(candidate *http.Cookie) bool {
			return slices.ContainsFunc(pair.keys, func(k cookieKey) bool {
				return k.name == candidate.Name && (k.domain == "" || r.fresh[k] == nil || pair.saved[k].Strict || pair.session[k].Strict)
			})
		})
		cookies = slices.DeleteFunc(cookies, func(old *http.Cookie) bool {
			return slices.ContainsFunc(matches, func(c *http.Cookie) bool { return c.Name == old.Name })
		})
	}
	r.sent = len(matches)
	r.fresh = nil
	return append(cookies, matches...)
}

// Mirror the outgoing Cookie header when checking a history entry.
func (j sessionCookies) withCookies(req *http.Request, crossed bool) (*http.Request, int) {
	return j.withRedirectCookies(req, crossed, nil)
}

func (j sessionCookies) withRedirectCookies(req *http.Request, crossed bool, redirect *formRedirectCookies) (*http.Request, int) {
	if crossed && req.Method != http.MethodGet {
		return req, 0
	}
	pair := j[originKey(req.URL)]
	var cookies []*http.Cookie
	if pair != nil {
		jar := pair.all
		if crossed {
			jar = pair.lax
		}
		cookies = jar.Cookies(req.URL)
	}
	if redirect != nil {
		cookies = redirect.apply(req.URL, pair, cookies)
	}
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
	t.redirected = nil
	if r := t.pending; r != nil {
		t.pending = nil
		if req.Method == http.MethodGet && req.Body == nil && req.URL.Scheme == "https" &&
			!strings.EqualFold(r.from.Hostname(), req.URL.Hostname()) && sameSite(r.from, req.URL) &&
			cmp.Or(r.from.Port(), "443") == cmp.Or(req.URL.Port(), "443") {
			t.redirected = r
		}
	}
	req, t.sent = t.jars.withRedirectCookies(req, t.crossed, t.redirected)
	t.mu.Unlock()
	resp, err := t.RoundTripper.RoundTrip(req)
	if err == nil {
		t.mu.Lock()
		defer t.mu.Unlock()
		cookies := resp.Cookies()
		var reasons []string
		if t.document && req.Method == http.MethodPost && req.URL.Scheme == "https" && resp.StatusCode == http.StatusSeeOther {
			t.pending = &formRedirectCookies{from: req.URL, fresh: make(map[cookieKey]*http.Cookie)}
		}
		t.accepted, reasons = t.jars.storeFrom(req.URL, cookies, false, t.pending)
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
		c.cookies.storeFrom(u, []*http.Cookie{cookie}, true, nil)
		return ""
	}
	pair := c.cookies[originKey(u)]
	if pair == nil {
		return ""
	}
	var fields []string
	for _, cookie := range pair.script.Cookies(u) {
		fields = append(fields, cookie.String())
	}
	return strings.Join(fields, "; ")
}
