package client

import (
	"context"
	"github.com/elsebrowser/else/internal/lib/content"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestFetchOrigin(t *testing.T) {
	parse := func(s string) *url.URL {
		u, err := url.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	r := New().Resources(parse("https://example.invalid/book"))
	defer r.Close()
	for target, want := range map[string]bool{
		"https://EXAMPLE.invalid:443/api": true,
		"https://api.example.invalid/":    true,
		"https://api.other.invalid/":      false,
		"https://example.invalid:8443/":   true,
		"http://example.invalid/":         false,
		"https://user@example.invalid/":   false,
		"http://localhost:8000/":          false,
		"file:///tmp/file":                false,
	} {
		if r.allowed(parse(target), Fetch) != want {
			t.Error(target)
		}
	}
	local := New().Resources(parse("http://localhost:8000/"))
	defer local.Close()
	if !local.allowed(parse("http://localhost:8000/data"), Fetch) || local.allowed(parse("http://localhost:8001/data"), Fetch) {
		t.Error("localhost port policy")
	}
	if r.Load(t.Context(), r.origin, Fetch) != nil {
		t.Error("generic resource loading accepted Fetch")
	}
}

type cannedTransport func(*http.Request) (*http.Response, error)

func (f cannedTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestFetchSameSite(t *testing.T) {
	checkForeignFetch(t, New(), "api.example.com")
}

func TestFetchCrossSite(t *testing.T) {
	c := New()
	c.DisableCrossSiteBlocking = true
	checkForeignFetch(t, c, "api.example.net")
}

// Every foreign host must allow the read, even with site blocking off.
func checkForeignFetch(t *testing.T, c *Client, host string) {
	page, _ := url.Parse("https://www.example.com/")

	r := c.Resources(page)
	defer r.Close()
	var asked []string
	r.http.Transport = cannedTransport(func(req *http.Request) (*http.Response, error) {
		asked = append(asked, req.Method+" "+req.URL.String())
		h := http.Header{"X-Hidden": {"1"}, "X-Shown": {"1"}, "Content-Type": {"text/plain"}, "Access-Control-Expose-Headers": {"x-other, x-shown"}}
		status := 200
		switch req.URL.Path {
		case "/open":
			h.Set("Access-Control-Allow-Origin", "*")
		case "/ours":
			h.Set("Access-Control-Allow-Origin", "https://www.example.com")
		case "/away":
			status = 302
			h.Set("Access-Control-Allow-Origin", "*")
			h.Set("Location", "https://other.example.com/open")
		}
		if req.Header.Get("Origin") != "https://www.example.com" || req.Header.Get("Cookie") != "" || req.Header.Get("Referer") != "" {
			t.Errorf("asked with %v", req.Header)
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader("text")), Request: req}, nil
	})
	for path, want := range map[string]bool{"open": true, "ours": true, "closed": false, "away": false} {
		u, _ := url.Parse("https://" + host + "/" + path)
		got := r.Send(t.Context(), "GET", u, [][2]string{{"Accept", "text/plain"}}, nil)
		if (got != nil) != want || got != nil && len(got.Headers) != 2 {
			t.Errorf("%s: %+v", path, got)
		}
	}
	u, _ := url.Parse("https://" + host + "/open")
	asked = nil
	if r.Send(t.Context(), "POST", u, nil, []byte("x")) != nil || r.Send(t.Context(), "GET", u, [][2]string{{"X-Own", "1"}}, nil) != nil || len(asked) != 0 {
		t.Errorf("asked %v", asked)
	}
}

func TestFetchHTTP(t *testing.T) {
	foreign := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("cross-origin request") }))
	defer foreign.Close()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/seed":
			w.Header().Set("Set-Cookie", "session=secret; Secure; Path=/")
		case "/check":
			io.WriteString(w, r.Header.Get("Cookie"))
			return
		case "/other":
			http.Redirect(w, r, foreign.URL, 302)
			return
		case "/post":
			body, _ := io.ReadAll(r.Body)
			if h := r.Header; r.Method != "POST" || string(body) != `{"a":1}` || h.Get("Content-Type") != "application/json" || h.Get("X-Own") != "yes" ||
				h.Get("Cookie") != "" || h.Get("Origin") != "https://"+r.Host || h.Get("Sec-Fetch-Site") != "same-origin" || h.Get("Upgrade-Insecure-Requests") != "" || h.Get("User-Agent") == "forged" || h.Get("Referer") != "" {
				t.Error(r.Method, string(body), h)
			}
			http.Redirect(w, r, "/got", 303)
			return
		case "/got":
			body, _ := io.ReadAll(r.Body)
			io.WriteString(w, r.Method+" "+r.Header.Get("Content-Type")+string(body)+" "+r.Header.Get("X-Own"))
			return
		case "/loop":
			http.Redirect(w, r, "/loop", 302)
			return
		case "/go":
			http.Redirect(w, r, "/missing#frag", 302)
			return
		case "/head":
			if r.Method != "HEAD" {
				t.Error(r.Method)
			}
			w.Header().Set("Content-Length", "9999999")
			return
		case "/missing":
			if r.Header.Get("Cookie") != "" {
				t.Error("sent cookie")
			}
			w.Header().Set("Set-Cookie", "session=changed; Secure; Path=/")
			w.Header().Set("Set-Cookie2", "hidden")
			w.Header().Add("X-Test", "one")
			w.Header().Add("X-Test", "two")
			w.WriteHeader(404)
		default:
			t.Error(r.URL)
		}
		io.WriteString(w, "text")
	}))
	defer server.Close()
	u, _ := url.Parse(server.URL)
	c := testClient(server)
	c.SetCookies(true, u)
	if _, err := c.Fetch(server.URL + "/seed"); err != nil {
		t.Fatal(err)
	}
	r := c.Resources(u)
	defer r.Close()
	got := r.Fetch(t.Context(), "GET", u.JoinPath("go"))
	if got == nil || got.Status != 404 || got.URL != server.URL+"/missing" || string(got.Body) != "text" || got.StatusText != "Not Found" {
		t.Fatal(got)
	}
	var values []string
	for _, pair := range got.Headers {
		switch pair[0] {
		case "Set-Cookie", "Set-Cookie2":
			t.Fatal("cookie exposed")
		case "X-Test":
			values = append(values, pair[1])
		}
	}
	if len(values) != 2 || values[0] != "one" || values[1] != "two" {
		t.Fatal(values)
	}
	if count, size := r.Usage(); count != 2 || size != 4 {
		t.Fatal(count, size)
	}
	if doc, err := c.Fetch(server.URL + "/check"); err != nil || string(doc.Body) != "session=secret" {
		t.Fatal(doc, err)
	}
	if head := r.Fetch(t.Context(), "HEAD", u.JoinPath("head")); head == nil || len(head.Body) != 0 {
		t.Fatal(head)
	}
	for _, path := range []string{"other", "loop"} {
		if r.Fetch(t.Context(), "GET", u.JoinPath(path)) != nil {
			t.Error(path)
		}
	}
	headers := [][2]string{{"Content-Type", "application/json"}, {"X-Own", "yes"}, {"Cookie", "session=forged"}, {"Origin", "https://forged.invalid"}, {"Sec-Fetch-Site", "none"}, {"Upgrade-Insecure-Requests", "1"}, {"User-Agent", "forged"}}
	if got := r.Send(t.Context(), "POST", u.JoinPath("post"), headers, []byte(`{"a":1}`)); got == nil || string(got.Body) != "GET  yes" {
		t.Error("POST", got)
	}
	if r.Send(t.Context(), "POST", u.JoinPath("other"), nil, []byte("x")) != nil || r.Send(t.Context(), "GET", u, nil, []byte("x")) != nil || r.Fetch(t.Context(), "TRACE", u) != nil {
		t.Error("accepted a request that it can't make")
	}
}

func TestFetchBudgets(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		io.WriteString(w, "12345")
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	r := New().Resources(u)
	defer r.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r.Fetch(ctx, "GET", u) != nil || r.fetches != 0 {
		t.Error("cancelled fetch")
	}
	old := MaxFetchBytes
	defer func() { MaxFetchBytes = old }()
	MaxFetchBytes = 4
	if r.Fetch(t.Context(), "GET", u) != nil || r.bytes != MaxResourceBytes-5 {
		t.Error("streamed response limit")
	}
	MaxFetchBytes = 5
	if r.Fetch(t.Context(), "GET", u) == nil {
		t.Error("exact limit")
	}
	r.bytes = 3
	if r.Fetch(t.Context(), "GET", u) != nil {
		t.Error("page byte limit")
	}
	r.bytes = 100
	r.fetches = MaxFetchRequests
	if r.Fetch(t.Context(), "GET", u) != nil {
		t.Error("fetch count")
	}
	r.fetches = 0
	r.remaining = 0
	if r.Fetch(t.Context(), "GET", u) != nil {
		t.Error("page count")
	}
}

func TestFetchWriteMethods(t *testing.T) {
	page, _ := url.Parse("https://www.example.com/")
	other, _ := url.Parse("https://api.example.com/")
	for _, method := range []string{"PUT", "PATCH", "DELETE"} {
		r := New().Resources(page)
		defer r.Close()
		r.http.Transport = cannedTransport(func(req *http.Request) (*http.Response, error) {
			body, err := io.ReadAll(req.Body)
			if err != nil || string(body) != "data" || req.Method != method || req.Header.Get("Origin") != "https://www.example.com" || req.Host != page.Host {
				t.Errorf("%s %s %s %v", req.Method, req.Host, body, req.Header)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: http.NoBody, Request: req}, nil
		})
		if r.Send(t.Context(), method, page, nil, []byte("data")) == nil || r.Send(t.Context(), method, other, nil, []byte("data")) != nil {
			t.Error(method)
		}
	}
}

func TestFetchRange(t *testing.T) {
	page, _ := url.Parse("https://www.example.com/")
	r := New().Resources(page)
	defer r.Close()
	r.http.Transport = cannedTransport(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Accept-Encoding") != "identity" || req.Header.Values("Range") == nil {
			t.Errorf("range headers %v", req.Header)
		}
		return &http.Response{StatusCode: 206, Header: http.Header{"Access-Control-Allow-Origin": {"*"}}, Body: io.NopCloser(strings.NewReader("x")), Request: req}, nil
	})
	other, _ := url.Parse("https://api.example.com/data")
	for _, v := range []string{"", "bogus", "bytes=3-2", "bytes=-1", "bytes=1-2,4-5", "bytes= 1-2", "bytes=" + strings.Repeat("0", 122) + "-"} {
		if plain("range", v) {
			t.Errorf("safelisted %q", v)
		}
	}
	for _, v := range []string{"bytes=0-", "bytes=001-1", "bytes=9999999999999999999999-10000000000000000000000", ""} {
		u := other
		if v == "" {
			u = page
		}
		if got := r.Send(t.Context(), "GET", u, [][2]string{{"range", v}}, nil); got == nil || got.Status != 206 {
			t.Errorf("range %q: %v", v, got)
		}
	}
}

func TestReadTogetherBudget(t *testing.T) {
	origin, _ := url.Parse("https://example.org/")
	for _, limited := range []bool{false, true} {
		r := New().Resources(origin)
		r.http.Transport = cannedTransport(func(req *http.Request) (*http.Response, error) {
			resp := &http.Response{Request: req, StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("body")), ContentLength: 4}
			if req.URL.Path == "/redirect" {
				resp.StatusCode = 302
				resp.Header.Set("Location", "/end")
			}
			return resp, nil
		})
		if limited {
			r.remaining = 2
		}
		reads := []Read{{Method: "GET", URL: origin.JoinPath("redirect")}, {Method: "GET", URL: origin.JoinPath("other")}}
		var ok [2]bool
		r.ReadTogether(t.Context(), reads, func(i int, res *content.FetchResponse, _ time.Duration) {
			ok[i] = res != nil && string(res.Body) == "body"
		})
		r.Close()
		wantCount, wantBytes := 3, int64(8)
		if limited {
			wantCount, wantBytes = 2, 4
		}
		if !ok[0] || ok[1] == limited || r.fetches != wantCount || MaxResourceBytes-r.bytes != wantBytes || limited && r.remaining != 0 {
			t.Errorf("limited %v: %v, %d fetches, %d bytes left", limited, ok, r.fetches, r.bytes)
		}
	}
}
