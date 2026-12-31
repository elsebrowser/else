package client

import (
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

// StoredCookie is exchanged only with the native app. The helper never sees
// the encryption key. Expires is an absolute Unix millisecond timestamp.
// A zero timestamp in a change means remove this key.
type StoredCookie = ipc.StoredCookie

type storedKey struct {
	origin string
	key    cookieKey
}

type CookieSnapshot map[storedKey]StoredCookie

func (c *Client) snapshot() CookieSnapshot {
	s := make(CookieSnapshot)
	for _, jars := range c.cookies {
		for key, cookie := range jars.saved {
			s[storedKey{cookie.Origin, key}] = cookie
		}
	}
	return s
}

// SyncCookies refreshes persistent entries before navigation. A nil list means
// the app's archive hasn't changed. Leave the tab's session cookies alone.
func (c *Client) SyncCookies(records []StoredCookie) CookieSnapshot {
	if records != nil {
		c.SetCookies(true, c.previous)
		c.FinishCookies(nil)
		c.restoreCookies(records)
	}
	return c.snapshot()
}

func (c *Client) restoreCookies(records []StoredCookie) {
	now := time.Now().UnixMilli()
	for _, r := range records {
		u, err := url.Parse(r.Origin)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
			originKey(u) != r.Origin || !r.Secure || r.Expires <= now || r.Expires > 253402300799999 {
			continue
		}
		cookie := &http.Cookie{Name: r.Name, Domain: r.Domain, Path: r.Path, Value: r.Value,
			Quoted: r.Quoted, Secure: true, HttpOnly: r.HTTPOnly, Expires: time.UnixMilli(r.Expires)}
		if r.Strict {
			cookie.SameSite = http.SameSiteStrictMode
		}
		if cookie.Valid() == nil {
			c.cookies.store(u, []*http.Cookie{cookie})
		}
	}
}

// ScopeCookies refreshes only the origins actually needed by a navigation.
// The transport calls the lookup under cookieMu after rejecting foreign
// resources. Record the baseline once so redirects do not undo Set-Cookie.
func (c *Client) ScopeCookies(lookup func(string) ([]StoredCookie, error)) CookieSnapshot {
	c.SetCookies(true, c.previous)
	before := c.snapshot()
	loaded := make(map[string]bool)
	c.loadCookies = func(u *url.URL) error {
		origin := originKey(u)
		if u.Scheme != "https" || loaded[origin] {
			return nil
		}
		records, err := lookup(origin)
		if err != nil {
			return err
		}
		// Refresh each shared scope once. A sibling redirect must not
		// restore an older archive value over a Set-Cookie from this hop.
		var fresh []string
		for _, scope := range cookieScopes(u) {
			if loaded[scope] {
				continue
			}
			loaded[scope] = true
			fresh = append(fresh, scope)
			c.dropSaved(scope)
		}
		for key := range before {
			if slices.Contains(fresh, cookieScope(key.origin, key.key.domain)) {
				delete(before, key)
			}
		}
		for _, record := range records {
			if slices.Contains(fresh, cookieScope(record.Origin, record.Domain)) {
				c.restoreCookies([]StoredCookie{record})
			}
		}
		for _, scope := range fresh {
			if pair := c.cookies[scope]; pair != nil {
				for key, cookie := range pair.saved {
					before[storedKey{cookie.Origin, key}] = cookie
				}
			}
		}
		return nil
	}
	return before
}

// FinishCookies keeps only the current document's persistent entries for
// delayed assets. Session cookies are tab-local and survive navigation.
func (c *Client) FinishCookies(current *url.URL) {
	c.loadCookies = nil
	keep := cookieScopes(current)
	for scope := range c.cookies {
		if !slices.Contains(keep, scope) {
			c.dropSaved(scope)
		}
	}
}

func (c *Client) dropSaved(scope string) {
	pair := c.cookies[scope]
	if pair == nil {
		return
	}
	for key, saved := range pair.saved {
		u, _ := url.Parse(saved.Origin)
		c.cookies.store(u, []*http.Cookie{{Name: key.name, Domain: key.domain, Path: key.path, Secure: true, HttpOnly: true, MaxAge: -1}})
	}
}

// Emit only changed entries so unrelated tabs cannot undo each other's updates.
func (c *Client) CookieChanges(before CookieSnapshot) []StoredCookie {
	var changes []StoredCookie
	for id, saved := range c.snapshot() {
		if before[id] != saved {
			changes = append(changes, saved)
		}
		delete(before, id)
	}
	for id := range before {
		changes = append(changes, StoredCookie{Origin: id.origin, Name: id.key.name, Domain: id.key.domain, Path: id.key.path, Secure: true})
	}
	return changes
}

// CookieInfo is the value-free description used by the native Preferences window.
type CookieInfo = ipc.CookieInfo

// SessionCookieInfo lists only tab-local entries. The app lists persistent
// cookies from its shared archive once, regardless of the number of tabs.
func (c *Client) SessionCookieInfo() []CookieInfo {
	items := []CookieInfo{}
	for _, jars := range c.cookies {
		for _, info := range jars.session {
			items = append(items, info)
		}
	}
	return items
}

func (c *Client) RemoveSessionCookie(info CookieInfo) {
	pair := c.cookies[cookieScope(info.Origin, info.Domain)]
	if pair == nil {
		return
	}
	key := cookieKey{info.Name, info.Domain, info.Path}
	if existing, ok := pair.session[key]; !ok || existing != info {
		return
	}
	u, err := url.Parse(info.Origin)
	if err != nil {
		return
	}
	c.cookies.store(u, []*http.Cookie{{Name: info.Name, Domain: info.Domain, Path: info.Path,
		Secure: true, HttpOnly: info.HTTPOnly, MaxAge: -1}})
}
