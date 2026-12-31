package client

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestStoredCookieRestart(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			for _, raw := range []string{
				"sid=token; Path=/; Secure; HttpOnly; SameSite=Strict; Max-Age=3600; Expires=Mon, 02 Jan 2006 15:04:05 GMT",
				"pref=yes; Path=/read; Expires=Tue, 02 Jan 2091 15:04:05 GMT",
				"session=memory; Path=/; Secure",
				"unsafe=no; Path=/; SameSite=None; Max-Age=3600",
				"old=no; Secure; Expires=Mon, 02 Jan 2006 15:04:05 GMT",
				"bad=no; Secure; Domain=unrelated.invalid; Max-Age=30",
			} {
				w.Header().Add("Set-Cookie", raw)
			}
		case "/logout":
			w.Header().Add("Set-Cookie", "sid=; Path=/; Secure; Max-Age=0")
			w.Header().Add("Set-Cookie", "pref=; Path=/read; Secure; Expires=Mon, 02 Jan 2006 15:04:05 GMT")
		}
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, r.Header.Get("Cookie"))
	}))
	defer srv.Close()
	visit := func(c *Client, path string) string {
		t.Helper()
		doc, err := c.Fetch(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		return string(doc.Body)
	}
	first := testClient(srv)
	before := first.SyncCookies([]StoredCookie{})
	start := time.Now()
	visit(first, "/login")
	saved := first.CookieChanges(before)
	if len(saved) != 2 {
		t.Fatalf("saved %d cookies, want 2", len(saved))
	}
	for _, v := range saved {
		if !v.Secure || v.Expires == 0 || v.Name != "sid" && v.Name != "pref" {
			t.Fatal("unexpected record", v.Name)
		}
		if v.Name == "sid" && (!v.Strict || !v.HTTPOnly || v.Expires < start.Add(time.Hour).UnixMilli() || v.Expires > time.Now().Add(time.Hour).UnixMilli()) {
			t.Fatal("lost expiry or flags")
		}
	}
	first.SyncCookies(saved)
	if got := visit(first, "/read"); !strings.Contains(got, "session=memory") {
		t.Fatal("lost session-only cookie during refresh")
	}
	next := testClient(srv)
	before = next.SyncCookies(saved)
	if got := visit(next, "/read"); got != "pref=yes; sid=token" {
		t.Fatal("bad restart cookies", got)
	}
	if got := visit(next, "/elsewhere"); got != "sid=token" {
		t.Fatal("bad path", got)
	}
	other, _ := url.Parse("https://other.invalid")
	next.SetCookies(true, other)
	if got := visit(next, "/read"); got != "pref=yes" {
		t.Fatal("strict cookie leaked", got)
	}
	if delta := next.CookieChanges(before); len(delta) != 0 {
		t.Fatal("expiry renewed during restore")
	}
	before = next.SyncCookies(nil)
	visit(next, "/logout")
	removed := next.CookieChanges(before)
	if len(removed) != 2 {
		t.Fatal("missing deletions")
	}
	for _, v := range removed {
		if v.Expires != 0 || v.Value != "" {
			t.Fatal("not a deletion")
		}
	}
	first.SyncCookies([]StoredCookie{})
	if got := visit(first, "/read"); got != "session=memory" {
		t.Fatal("stale cookies after removal", got)
	}
}

func TestStoredCookieReplacement(t *testing.T) {
	c := New()
	site, _ := url.Parse("https://example.invalid/path/login")
	before := c.SyncCookies([]StoredCookie{})
	set := func(raw string) {
		cookie, err := http.ParseSetCookie(raw)
		if err != nil {
			t.Fatal(err)
		}
		c.cookies.store(site, []*http.Cookie{cookie})
	}
	set("auth=initial; Secure; Max-Age=60")
	saved := c.CookieChanges(before)
	if len(saved) != 1 || saved[0].Path != "/path" {
		t.Fatal("bad default path")
	}
	before = c.SyncCookies(saved)
	set("auth=; Max-Age=0")
	if changes := c.CookieChanges(before); len(changes) != 1 || changes[0].Expires != 0 {
		t.Fatal("missing HTTPS deletion")
	}
	before = c.SyncCookies(saved)
	set("auth=temporary; Secure")
	delta := c.CookieChanges(before)
	if len(delta) != 1 || delta[0].Expires != 0 || delta[0].Value != "" {
		t.Fatal("session replacement must erase saved value")
	}
	if got := c.cookies[originKey(site)].all.Cookies(site); len(got) != 1 || got[0].Value != "temporary" {
		t.Fatal("session replacement missing")
	}
	for _, bad := range []StoredCookie{
		{Origin: originKey(site), Name: "x", Path: "/", Secure: false, Expires: time.Now().Add(time.Hour).UnixMilli()},
		{Origin: originKey(site), Name: "x", Path: "/", Secure: true, Expires: 1},
		{Origin: "http://example.invalid", Name: "x", Path: "/", Secure: true, Expires: time.Now().Add(time.Hour).UnixMilli()},
	} {
		if len(New().SyncCookies([]StoredCookie{bad})) != 0 {
			t.Fatal("invalid record accepted")
		}
	}
}

func TestSessionCookieInfo(t *testing.T) {
	c := New()
	c.SetCookies(true, nil)
	u, _ := url.Parse("https://example.invalid/path/page")
	set := func(raw string) {
		cookie, err := http.ParseSetCookie(raw)
		if err != nil {
			t.Fatal(err)
		}
		c.cookies.store(u, []*http.Cookie{cookie})
	}
	set("id=private-token; Secure; HttpOnly; SameSite=Strict")
	set("id=saved; Path=/; Secure; Max-Age=300")
	info := c.SessionCookieInfo()
	if len(info) != 1 || info[0].Path != "/path" || !info[0].HTTPOnly || !info[0].Strict {
		t.Fatal(info)
	}
	raw, err := json.Marshal(info)
	if err != nil || strings.Contains(string(raw), "private-token") || strings.Contains(string(raw), "Value") {
		t.Fatal("cookie value in metadata")
	}
	c.RemoveSessionCookie(info[0])
	if len(c.SessionCookieInfo()) != 0 || len(c.cookies[originKey(u)].all.Cookies(u)) != 1 {
		t.Fatal("wrong cookie removed")
	}
	set("id=new; Secure")
	set("id=persistent; Secure; Max-Age=120")
	c.RemoveSessionCookie(info[0])
	if len(c.SessionCookieInfo()) != 0 || len(c.snapshot()) != 2 {
		t.Fatal("removed persistent replacement")
	}
	set("id=memory; Secure")
	set("id=; Max-Age=0; Secure")
	if len(c.SessionCookieInfo()) != 0 {
		t.Fatal("deleted session still visible")
	}
}

func TestScopedCookieNavigation(t *testing.T) {
	const first, second = "https://one.example", "https://two.example"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Host {
		case "one.example":
			if r.Header.Get("Cookie") != "login=one" {
				t.Error("missing initial cookie")
			}
			w.Header().Add("Set-Cookie", "login=updated; Secure; Max-Age=3600; Path=/")
			http.Redirect(w, r, second+"/read", http.StatusFound)
		case "two.example":
			if r.Header.Get("Cookie") != "login=two" {
				t.Error("wrong redirect cookie or SameSite violation")
			}
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, "ok")
		case "cdn.example":
			if r.Header.Get("Cookie") != "" {
				t.Error("credentialed third-party request")
			}
			w.Header().Set("Content-Type", "text/css")
			io.WriteString(w, "body{}")
		default:
			t.Error("unexpected host")
		}
	}))
	defer srv.Close()
	c := New()
	local, _ := url.Parse(srv.URL)
	c.WrapTransport = func(string, http.RoundTripper) http.RoundTripper { return fixtureTransport{local} }
	var queries []string
	lookup := func(origin string) ([]StoredCookie, error) {
		queries = append(queries, origin)
		expires := time.Now().Add(time.Hour).UnixMilli()
		return []StoredCookie{
			{Origin: first, Name: "login", Value: "one", Secure: true, Path: "/", Expires: expires},
			{Origin: second, Name: "login", Value: "two", Secure: true, Path: "/", Expires: expires},
			{Origin: second, Name: "strict", Value: "hidden", Secure: true, Strict: true, Path: "/", Expires: expires},
			{Origin: "https://cdn.example", Name: "unrelated", Value: "unused", Secure: true, Path: "/", Expires: expires},
		}, nil
	}
	before := c.ScopeCookies(lookup)
	doc, err := c.Fetch(first)
	if err != nil {
		t.Fatal(err)
	}
	assets := c.Resources(doc.URL)
	defer assets.Close()
	cdn, _ := url.Parse("https://cdn.example/style.css")
	if assets.Load(t.Context(), cdn, Sheet) == nil {
		t.Fatal("missing CDN style")
	}
	if strings.Join(queries, ",") != first+","+second {
		t.Fatalf("unexpected scopes %q", queries)
	}
	delta := c.CookieChanges(before)
	if len(delta) != 1 || delta[0].Origin != first || delta[0].Value != "updated" {
		t.Fatal("wrong cookie delta")
	}
	c.FinishCookies(doc.URL)
	if len(c.snapshot()) != 2 {
		t.Fatal("retained another origin")
	}
	c.ScopeCookies(lookup)
	c.FinishCookies(doc.URL)
	if len(c.snapshot()) != 2 || len(queries) != 2 {
		t.Fatal("layout without network activity changed the active cookie set")
	}
	c.SetCookies(true, &url.URL{Scheme: "https", Host: "one.example"})
	queries = nil
	c.ScopeCookies(lookup)
	if !c.HistoryCookiesMatch(doc.URL, doc.HistoryCookies) || len(queries) != 1 || queries[0] != second {
		t.Fatal("history must request destination cookies before checking the snapshot")
	}
	c.FinishCookies(nil)
	if len(c.snapshot()) != 0 {
		t.Fatal("saved cookies survived release")
	}
}

func TestSharedDomainCookieNavigation(t *testing.T) {
	consent, _ := url.Parse("https://consent.example.org/save")
	home, _ := url.Parse("https://www.example.org/search")
	c := New()
	archive := []StoredCookie{{
		Origin: "https://example.org", Domain: "example.org", Path: "/", Name: "choice",
		Value: "old", Secure: true, Expires: time.Now().Add(time.Hour).UnixMilli(),
	}}
	lookup := func(string) ([]StoredCookie, error) { return archive, nil }
	before := c.ScopeCookies(lookup)
	page := c.Resources(consent)
	defer page.Close()
	page.DocumentCookie(true, "choice=new; Domain=.EXAMPLE.ORG; Path=/; Max-Age=600")
	page.DocumentCookie(true, "local=secret; Path=/")
	check := func(c *Client, u *url.URL, want string) {
		t.Helper()
		r := c.Resources(u)
		defer r.Close()
		if got := r.DocumentCookie(false, ""); got != want {
			t.Fatalf("script at %v: %q want %q", u, got, want)
		}
		req, _ := http.NewRequest("GET", u.String(), nil)
		req, _ = c.cookies.withCookies(req, false)
		if got := req.Header.Get("Cookie"); got != want {
			t.Fatalf("request at %v: %q want %q", u, got, want)
		}
	}
	check(c, home, "choice=new")
	check(c, consent, "local=secret; choice=new")
	archive = c.CookieChanges(before)
	if len(archive) != 1 || archive[0].Origin != "https://example.org" || archive[0].Value != "new" {
		t.Fatal("missing shared update")
	}
	c.FinishCookies(home)
	check(c, home, "choice=new")
	c = New()
	before = c.ScopeCookies(lookup)
	for _, host := range []string{"badexample.org", "example.org:8443", "example.net"} {
		check(c, &url.URL{Scheme: "https", Host: host}, "")
	}
	check(c, home, "choice=new")
	check(c, &url.URL{Scheme: "https", Host: "example.org"}, "choice=new")
	r := c.Resources(home)
	defer r.Close()
	r.DocumentCookie(true, "choice=; Domain=example.org; Max-Age=0; Path=/")
	check(c, consent, "")
	if changes := c.CookieChanges(before); len(changes) != 1 || changes[0].Expires != 0 || changes[0].Domain != "example.org" {
		t.Fatal("missing shared deletion")
	}
}

func TestDomainCookieIsolation(t *testing.T) {
	c := New()
	c.SetCookies(true, nil)
	apex, _ := url.Parse("https://example.org/")
	child, _ := url.Parse("https://a.example.org/private/page")
	c.cookies.store(apex, []*http.Cookie{
		{Name: "host", Value: "local", Secure: true},
		{Name: "token", Value: "hidden", Domain: "example.org", HttpOnly: true, Secure: true, Path: "/private"},
		{Name: "visible", Value: "shared", Domain: "example.org", Secure: true},
	})
	r := c.Resources(child)
	defer r.Close()
	r.DocumentCookie(true, "token=overwritten; Domain=example.org; Path=/private")
	r.DocumentCookie(true, "host=; Domain=example.org; Path=/; Max-Age=0")
	if got := r.DocumentCookie(false, ""); got != "visible=shared" {
		t.Fatal(got)
	}
	req, _ := http.NewRequest("GET", child.String(), nil)
	req, _ = c.cookies.withCookies(req, false)
	if got := req.Header.Get("Cookie"); got != "token=hidden; visible=shared" {
		t.Fatal(got)
	}
	req, _ = http.NewRequest("GET", apex.String(), nil)
	req, _ = c.cookies.withCookies(req, false)
	if got := req.Header.Get("Cookie"); got != "host=local; visible=shared" {
		t.Fatal(got)
	}
	for _, info := range c.SessionCookieInfo() {
		if info.Name == "visible" {
			c.RemoveSessionCookie(info)
		}
	}
	if got := r.DocumentCookie(false, ""); got != "" {
		t.Fatal(got)
	}
}
