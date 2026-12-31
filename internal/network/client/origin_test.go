package client

import (
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// Preserve the public URL for policy decisions, routing only the final
// transport to an offline loopback fixture. No public DNS or TLS is used.
type fixtureTransport struct{ server *url.URL }

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	local := req.Clone(req.Context())
	local.Host = req.URL.Host
	local.URL.Scheme, local.URL.Host = f.server.Scheme, f.server.Host
	resp, err := http.DefaultTransport.RoundTrip(local)
	if resp != nil {
		resp.Request = req
	}
	return resp, err
}

func TestResourceOrigins(t *testing.T) {
	parse := func(s string) *url.URL {
		u, err := url.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	page := parse("https://Docs.Example.org:443/path?q=1")
	c := New()
	r := c.Resources(page)
	defer r.Close()
	local := c.Resources(parse("http://localhost:8000/"))
	defer local.Close()
	for _, kind := range []ResourceKind{Sheet, Image, Font, Video, VideoSize} {
		for _, addr := range []string{"https://docs.example.org/site", "https://cdn.example.org:8443/resource", "https://third.invalid/file"} {
			u := parse(addr)
			if !r.allowed(u, kind) || local.allowed(u, kind) {
				t.Errorf("kind %v address %s", kind, addr)
			}
		}
		for _, addr := range []string{"http://cdn.example.org", "https://127.0.0.1", "https://user@docs.example.org", "https://localhost", "https://10.0.0.1"} {
			if r.allowed(parse(addr), kind) {
				t.Error(addr)
			}
		}
		if !local.allowed(parse("http://localhost:8000/a"), kind) || local.allowed(parse("http://localhost:9000/a"), kind) {
			t.Error("local boundary")
		}
	}
	if r.allowed(page, ResourceKind(44)) {
		t.Fatal("unknown destination")
	}
}

func TestCrossOriginResources(t *testing.T) {
	page, _ := url.Parse("https://Docs.Example.org:443/path?secret")
	c := New()
	c.SetCookies(true, nil)
	c.SetCache(true, false)
	cdn, _ := url.Parse("https://cdn.example.org")
	c.cookies.store(cdn, []*http.Cookie{{Name: "id", Value: "secret", Path: "/", Secure: true}})
	c.cookies.store(page, []*http.Cookie{{Name: "shared", Value: "secret", Domain: "example.org", Path: "/", Secure: true}})
	var asked []string // the page that each image request to /none says it is for
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		path := req.URL.Path
		if req.Header.Get("Cookie") != "" || req.Header.Get("Referer") != "" {
			t.Error("leaked credentials", path)
		}
		w.Header().Set("Set-Cookie", "foreign=bad; Secure; Path=/")
		w.Header().Add("Set-Cookie", "shared=bad; Domain=example.org; Secure; Path=/")
		switch req.Header.Get("Accept") {
		case "text/css":
			w.Header().Set("Content-Type", "text/css")
		case "image/png, image/jpeg, image/webp, image/svg+xml":
			w.Header().Set("Content-Type", "image/svg+xml")
			if path == "/none" {
				asked = append(asked, req.Header.Get("Origin"))
			}
		default:
			w.Header().Set("Content-Type", "font/woff2")
			want := "https://docs.example.org"
			if path == "/second" {
				want = "null"
			}
			if req.Header.Get("Origin") != want {
				t.Error(path, req.Header.Get("Origin"))
			}
		}
		switch path {
		case "/wild":
			w.Header().Set("Access-Control-Allow-Origin", "*")
		case "/exact":
			w.Header().Set("Access-Control-Allow-Origin", "https://docs.example.org")
		case "/bad":
			w.Header().Set("Access-Control-Allow-Origin", "https://docs.example.org.other")
		case "/duplicate":
			w.Header().Add("Access-Control-Allow-Origin", "*")
			w.Header().Add("Access-Control-Allow-Origin", "*")
		case "/same":
			w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		case "/site":
			w.Header().Set("Cross-Origin-Resource-Policy", "same-site")
		case "/redirect", "/missing":
			if path == "/redirect" {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			}
			http.Redirect(w, req, "https://other.invalid/second", 302)
			return
		case "/second":
			w.Header().Set("Access-Control-Allow-Origin", "null")
		case "/local":
			http.Redirect(w, req, "https://127.0.0.1/forbidden", 302)
			return
		case "/forbidden":
			t.Error("followed local redirect")
		}
		w.Write([]byte("wOF2 fixture"))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	r := c.Resources(page)
	defer r.Close()
	r.http.Transport = fixtureTransport{u}
	for _, tc := range []struct {
		kind ResourceKind
		path string
		want bool
	}{
		{Font, "wild", true}, {Font, "exact", true}, {Font, "bad", false}, {Font, "duplicate", false}, {Font, "none", false},
		{Font, "missing", false}, {Font, "redirect", true}, {Image, "none", true}, {Sheet, "none", true}, {Image, "same", false},
		{Sheet, "site", true}, {Sheet, "local", false},
		{SharedImage, "wild", true}, {SharedImage, "exact", true}, {SharedImage, "bad", false}, {SharedImage, "duplicate", false},
		{SharedImage, "none", false}, {SharedImage, "missing", false}, {SharedImage, "redirect", true}, {SharedImage, "local", false},
	} {
		if got := r.Load(t.Context(), cdn.JoinPath(tc.path), tc.kind) != nil; got != tc.want {
			t.Errorf("%v %s got %v", tc.kind, tc.path, got)
		}
	}
	if want := []string{"", "https://docs.example.org"}; !slices.Equal(asked, want) {
		t.Errorf("image requests named %q, want %q", asked, want)
	}
	other, _ := url.Parse("https://other.invalid/site")
	if r.Load(t.Context(), other, Image) != nil {
		t.Error("ignored same-site")
	}
	if got := r.DocumentCookie(false, ""); got != "shared=secret" {
		t.Errorf("foreign resource modified shared cookies: %q", got)
	}
	if len(c.cookies[originKey(cdn)].all.Cookies(cdn)) != 1 {
		t.Error("stored third-party cookie")
	}
}

func TestRevalidatedOriginPolicy(t *testing.T) {
	page, _ := url.Parse("https://example.org")
	asset, _ := url.Parse("https://cdn.invalid/resource")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", `"one"`)
		if req.Header.Get("If-None-Match") != "" {
			w.Header().Set("Access-Control-Allow-Origin", "https://different.invalid")
			w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
			w.WriteHeader(304)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if req.Header.Get("Accept") == "text/css" {
			w.Header().Set("Content-Type", "text/css")
		} else {
			w.Header().Set("Content-Type", "font/woff2")
		}
		w.Write([]byte("wOF2"))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	c := New()
	c.SetCache(true, false)
	for _, kind := range []ResourceKind{Font, Sheet} {
		for _, want := range []bool{true, false} {
			r := c.Resources(page)
			r.http.Transport = fixtureTransport{u}
			got := r.Load(t.Context(), asset, kind) != nil
			r.Close()
			if got != want {
				t.Fatalf("kind %v got %v before/after policy change", kind, got)
			}
		}
	}
}

func TestDomainBlocking(t *testing.T) {
	page, _ := url.Parse("https://example.org")
	c := New()
	r := c.Resources(page)
	defer r.Close()
	for _, host := range []string{
		"doubleclick.net", "Ads.DoubleClick.NET.:443", "adservice.google.com",
		"googleadservices.com", "pagead2.googlesyndication.com", "googletagservices.com",
		"www.google-analytics.com/g/collect", "www.googletagmanager.com/ns.html",
		"a.clarity.ms/collect", "px.ads.linkedin.com/collect/",
		"www.facebook.com/tr?id=123", "facebook.com/tr/?ev=PageView",
		"connect.facebook.net/en_US/fbevents.js?v=1",
	} {
		u, err := url.Parse("https://" + host)
		if err != nil {
			t.Fatal(err)
		}
		for _, kind := range []ResourceKind{Sheet, Image, Font} {
			if r.allowed(u, kind) {
				t.Errorf("allowed %s for kind %d", host, kind)
			}
			c.DisableDomainBlocking = true
			if !r.allowed(u, kind) {
				t.Errorf("blocked %s with filtering off", host)
			}
			c.DisableDomainBlocking = false
		}
	}
	for _, host := range []string{"notdoubleclick.net", "doubleclick.net.example.org", "google.com", "fonts.googleapis.com",
		"www.facebook.com/travel", "www.facebook.com/photo?next=/tr", "connect.facebook.net/en_US/sdk.js",
		"www.facebook.com.invalid/tr"} {
		u, _ := url.Parse("https://" + host)
		if !r.allowed(u, Sheet) {
			t.Errorf("blocked %s", host)
		}
	}
	c.DisableDomainBlocking = true
	ad, _ := url.Parse("https://doubleclick.net/")
	for _, kind := range []ResourceKind{Frame, Script, Fetch, Markdown, JSON} {
		if r.allowed(ad, kind) || !r.allowed(page, kind) {
			t.Errorf("disabling domain blocking changed the origin policy for %v", kind)
		}
	}
}

func TestDomainBlockingRedirectAndNavigation(t *testing.T) {
	const ad = "https://ads.doubleclick.net/page"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Host == "example.org" {
			http.Redirect(w, req, ad, http.StatusFound)
			return
		}
		if req.Header.Get("Accept") == "text/css" {
			t.Error("sent blocked request")
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<p>Welcome</p>"))
	}))
	defer srv.Close()
	local, _ := url.Parse(srv.URL)
	page, _ := url.Parse("https://example.org")
	c := New()
	r := c.Resources(page)
	defer r.Close()
	r.http.Transport = fixtureTransport{local}
	var rows []RequestInfo
	c.OnRequest = func(info RequestInfo) { rows = append(rows, info) }
	if r.Load(t.Context(), page, Sheet) != nil || r.remaining != MaxResourceRequests-1 {
		t.Fatal("blocked redirect should stop before spending another request")
	}
	if len(rows) != 2 || rows[0].Status != 302 || rows[1].BlockedBy != "doubleclick.net" || rows[1].URL != ad {
		t.Fatalf("missing blocked redirect target: %+v", rows)
	}
	c.external().RegisterProtocol("https", fixtureTransport{local})
	for _, address := range []string{page.String(), ad} {
		doc, err := c.Fetch(address)
		if err != nil || doc.URL.String() != ad || string(doc.Body) != "<p>Welcome</p>" {
			t.Fatalf("navigation from %s: %+v, %v", address, doc, err)
		}
	}
}

func TestResourceReferer(t *testing.T) {
	page, _ := url.Parse("https://Docs.Example.org:443/private?q=secret#part")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		want := "https://docs.example.org/"
		if req.URL.Path == "/external" {
			want = ""
		}
		if req.Referer() != want {
			t.Errorf("%s got %q, want %q", req.URL.Path, req.Referer(), want)
		}
		switch req.URL.Path {
		case "/first":
			http.Redirect(w, req, "/second", 302)
		case "/second":
			http.Redirect(w, req, "https://cdn.example.org/external", 302)
		default:
			w.Header().Set("Content-Type", "text/css")
			w.Write([]byte("body{color:red}"))
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	r := New().Resources(page)
	defer r.Close()
	r.http.Transport = fixtureTransport{u}
	if r.Load(t.Context(), page.JoinPath("../first"), Sheet) == nil {
		t.Fatal("stylesheet failed")
	}
}

func TestResourceFilterCache(t *testing.T) {
	c := New()
	origin, _ := url.Parse("https://example.org")
	r := c.Resources(origin)
	defer r.Close()
	var observed int
	c.OnRequest = func(info RequestInfo) {
		if info.BlockedBy != "" {
			observed++
		}
	}
	u, _ := url.Parse("https://facebook.com/tr?x=1")
	if !r.BlockedByDomain(u, Image) || r.Filter().Rule(u, origin, Image) == "" || !r.BlockedByDomain(u, Image) {
		t.Fatal("lost block")
	}
	if observed != 2 || len(r.filter.decisions) != 1 {
		t.Fatal(observed, len(r.filter.decisions))
	}
	c.DisableDomainBlocking = true
	if r.BlockedByDomain(u, Image) {
		t.Fatal("cached decision bypassed preference")
	}
	c.DisableDomainBlocking = false
	u.Path = "/profile"
	if r.BlockedByDomain(u, Image) {
		t.Fatal("reused decision after URL change")
	}
	r.Filter().Rule(u, origin, Script)
	r.Filter().Rule(u, &url.URL{Host: "example.com"}, Image)
	u.RawQuery = "x=2"
	r.Filter().Rule(u, origin, Image)
	if len(r.filter.decisions) != 5 {
		t.Fatal("cache failed to distinguish request context")
	}
}

func TestResourcePolicies(t *testing.T) {
	page, _ := url.Parse("https://docs.example.org/")
	far, _ := url.Parse("https://third.invalid/file")
	r := New().Resources(page)
	defer r.Close()
	r.Policies = csp.Parse([]string{"default-src 'self'; img-src *"})
	for kind, want := range map[ResourceKind]bool{Image: true, Sheet: false, Font: false, Video: false} {
		if r.allowed(far, kind) != want || !r.allowed(page, kind) {
			t.Errorf("kind %d from another site: allowed is %v", kind, !want)
		}
	}
}

func TestChallengeFrame(t *testing.T) {
	page, _ := url.Parse("https://www.example.org/")
	c := New()
	c.SetCookies(true, page)
	r := c.Resources(page)
	defer r.Close()
	u, _ := url.Parse("https://challenges.cloudflare.com/frame")
	c.cookies.store(u, []*http.Cookie{{Name: "private", Value: "value", Secure: true}})
	for _, address := range []string{"https://challenges.cloudflare.com.evil.invalid/", "https://sub.challenges.cloudflare.com/", "https://challenges.cloudflare.com:8443/", "https://user@challenges.cloudflare.com/", "http://challenges.cloudflare.com/"} {
		target, _ := url.Parse(address)
		if r.allowed(target, Frame) || r.allowed(target, Script) {
			t.Error(address)
		}
	}
	if !r.allowed(u, Script) || r.allowed(u, Fetch) {
		t.Fatal("unexpected challenge script or fetch policy")
	}
	r.Policies = csp.Parse([]string{"frame-src 'self'; script-src 'self'"})
	if r.allowed(u, Frame) || r.allowed(u, Script) {
		t.Fatal("ignored parent CSP")
	}
	r.Policies = csp.Parse([]string{"frame-src https://challenges.cloudflare.com"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Host != u.Host || req.Header.Get("Cookie") != "" || req.Header.Get("Referer") != "" {
			t.Error("unexpected frame request", req.Host, req.Header)
		}
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Set-Cookie", "foreign=1; Secure; Path=/")
		switch req.URL.Path {
		case "/widget.js":
			w.Header().Set("Content-Type", "text/javascript")
			w.Write([]byte("window.loaded=true"))
			return
		case "/away":
			http.Redirect(w, req, page.String(), 302)
			return
		case "/deny":
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		case "/self":
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		default:
			w.Header().Set("Content-Security-Policy", "frame-ancestors https://www.example.org")
		}
		w.Write([]byte("<p>verify</p>"))
	}))
	defer srv.Close()
	local, _ := url.Parse(srv.URL)
	r.http.Transport = fixtureTransport{local}
	for _, path := range []string{"/away", "/deny", "/self", "/ok"} {
		target := u.ResolveReference(&url.URL{Path: path})
		if got := r.LoadScriptAsset(t.Context(), target, Frame, 0); (got != nil) != (path == "/ok") {
			t.Errorf("%s: %v", path, got)
		}
	}
	if r.Load(t.Context(), u.JoinPath("../away"), Script) != nil {
		t.Error("followed script redirect back to the parent")
	}
	if r.Load(t.Context(), u.JoinPath("../widget.js"), Script) == nil {
		t.Error("allowlisted script refused")
	}
	r.WithChallenge(u.String(), func(*Resources) { t.Error("unbound frame") })
	var info RequestInfo
	c.OnRequest = func(row RequestInfo) { info = row }
	doc := r.ChallengeDocument(t.Context(), u)
	if doc == nil {
		t.Fatal("challenge missing")
	}
	if info.CookiesReceived != 1 || info.CookiesAccepted != 0 || info.CookiesSent != 0 || info.CookieRejection != "cross-origin resource" {
		t.Errorf("foreign cookie counts: %+v", info)
	}
	bound := false
	r.WithChallenge(doc.URL.String(), func(child *Resources) {
		bound = true
		if child.CookiesEnabled() || child.allowed(page, Fetch) || child.allowed(page, Script) || child.Load(t.Context(), u.JoinPath("../widget.js"), Script) == nil {
			t.Error("child origin or credentials incorrect")
		}
	})
	if !bound {
		t.Fatal("child loader missing")
	}
	if len(c.cookies[originKey(u)].all.Cookies(u)) != 1 {
		t.Fatal("accepted third-party cookie")
	}
}

func TestChallengeScriptHosts(t *testing.T) {
	page, _ := url.Parse("https://www.reuters.com/")
	script, _ := url.Parse("https://ct.captcha-delivery.com/c.js")
	custom, _ := url.Parse("https://verify.example.net/c.js")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/c.js" || req.Header.Get("Cookie") != "" || req.Header.Get("Referer") != "" {
			t.Error(req.URL, req.Header)
		}
		w.Header().Set("Content-Type", "application/javascript")
		w.Write([]byte("window.loaded=true"))
	}))
	defer srv.Close()
	local, _ := url.Parse(srv.URL)
	c := New()
	for _, tc := range []struct {
		hosts            []string
		defaults, custom bool
	}{
		{nil, true, false}, {[]string{}, false, false}, {[]string{"verify.example.net", "127.0.0.1"}, false, true},
	} {
		c.ChallengeHosts = tc.hosts
		r := c.Resources(page)
		r.http.Transport = fixtureTransport{local}
		c.ChallengeHosts = nil // a later navigation must not change this document
		for u, want := range map[*url.URL]bool{script: tc.defaults, custom: tc.custom} {
			if got := r.Load(t.Context(), u, Script); (got != nil) != want {
				t.Errorf("%v %s: got %v", tc.hosts, u, got)
			}
			if r.allowed(u, Frame) != want || r.allowed(u, Fetch) {
				t.Error("unexpected frame or fetch permission", u)
			}
			if why := r.ScriptBlockReason(u, Script); (!want && !strings.Contains(why, "Additional rules")) || (want && why != "") {
				t.Errorf("%s: %q", u, why)
			}
		}
		loopback, _ := url.Parse("https://127.0.0.1/")
		if r.allowed(loopback, Script) || r.allowed(loopback, Frame) {
			t.Error("local exception")
		}
		r.Close()
	}
}

func TestEditableDenyRules(t *testing.T) {
	page, _ := url.Parse("https://www.example.org/")
	target, _ := url.Parse("https://cdn.verify.example.net/scripts/Test.js")
	c := New()
	c.ChallengeHosts = []string{"cdn.verify.example.net"}
	c.DenyRules = []string{"verify.example.net/*/Test.js"}
	blocked := c.Resources(page)
	defer blocked.Close()
	c.DenyRules = []string{}
	cleared := c.Resources(page)
	defer cleared.Close()
	if blocked.allowed(target, Script) || blocked.ScriptBlockReason(target, Script) != "domain blocking" || blocked.Filter().Rule(target, page, Image) != "verify.example.net/*/Test.js" {
		t.Fatal("custom deny rule did not take precedence")
	}
	if !cleared.allowed(target, Script) {
		t.Fatal("cleared list still blocked the script")
	}
	target.Path = "/scripts/test.js"
	if !blocked.allowed(target, Script) {
		t.Fatal("path case changed")
	}
	c.DisableDomainBlocking = true
	target.Path = "/scripts/Test.js"
	if !blocked.allowed(target, Script) {
		t.Fatal("blocking switch ignored")
	}
}

func TestCrossSiteBlocking(t *testing.T) {
	page, _ := url.Parse("https://www.example.com/")
	cdn, _ := url.Parse("https://cdnjs.cloudflare.com/ajax/libs/jquery/3.7.1/jquery.min.js")
	c := New()
	restricted := c.Resources(page)
	defer restricted.Close()
	c.DisableCrossSiteBlocking = true
	open := c.Resources(page)
	defer open.Close()
	c.DisableCrossSiteBlocking = false
	for _, kind := range []ResourceKind{Script, Fetch} {
		if restricted.allowed(cdn, kind) || !open.allowed(cdn, kind) {
			t.Errorf("wrong cross-site permission for %v", kind)
		}
		for _, raw := range []string{"http://cdn.example.net/", "https://127.0.0.1/"} {
			u, _ := url.Parse(raw)
			if open.allowed(u, kind) {
				t.Errorf("allowed %s for %v", raw, kind)
			}
		}
	}
	if open.allowed(cdn, Frame) {
		t.Error("allowed a cross-site frame")
	}
	open.Policies = csp.Parse([]string{"default-src 'self'"})
	if open.allowed(cdn, Script) || open.allowed(cdn, Fetch) {
		t.Error("ignored CSP")
	}
	c.DisableCrossSiteBlocking = true
	c.DenyRules = []string{"cdnjs.cloudflare.com"}
	denied := c.Resources(page)
	defer denied.Close()
	if denied.allowed(cdn, Script) || denied.allowed(cdn, Fetch) {
		t.Error("ignored deny list")
	}
}

func TestChallengeChildAssets(t *testing.T) {
	assets, _ := url.Parse("https://static.captcha-delivery.com/")
	page, _ := url.Parse("https://www.reuters.com/")
	frame, _ := url.Parse("https://geo.captcha-delivery.com/interstitial/")
	script, _ := url.Parse("https://ct.captcha-delivery.com/device.js")
	unlisted, _ := url.Parse("https://other.captcha-delivery.com/device.js")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Cookie") != "" || req.Header.Get("Referer") != "" {
			t.Error("challenge request leaked credentials or referrer")
		}
		switch req.Host + req.URL.Path {
		case frame.Host + frame.Path:
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<p>checking</p>"))
		case script.Host + script.Path:
			w.Header().Set("Content-Type", "text/javascript")
			w.Write([]byte("window.checked=true"))
		case assets.Host + "/public.woff2", assets.Host + "/private.woff2":
			if req.Header.Get("Origin") != "https://geo.captcha-delivery.com" {
				t.Errorf("font origin = %q", req.Header.Get("Origin"))
			}
			w.Header().Set("Content-Type", "font/woff2")
			if req.URL.Path == "/public.woff2" {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			}
			w.Write([]byte("wOF2font fixture"))
		case script.Host + "/redirect":
			http.Redirect(w, req, frame.String(), 302)
		default:
			t.Errorf("unexpected request to %s%s", req.Host, req.URL.Path)
		}
	}))
	defer server.Close()
	local, _ := url.Parse(server.URL)
	c := New()
	// Relaxing the top-level site boundary must not open up the isolated child.
	c.DisableCrossSiteBlocking = true
	c.SetCookies(true, page)
	c.cookies.store(assets, []*http.Cookie{{Name: "private", Value: "test", Secure: true}})
	c.cookies.store(script, []*http.Cookie{{Name: "private", Value: "test", Secure: true}})
	r := c.Resources(page)
	defer r.Close()
	r.http.Transport = fixtureTransport{local}
	if r.ChallengeDocument(t.Context(), frame) == nil {
		t.Fatal("missing frame")
	}
	public := assets.JoinPath("public.woff2")
	if r.LoadFrameAsset(t.Context(), frame.String(), public, Font, 0) == nil {
		t.Error("missing public font")
	}
	if r.LoadFrameAsset(t.Context(), frame.String(), assets.JoinPath("private.woff2"), Font, 0) != nil ||
		r.LoadFrameAsset(t.Context(), frame.String()+"unknown", public, Font, 0) != nil ||
		r.LoadFrameAsset(t.Context(), frame.String(), script, Script, 0) != nil {
		t.Error("accepted private font, unregistered frame or non-display asset")
	}
	ran := false
	r.WithChallenge(frame.String(), func(child *Resources) {
		ran = true
		for _, kind := range []ResourceKind{Fetch, Module, Frame, Video} {
			if child.allowed(script, kind) {
				t.Errorf("allowed foreign %v", kind)
			}
		}
		for _, kind := range []ResourceKind{Script, Sheet, Image, SharedImage, Font} {
			if child.allowed(unlisted, kind) || !child.allowed(assets, kind) {
				t.Errorf("incorrect host policy for %v", kind)
			}
			child.Policies = csp.Parse([]string{"default-src 'self'"})
			if child.allowed(assets, kind) {
				t.Errorf("ignored CSP for %v", kind)
			}
			child.Policies = nil
		}
		child.Policies = csp.Parse([]string{"script-src 'self'"})
		if child.allowed(script, Script) {
			t.Error("ignored child CSP")
		}
		child.Policies = nil
		if child.Load(t.Context(), script.JoinPath("../redirect"), Script) != nil {
			t.Error("followed cross-origin redirect")
		}
		if doc := child.Load(t.Context(), script, Script); doc == nil || string(doc.Body) != "window.checked=true" {
			t.Error("missing challenge script")
		}
	})
	if !ran {
		t.Fatal("missing child loader")
	}
}

func TestExactDomainException(t *testing.T) {
	page, _ := url.Parse("https://example.org/")
	c := New()
	c.DenyRules = []string{"tracker.invalid", "@@cdn.tracker.invalid", "@@000491b06a.com"}
	r := c.Resources(page)
	defer r.Close()
	for host, blocked := range map[string]bool{"CDN.tracker.invalid.:443": false, "other.tracker.invalid": true, "child.cdn.tracker.invalid": true, "tracker.invalid": true, "000491b06a.com": false} {
		u, _ := url.Parse("https://" + host + "/pixel")
		if r.BlockedByDomain(u, Image) != blocked {
			t.Errorf("domain rule for %s, want blocked=%t", host, blocked)
		}
	}
	target, _ := url.Parse("https://cdn.tracker.invalid/script.js")
	if r.allowed(target, Script) {
		t.Fatal("domain exception bypassed cross-site script checks")
	}
	c.DenyRules = []string{}
	restored := c.Resources(page)
	defer restored.Close()
	ad, _ := url.Parse("https://000491b06a.com/pixel")
	if rule := restored.Filter().Rule(ad, page, Image); rule != "||000491b06a.com^" {
		t.Fatalf("expected bundled EasyList filter after removing exception, got %q", rule)
	}
	c.DenyRules = []string{"000491b06a.com"}
	both := c.Resources(page)
	defer both.Close()
	if rule := both.Filter().Rule(ad, page, Image); rule != "||000491b06a.com^" {
		t.Fatalf("editable rule masked EasyList block: %q", rule)
	}
}
