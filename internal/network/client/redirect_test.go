package client

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/policy"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
)

// Replace both local and public transports. No hop should reach the network.
func redirectClient(serve cannedTransport) *Client {
	c := New()
	c.WrapTransport = func(string, http.RoundTripper) http.RoundTripper { return serve }
	return c
}

func TestRedirectTargets(t *testing.T) {
	origin, _ := url.Parse("https://www.example.org/start")
	for _, kind := range []string{"Document", "Fetch", "Stylesheet"} {
		for _, tc := range []struct {
			name, location string
			allowed        bool
		}{
			{"relative", "../final?q=a,b", true},
			{"default-port", "//www.example.org:443/final", true},
			{"alternate-port", "https://www.example.org:8443/final", true},
			{"other-service", "https://www.example.org:25/final", false},
			{"out-of-range", "https://www.example.org:65536/final", false},
			{"opaque", "https:opaque", false},
			{"missing-host", "https://:443/final", false},
			{"credentials", "https://user:private@www.example.org/final", false},
			{"downgrade", "http://www.example.org/final", false},
			{"local", "https://127.0.0.1/final", false},
			{"malformed", "/%zz?private", false},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				calls := 0
				c := redirectClient(func(req *http.Request) (*http.Response, error) {
					calls++
					h := http.Header{"Content-Type": {"text/plain"}, "Access-Control-Allow-Origin": {"*"}}
					if kind == "Stylesheet" {
						h.Set("Content-Type", "text/css")
					}
					resp := &http.Response{Request: req, Header: h, Body: http.NoBody, StatusCode: 200}
					if calls == 1 {
						resp.StatusCode = 302
						h.Set("Location", tc.location)
					}
					return resp, nil
				})
				r := c.Resources(origin)
				defer r.Close()
				var ok bool
				switch kind {
				case "Document":
					_, err := c.Fetch(origin.String())
					if err != nil && strings.Contains(err.Error(), "private") {
						t.Fatal("redirect error exposed remote text")
					}
					ok = err == nil
				case "Fetch":
					ok = r.Fetch(t.Context(), "GET", origin) != nil
				case "Stylesheet":
					ok = r.Load(t.Context(), origin, Sheet) != nil
				}
				want := 1
				if tc.allowed {
					want++
				}
				if ok != tc.allowed || calls != want {
					t.Fatalf("accepted=%v requests=%d, want accepted=%v requests=%d", ok, calls, tc.allowed, want)
				}
			})
		}
	}
}

func TestRedirectPostMethods(t *testing.T) {
	origin, _ := url.Parse("https://www.example.org/submit")
	const data = "q=example"
	const media = "application/x-www-form-urlencoded"
	for _, kind := range []string{"form", "fetch"} {
		for _, status := range []int{301, 302, 303, 307, 308} {
			t.Run(fmt.Sprintf("%s/%d", kind, status), func(t *testing.T) {
				calls := 0
				c := redirectClient(func(req *http.Request) (*http.Response, error) {
					calls++
					var body []byte
					if req.Body != nil {
						defer req.Body.Close()
						var err error
						body, err = io.ReadAll(req.Body)
						if err != nil {
							t.Fatal(err)
						}
					}
					method, content, payload := "POST", media, data
					if calls > 1 && status <= 303 {
						method, content, payload = "GET", "", ""
					}
					if req.Method != method || req.Header.Get("Content-Type") != content || string(body) != payload {
						t.Errorf("hop %d: %s %q %q", calls, req.Method, req.Header.Get("Content-Type"), body)
					}
					resp := &http.Response{Request: req, Header: http.Header{"Content-Type": {"text/plain"}}, Body: http.NoBody, StatusCode: 200}
					if calls == 1 {
						resp.StatusCode = status
						resp.Header.Set("Location", "/next")
					} else if calls == 2 {
						resp.StatusCode = 307
						resp.Header.Set("Location", "/final")
					}
					return resp, nil
				})
				if kind == "form" {
					post := &FormBody{Data: strings.NewReader(data), ContentType: media, Length: int64(len(data))}
					if _, err := c.FetchForm(t.Context(), origin, origin.String(), post, nil); err != nil {
						t.Fatal(err)
					}
				} else {
					r := c.Resources(origin)
					defer r.Close()
					if r.Send(t.Context(), "POST", origin, [][2]string{{"Content-Type", media}}, []byte(data)) == nil {
						t.Fatal("fetch rejected")
					}
				}
				if calls != 3 {
					t.Fatalf("got %d requests", calls)
				}
			})
		}
	}
}

func TestRedirectPolicyOnLaterHop(t *testing.T) {
	origin, _ := url.Parse("https://www.example.org/allowed/start")
	for _, kind := range []string{"form", "fetch", "style"} {
		t.Run(kind, func(t *testing.T) {
			calls := 0
			c := redirectClient(func(req *http.Request) (*http.Response, error) {
				calls++
				location := "/allowed/next"
				if calls == 2 {
					location = "https://cdn.example.org/final"
					if kind == "form" {
						location = "/outside"
					}
				}
				return &http.Response{Request: req, Header: http.Header{"Location": {location}}, Body: http.NoBody, StatusCode: 302}, nil
			})
			r := c.Resources(origin)
			defer r.Close()
			r.Policies = csp.Parse([]string{"connect-src 'self'; style-src 'self'"})
			switch kind {
			case "form":
				var rules policy.FormActions
				rules.Add("form-action https://www.example.org/allowed/")
				if _, err := c.FetchForm(t.Context(), origin, origin.String(), nil, rules); err == nil {
					t.Error("accepted form redirect")
				}
			case "fetch":
				if r.Fetch(t.Context(), "GET", origin) != nil {
					t.Error("accepted fetch redirect")
				}
			case "style":
				if r.Load(t.Context(), origin, Sheet) != nil {
					t.Error("accepted stylesheet redirect")
				}
			}
			if calls != 2 {
				t.Fatalf("got %d requests, want 2", calls)
			}
		})
	}
}

func TestRedirectCookieIsolation(t *testing.T) {
	origin, _ := url.Parse("https://www.example.org/start")
	const foreign = "https://cdn.example.org/next"
	calls := 0
	c := redirectClient(func(req *http.Request) (*http.Response, error) {
		calls++
		resp := &http.Response{Request: req, Header: make(http.Header), Body: http.NoBody, StatusCode: 302}
		switch req.URL.Path {
		case "/start":
			resp.Header.Add("Set-Cookie", "strict=1; Secure; SameSite=Strict; Path=/")
			resp.Header.Add("Set-Cookie", "lax=1; Secure; SameSite=Lax; Path=/")
			resp.Header.Set("Location", foreign)
		case "/next":
			if req.URL.String() != foreign || req.Header.Get("Cookie") != "" {
				t.Error("cookies crossed origins")
			}
			resp.Header.Set("Set-Cookie", "other=1; Secure; Path=/")
			resp.Header.Set("Location", "https://www.example.org/back")
		case "/back":
			if req.Header.Get("Cookie") != "lax=1" {
				t.Error("return hop must use only the first origin's lax cookie")
			}
			resp.StatusCode = 200
			resp.Header.Set("Content-Type", "text/plain")
		default:
			t.Fatalf("unexpected path %s", req.URL.Path)
		}
		return resp, nil
	})
	c.SetCookies(true, origin)
	if _, err := c.Fetch(origin.String()); err != nil || calls != 3 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestCrossOriginPostRedirect(t *testing.T) {
	origin, _ := url.Parse("https://www.example.org/submit")
	for _, kind := range []string{"form", "fetch"} {
		for _, status := range []int{307, 308} {
			t.Run(fmt.Sprintf("%s/%d", kind, status), func(t *testing.T) {
				calls := 0
				c := redirectClient(func(req *http.Request) (*http.Response, error) {
					calls++
					if req.Body != nil {
						req.Body.Close()
					}
					h := http.Header{"Location": {"https://cdn.example.org/next"}}
					return &http.Response{Request: req, StatusCode: status, Header: h, Body: http.NoBody}, nil
				})
				if kind == "form" {
					post := &FormBody{Data: strings.NewReader("x"), Length: 1, ContentType: "text/plain"}
					if _, err := c.FetchForm(t.Context(), origin, origin.String(), post, nil); err == nil {
						t.Error("accepted cross-origin form")
					}
				} else {
					r := c.Resources(origin)
					defer r.Close()
					if r.Send(t.Context(), "POST", origin, nil, []byte("x")) != nil {
						t.Error("accepted cross-origin write")
					}
				}
				if calls != 1 {
					t.Fatalf("sent %d requests", calls)
				}
			})
		}
	}
}

// A consent form saves on its own origin and sends the browser back to
// another host on the site. Each host keeps its own host-only cookie.
func TestFormSeeOther(t *testing.T) {
	origin, _ := url.Parse("https://consent.example.org/save")
	const home = "https://www.example.org"
	const data = "choice=yes"
	calls := 0
	c := redirectClient(func(req *http.Request) (*http.Response, error) {
		calls++
		resp := &http.Response{Request: req, Header: http.Header{"Content-Type": {"text/plain"}}, Body: http.NoBody, StatusCode: 200}
		switch calls {
		case 1:
			if req.Method != "POST" || req.URL.String() != origin.String() || req.Header.Get("Cookie") != "saved=consent" {
				t.Fatal("wrong initial form request")
			}
			body, err := io.ReadAll(req.Body)
			req.Body.Close()
			if err != nil || string(body) != data {
				t.Fatal("missing consent body", err)
			}
			resp.StatusCode = 303
			resp.Header.Set("Location", home+"/return")
		case 2, 3:
			if req.Method != "GET" || req.Body != nil || req.ContentLength != 0 || req.Header.Get("Content-Type") != "" ||
				req.Header.Get("Referer") != "" || req.Header.Get("Cache-Control") != "no-store" ||
				req.Header.Get("Cookie") != "saved=home" || req.Header.Get("Sec-Fetch-Site") != "same-site" {
				t.Errorf("unexpected form result request on hop %d", calls)
			}
			if calls == 2 {
				resp.StatusCode = 302
				resp.Header.Set("Location", "/")
			}
		default:
			t.Fatal("extra request")
		}
		return resp, nil
	})
	c.SetCookies(true, origin)
	var loaded []string
	c.ScopeCookies(func(key string) ([]StoredCookie, error) {
		loaded = append(loaded, key)
		value := "home"
		if key == originKey(origin) {
			value = "consent"
		}
		return []StoredCookie{{Origin: key, Name: "saved", Value: value, Secure: true, Path: "/", Expires: 253402300799999}}, nil
	})
	ctx := WithNavigation(t.Context(), Navigation{Source: origin, Activated: true})
	post := &FormBody{Data: strings.NewReader(data), Length: int64(len(data)), ContentType: "application/x-www-form-urlencoded"}
	doc, err := c.FetchForm(ctx, origin, origin.String(), post, nil)
	if err != nil || calls != 3 || doc.URL.String() != home+"/" {
		t.Fatalf("form result: calls=%d, err=%v", calls, err)
	}
	if len(loaded) != 2 || loaded[0] != originKey(origin) || loaded[1] != home {
		t.Fatalf("cookie lookups %v", loaded)
	}
}

func TestFormSeeOtherLimits(t *testing.T) {
	origin, _ := url.Parse("https://consent.example.org/save")
	const home = "https://www.example.org/"
	for _, tc := range []struct {
		name        string
		status      int
		target, csp string
		allow       bool
	}{
		{"self", 303, home, "form-action 'self'", false},
		{"explicit", 303, home, "form-action 'self' https://www.example.org", true},
		{"other-site", 303, "https://www.example.net/", "form-action *", false},
		{"downgrade", 303, "http://www.example.org/", "", false},
		{"credentials", 303, "https://user@www.example.org/", "", false},
		{"stream", 303, home, "", false},
		{"get-form", 303, home, "", false},
		{"later-site", 303, home, "", false},
		{"moved", 301, home, "", false},
		{"found", 302, home, "", false},
		{"preserve-temporary", 307, home, "", false},
		{"preserve-permanent", 308, home, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := redirectClient(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Body != nil {
					req.Body.Close()
				}
				resp := &http.Response{Request: req, Header: http.Header{"Content-Type": {"text/plain"}}, Body: http.NoBody, StatusCode: 200}
				if calls == 1 {
					resp.StatusCode = tc.status
					resp.Header.Set("Location", tc.target)
				} else if calls == 2 && tc.name == "later-site" {
					resp.StatusCode = 302
					resp.Header.Set("Location", "https://other.example.net/")
				}
				return resp, nil
			})
			c.DisableCrossSiteBlocking, c.DisableDomainBlocking = true, true
			var rules policy.FormActions
			rules.Add(tc.csp)
			post := &FormBody{Data: strings.NewReader("x"), Length: 1, Streamed: tc.name == "stream"}
			if tc.name == "get-form" {
				post = nil
			}
			_, err := c.FetchForm(t.Context(), origin, origin.String(), post, rules)
			want := 1
			if tc.allow || tc.name == "later-site" {
				want++
			}
			if (err == nil) != tc.allow || calls != want {
				t.Fatalf("got %d requests, err=%v", calls, err)
			}
		})
	}
}

func TestFormSeeOtherCookies(t *testing.T) {
	origin, _ := url.Parse("https://consent.example.org/save")
	const shared = "existing=secret; choice=new; plain=secret; changed=secret"
	for _, tc := range []struct{ name, host, prior, want string }{
		{"fresh", "www.example.org", "", shared},
		{"same-key", "www.example.org:443", "choice=old; Domain=example.org", shared},
		{"host-only", "www.example.org", "choice=old", "choice=old; " + shared},
		{"replace-strict", "www.example.org", "choice=old; Domain=example.org; SameSite=Strict", shared},
		{"no-match", "www.example.org", "", "existing=secret; plain=secret; changed=secret"},
		{"different-port", "www.example.org:8443", "", ""},
		{"disabled", "www.example.org", "", ""},
		{"logging-off", "www.example.org", "", shared},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, _ := url.Parse("https://" + tc.host + "/")
			calls := 0
			c := redirectClient(func(req *http.Request) (*http.Response, error) {
				calls++
				resp := &http.Response{Request: req, Header: http.Header{"Content-Type": {"text/html"}}, Body: http.NoBody, StatusCode: 200}
				switch calls {
				case 1:
					req.Body.Close()
					resp.StatusCode = 303
					resp.Header.Set("Location", home.String())
					if tc.name != "no-match" {
						resp.Header.Add("Set-Cookie", "choice=new; Domain=.example.org; Secure; Max-Age=600")
					}
					for _, v := range []string{
						"host=secret; Secure", "plain=secret; Domain=example.org",
						"strict=secret; Domain=example.org; Secure; SameSite=Strict",
						"part=secret; Domain=example.org; Secure; Partitioned",
						"bad=secret; Domain=org; Secure", "__Host-bad=secret; Domain=example.org; Path=/; Secure",
						"other=secret; Domain=example.org; Path=/else; Secure",
						"gone=secret; Domain=example.org; Secure", "gone=; Domain=example.org; Max-Age=0; Secure",
						"changed=secret; Domain=example.org; Secure", "changed=secret; Domain=example.org",
					} {
						resp.Header.Add("Set-Cookie", v)
					}
				case 2:
					if req.Method != "GET" || req.Body != nil || req.Header.Get("Cookie") != tc.want {
						t.Fatalf("unexpected immediate GET cookies: %q", req.Header.Get("Cookie"))
					}
					resp.StatusCode = 302
					resp.Header.Set("Location", "/again")
					resp.Body = io.NopCloser(strings.NewReader("<html>redirect</html>"))
				case 3:
					if req.Header.Get("Cookie") != tc.want {
						t.Fatalf("cookies on next hop: %q", req.Header.Get("Cookie"))
					}
				default:
					t.Fatal("extra request")
				}
				return resp, nil
			})
			if tc.name != "disabled" {
				c.SetCookies(true, origin)
				c.cookies.store(origin, []*http.Cookie{{Name: "existing", Value: "secret", Secure: true, Domain: "example.org"}})
				if tc.prior != "" {
					old, err := http.ParseSetCookie(tc.prior + "; Secure; Path=/")
					if err != nil {
						t.Fatal(err)
					}
					c.cookies.store(home, []*http.Cookie{old})
				}
			}
			c.LogResponses = tc.name != "logging-off"
			var events []RequestInfo
			c.OnRequest = func(i RequestInfo) { events = append(events, i) }
			post := &FormBody{Data: strings.NewReader("x"), Length: 1}
			if _, err := c.FetchForm(t.Context(), origin, origin.String(), post, nil); err != nil || calls != 3 || len(events) != 3 {
				t.Fatalf("calls=%d events=%d err=%v", calls, len(events), err)
			}
			for _, event := range events {
				if !c.LogResponses {
					if event.LocalResponse != nil {
						t.Fatal("trace while disabled")
					}
					continue
				}
				summary := event.LocalResponse.Summary
				if strings.Contains(summary, "303 domain cookies") {
					t.Fatal("unexpected redirect counts", summary)
				}
				if strings.Contains(summary, "choice") || strings.Contains(summary, "secret") {
					t.Fatal("cookie data in log")
				}
			}
			resources := c.Resources(home)
			defer resources.Close()
			if got := resources.DocumentCookie(false, ""); strings.Contains(got, "choice=new") != strings.Contains(tc.want, "choice=new") {
				t.Fatalf("unexpected script cookies: %q", got)
			}
		})
	}
}

func TestFormDomainCookieSurvivesIntermediateHop(t *testing.T) {
	origin, _ := url.Parse("https://example.org/save")
	for _, direct := range []bool{true, false} {
		calls := 0
		c := redirectClient(func(req *http.Request) (*http.Response, error) {
			calls++
			resp := &http.Response{Request: req, Header: http.Header{"Content-Type": {"text/plain"}}, Body: http.NoBody, StatusCode: 200}
			const home = "https://www.example.org/"
			switch req.URL.Path {
			case "/save":
				req.Body.Close()
				resp.StatusCode = 303
				resp.Header.Set("Set-Cookie", "choice=yes; Domain=example.org; Path=/; Secure; HttpOnly")
				if direct {
					resp.Header.Set("Location", home)
				} else {
					resp.Header.Set("Location", "/next")
				}
			case "/next":
				resp.StatusCode = 302
				resp.Header.Set("Location", home)
			case "/":
				if got := req.Header.Get("Cookie"); got != "choice=yes" {
					t.Fatalf("direct=%v got %q", direct, got)
				}
			default:
				t.Fatal("unexpected redirect target")
			}
			return resp, nil
		})
		c.SetCookies(true, origin)
		post := &FormBody{Data: strings.NewReader("x"), Length: 1}
		doc, err := c.FetchForm(t.Context(), origin, origin.String(), post, nil)
		if err != nil || doc.URL.Hostname() != "www.example.org" || direct && calls != 2 || !direct && calls != 3 {
			t.Fatalf("direct=%v calls=%d err=%v", direct, calls, err)
		}
	}
}

// The document controls whether to send a request. The API controls
// which origin may read its reply. Keep those decisions per document.
func TestDocumentFetchPermissions(t *testing.T) {
	const allowed = "https://one.example.org"
	const api = "https://api.example.org"
	var hops []string
	c := redirectClient(func(req *http.Request) (*http.Response, error) {
		hops = append(hops, req.URL.String())
		h := make(http.Header)
		if req.URL.Path == "/start" {
			h.Set("Location", api+"/data")
			return &http.Response{Request: req, StatusCode: http.StatusFound, Header: h, Body: http.NoBody}, nil
		}
		h.Set("Content-Type", "text/plain")
		h.Set("Access-Control-Allow-Origin", allowed)
		return &http.Response{Request: req, StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader("ready")), ContentLength: 5}, nil
	})
	const self = "connect-src 'self'"
	const both = self + " " + api
	for _, tc := range []struct {
		origin, policy string
		requests       int
		readable       bool
	}{
		{allowed, both, 2, true},
		{"https://two.example.org", both, 2, false},
		{allowed, self, 1, false},
		{allowed, "connect-src 'none'", 0, false},
		{allowed, both, 2, true},
	} {
		hops = nil
		page, _ := url.Parse(tc.origin + "/page")
		r := c.Resources(page)
		r.Policies = csp.Parse([]string{tc.policy})
		resp := r.Fetch(t.Context(), http.MethodGet, page.ResolveReference(&url.URL{Path: "/start"}))
		r.Close()
		want := []string{tc.origin + "/start", api + "/data"}
		if !slices.Equal(hops, want[:tc.requests]) {
			t.Errorf("%s %s: requested %v, want %v", tc.origin, tc.policy, hops, want[:tc.requests])
		}
		if (resp != nil) != tc.readable || resp != nil && string(resp.Body) != "ready" {
			t.Errorf("%s %s: readable=%t, want %t", tc.origin, tc.policy, resp != nil, tc.readable)
		}
	}
}
