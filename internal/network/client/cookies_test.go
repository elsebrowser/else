package client

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSessionCookies(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			for _, v := range []string{"a=1; Path=/; HttpOnly; Secure; SameSite=Strict", "b=2; Path=/; SameSite=Lax; Secure", "c=3; Path=/private; Secure", "bad=4; SameSite=None", "__Host-bad=5; Secure", "expired=z; Expires=Mon, 02 Jan 2006 15:04:05 GMT; Secure"} {
				w.Header().Add("Set-Cookie", v)
			}
			http.Redirect(w, r, "/read", 302)
			return
		case "/expire":
			w.Header().Add("Set-Cookie", "b=; Max-Age=0; Path=/; Secure")
		case "/asset":
			w.Header().Set("Content-Type", "text/css")
			w.Header().Add("Set-Cookie", "asset=1; Path=/; Secure")
		default:
		}
		if r.URL.Path != "/asset" {
			w.Header().Set("Content-Type", "text/plain")
		}
		io.WriteString(w, r.Header.Get("Cookie"))
	}))
	defer srv.Close()
	c := testClient(srv)
	origin, _ := url.Parse(srv.URL)
	other, _ := url.Parse("https://other.invalid/")
	read := func(path, want string) {
		t.Helper()
		doc, err := c.Fetch(srv.URL + path)
		if err != nil || string(doc.Body) != want {
			t.Fatalf("got %q want %q: %v", doc.Body, want, err)
		}
	}
	read("/start", "")
	c.SetCookies(true, nil)
	read("/start", "a=1; b=2")
	c.SetCookies(true, origin)
	read("/private/page", "c=3; a=1; b=2")
	c.SetCookies(true, other)
	read("/read", "b=2")
	body := "q=some"
	_, err := c.FetchForm(context.Background(), other, srv.URL+"/submit", &FormBody{Data: strings.NewReader(body), ContentType: "application/x-www-form-urlencoded", Length: int64(len(body))}, nil)
	if err == nil {
		t.Fatal("cross-origin POST allowed")
	}
	asset, _ := url.Parse(srv.URL + "/asset")
	for _, top := range []*url.URL{other, origin} {
		req, _ := http.NewRequest("GET", asset.String(), nil)
		resp, err := c.do(c.http, req, "Stylesheet", top)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if top == other && len(data) != 0 || top == origin && string(data) != "a=1; b=2" {
			t.Fatalf("subresource cookies %q", data)
		}
	}
	c.SetCookies(true, origin)
	read("/expire", "a=1; b=2; asset=1")
	read("/read", "a=1; asset=1")
	c.SetCookies(false, nil)
	c.SetCookies(true, origin)
	read("/read", "")
}

func TestCookieIsolation(t *testing.T) {
	jars := sessionCookies{}
	for _, address := range []string{"http://localhost/", "https://a.example.org/"} {
		u, _ := url.Parse(address)
		jars.store(u, []*http.Cookie{{Name: "a", Value: "1", Secure: true}, {Name: "b", Value: "2", Domain: "org", Secure: true}})
		var cookies []*http.Cookie
		if pair := jars[originKey(u)]; pair != nil {
			cookies = pair.all.Cookies(u)
		}
		if strings.HasPrefix(address, "http:") && len(cookies) != 0 || u.Scheme == "https" && len(cookies) != 1 {
			t.Fatal(cookies)
		}
	}
}

func TestHTTPSCookieSecurity(t *testing.T) {
	jars := sessionCookies{}
	u, _ := url.Parse("https://site.invalid/")
	for _, raw := range []string{
		"sid=one; HttpOnly",
		"__Secure-bad=x",
		"__Host-bad=x; Path=/",
		"__Http-bad=x; HttpOnly",
		"__host-http-bad=x; Path=/; HttpOnly",
		"badNone=x; SameSite=None",
		"badPartition=x; Partitioned",
		"__Host-domain=test; Path=/; Secure; Domain=site.invalid",
		"__Http-script=test; Secure",
		"__host-http-script=x; Path=/; Secure",
		"__Host-Http-good=ok; Secure; HttpOnly; Path=/",
		"huge=" + strings.Repeat("a", maxCookieBytes) + "; Secure",
	} {
		cookie, err := http.ParseSetCookie(raw)
		if err != nil {
			t.Fatal(err)
		}
		jars.store(u, []*http.Cookie{cookie})
	}
	jar := jars[originKey(u)].all
	plain, _ := url.Parse("http://site.invalid/")
	if len(jar.Cookies(plain)) != 0 {
		t.Fatal("cookie available over HTTP")
	}
	got := jar.Cookies(u)
	if len(got) != 2 || got[0].Value != "one" || got[1].Value != "ok" {
		t.Fatal(got)
	}
}

func TestSessionCookieLimits(t *testing.T) {
	jars := sessionCookies{}
	for i := range maxCookieOrigins + 1 {
		u, _ := url.Parse(fmt.Sprintf("https://site%d.invalid/path/page", i))
		for k := range maxOriginCookies + 1 {
			jars.store(u, []*http.Cookie{{Name: fmt.Sprintf("c%d", k), Value: "1", Secure: true}})
		}
		got := jars[originKey(u)].all.Cookies(u)
		if len(got) != maxOriginCookies || got[0].Name != "c1" {
			t.Fatal(got)
		}
	}
	if len(jars) != maxCookieOrigins {
		t.Fatal(len(jars))
	}
}

func TestHistoryCookieChange(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "ok")
	}))
	defer srv.Close()
	c := testClient(srv)
	u, _ := url.Parse(srv.URL)
	c.SetCookies(true, u)
	set := func(value string) { c.cookies.store(u, []*http.Cookie{{Name: "session", Value: value, Secure: true}}) }
	set("one")
	doc, err := c.Fetch(srv.URL)
	if err != nil || !c.HistoryCookiesMatch(u, doc.HistoryCookies) {
		t.Fatal("same session failed", err)
	}
	set("two")
	if c.HistoryCookiesMatch(u, doc.HistoryCookies) {
		t.Fatal("session changed")
	}
	c.SetCookies(false, nil)
	if c.HistoryCookiesMatch(u, doc.HistoryCookies) {
		t.Fatal("cookies cleared")
	}
}

func TestCookieDiagnostics(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			for _, v := range []string{"secretName=secretValue", "more=secretValue; SameSite=None", "ok=1; Secure", "hidden=123; Secure; Domain=unrelated.invalid", "__Host-token=hidden; Secure", "=bad"} {
				w.Header().Add("Set-Cookie", v)
			}
			http.Redirect(w, r, "/done", 302)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "ok")
	}))
	defer srv.Close()
	c := testClient(srv)
	var events []RequestInfo
	c.OnRequest = func(i RequestInfo) { events = append(events, i) }
	for _, enabled := range []bool{false, true} {
		events = nil
		c.SetCookies(enabled, nil)
		if _, err := c.Fetch(srv.URL); err != nil {
			t.Fatal(err)
		}
		want := "cookies disabled"
		if enabled {
			want = "missing Secure, invalid domain, invalid cookie prefix attributes, unparsed Set-Cookie"
		}
		data, err := json.Marshal(events)
		if err != nil || strings.Contains(string(data), "secret") {
			t.Fatal("cookie data in network events", err)
		}
		accepted := 0
		if enabled {
			accepted = 2
		}
		if len(events) != 2 || events[0].CookiesReceived != 6 || events[0].CookiesAccepted != accepted || events[0].CookiesSent != 0 || events[1].CookiesSent != accepted || events[1].CookiesReceived != 0 || events[1].CookiesAccepted != 0 {
			t.Fatalf("cookie counts across redirect: %+v", events)
		}
		if events[0].CookieRejection != want || events[1].CookieRejection != "" || events[0].Error != "" {
			t.Fatalf("events: %+v", events)
		}
	}
}

func TestDocumentCookie(t *testing.T) {
	u, _ := url.Parse("https://www.example.org/pkg/page")
	c := New()
	c.SetCookies(true, u)
	r := c.Resources(u)
	defer r.Close()
	c.cookies.store(u, []*http.Cookie{
		{Name: "sid", Value: "secret", HttpOnly: true, Secure: true, Path: "/"},
		{Name: "remember", Value: "saved", HttpOnly: true, Secure: true, MaxAge: 600},
		{Name: "outside", Value: "other", Secure: true, Path: "/else"},
	})
	for _, value := range []string{"sid=oops; Path=/", "remember=; Max-Age=0", "x=y; HttpOnly", "bad=1; Domain=example.net", "__Host-test=1; Path=/", "bad=1; SameSite=None", "ok=1", "pref=dark; Secure; Path=/; Max-Age=600"} {
		r.DocumentCookie(true, value)
	}
	if got := r.DocumentCookie(false, ""); got != "ok=1; pref=dark" {
		t.Fatal(got)
	}
	req, _ := http.NewRequest("GET", u.String(), nil)
	req, _ = c.cookies.withCookies(req, false)
	if req.Header.Get("Cookie") != "remember=saved; ok=1; sid=secret; pref=dark" {
		t.Fatal(req.Header)
	}
	c.cookies.store(u, []*http.Cookie{{Name: "ok", Value: "secret", HttpOnly: true, Secure: true}})
	r.DocumentCookie(true, "pref=; Max-Age=0; Path=/")
	if got := r.DocumentCookie(false, ""); got != "" {
		t.Fatal(got)
	}
	c.SetCookies(false, nil)
	r.DocumentCookie(true, "disabled=1")
	if r.CookiesEnabled() || r.DocumentCookie(false, "") != "" {
		t.Fatal("cookies disabled")
	}
}

func TestFetchCredentials(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Set-Cookie", "server="+r.URL.Path[1:]+"; Path=/; Secure")
		io.WriteString(w, r.Header.Get("Cookie"))
	}))
	defer server.Close()
	u, _ := url.Parse(server.URL)
	c := testClient(server)
	c.SetCookies(true, u)
	r := c.Resources(u)
	defer r.Close()
	r.DocumentCookie(true, "js=yes")
	for _, tc := range []struct{ mode, sent, visible string }{
		{"same-origin", "js=yes", "js=yes; server=same-origin"},
		{"omit", "", "js=yes; server=same-origin"},
		{"include", "js=yes; server=same-origin", "js=yes; server=include"},
	} {
		got := r.SendWithCredentials(t.Context(), "GET", u.JoinPath(tc.mode), nil, nil, tc.mode)
		if got == nil || string(got.Body) != tc.sent || r.DocumentCookie(false, "") != tc.visible {
			t.Fatalf("%s: %+v, %s", tc.mode, got, r.DocumentCookie(false, ""))
		}
		for _, h := range got.Headers {
			if strings.EqualFold(h[0], "Set-Cookie") {
				t.Fatal("exposed Set-Cookie")
			}
		}
	}
}

// A 401 document can set cookies before its scripts run. Exercise both
// transports and the native app's per-navigation persistent cookie exchange.
func TestUnauthorizedDocumentCookies(t *testing.T) {
	for _, version := range []int{1, 2} {
		t.Run(fmt.Sprintf("HTTP%d", version), func(t *testing.T) {
			var requests atomic.Int32
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.ProtoMajor != version {
					t.Errorf("unexpected protocol %s", r.Proto)
				}
				w.Header().Set("Content-Type", "text/html;charset=utf-8")
				switch requests.Add(1) {
				case 1:
					w.Header().Add("Set-Cookie", "visible=one; Path=/; SameSite=Lax")
					w.Header().Add("Set-Cookie", "saved=two; Path=/; HttpOnly; Max-Age=3600")
					w.Header().Add("Set-Cookie", "insecure=three; Path=/; Partitioned")
				case 2:
					for name, want := range map[string]string{"visible": "one", "saved": "two"} {
						got, err := r.Cookie(name)
						if err != nil || got.Value != want {
							t.Errorf("missing or incorrect %s cookie on next request", name)
						}
						w.Header().Add("Set-Cookie", name+"=; Secure; Path=/; Max-Age=0")
					}
					if len(r.Cookies()) != 2 {
						t.Error("unexpected cookie count")
					}
				case 3:
					if r.Header.Get("Cookie") != "" {
						t.Error("deleted cookies sent")
					}
					w.Header().Set("Content-Encoding", "gzip")
					w.Header().Set("Vary", "Accept-Encoding")
					compressed := gzip.NewWriter(w)
					io.WriteString(compressed, "done")
					compressed.Close()
					return
				default:
					t.Error("unexpected extra request")
					return
				}
				w.Header().Set("Cache-Control", "private, no-cache, no-store, must-revalidate")
				w.WriteHeader(http.StatusUnauthorized)
				io.WriteString(w, "<p>Verify</p>")
			}))
			srv.EnableHTTP2 = version == 2
			srv.StartTLS()
			defer srv.Close()
			c := testClient(srv)
			c.SetCache(true, false)
			var info RequestInfo
			c.OnRequest = func(i RequestInfo) { info = i }
			var archive []StoredCookie
			lookup := func(origin string) ([]StoredCookie, error) {
				if origin != srv.URL {
					t.Errorf("unexpected origin %s", origin)
				}
				return archive, nil
			}
			before := c.ScopeCookies(lookup)
			doc, err := c.Fetch(srv.URL + "/")
			if err != nil || string(doc.Body) != "<p>Verify</p>" || info.Status != http.StatusUnauthorized || info.CookieRejection != "missing Secure" {
				t.Fatalf("401 response: %+v, %v", info, err)
			}
			if info.CookiesSent != 0 || info.CookiesReceived != 3 || info.CookiesAccepted != 2 {
				t.Fatalf("initial counts: %+v", info)
			}
			resources := c.Resources(doc.URL)
			defer resources.Close()
			if resources.DocumentCookie(false, "") != "visible=one" {
				t.Error("wrong script-visible cookies on 401 page")
			}
			archive = c.CookieChanges(before)
			if len(archive) != 1 || archive[0].Name != "saved" || !archive[0].Secure || !archive[0].HTTPOnly || archive[0].Expires <= 0 {
				t.Fatal("expected one persistent HttpOnly cookie")
			}
			c.FinishCookies(doc.URL)
			c.SetCookies(true, doc.URL)
			before = c.ScopeCookies(lookup)
			if _, err = c.Fetch(srv.URL + "/"); err != nil || info.Status != http.StatusUnauthorized || info.CookieRejection != "" {
				t.Fatalf("401 deletion: %+v, %v", info, err)
			}
			if info.CookiesSent != 2 || info.CookiesReceived != 2 || info.CookiesAccepted != 2 {
				t.Fatalf("deletion counts: %+v", info)
			}
			changes := c.CookieChanges(before)
			if len(changes) != 1 || changes[0].Name != "saved" || changes[0].Expires != 0 {
				t.Fatal("missing persistent cookie deletion")
			}
			c.FinishCookies(doc.URL)
			if doc, err = c.Fetch(srv.URL + "/"); err != nil || info.Status != http.StatusOK || string(doc.Body) != "done" {
				t.Fatalf("final request: %+v, %v", info, err)
			}
		})
	}
}
