package client

import (
	"net/http"
	"net/url"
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
	for origin, jars := range c.cookies {
		for key, cookie := range jars.saved {
			s[storedKey{origin, key}] = cookie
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
		loaded[origin] = true
		// A layout without a fetch must leave credentials available for
		// delayed images. Replace the baseline only when we consult Swift.
		c.dropSaved(origin)
		for key := range before {
			if key.origin == origin {
				delete(before, key)
			}
		}
		for _, record := range records {
			if record.Origin == origin {
				c.restoreCookies([]StoredCookie{record})
			}
		}
		if pair := c.cookies[origin]; pair != nil {
			for key, cookie := range pair.saved {
				before[storedKey{origin, key}] = cookie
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
	for origin := range c.cookies {
		if origin != originKey(current) {
			c.dropSaved(origin)
		}
	}
}

func (c *Client) dropSaved(origin string) {
	pair := c.cookies[origin]
	if pair == nil {
		return
	}
	u, _ := url.Parse(origin)
	for key := range pair.saved {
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
	pair := c.cookies[info.Origin]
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
