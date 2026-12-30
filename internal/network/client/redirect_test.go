package client

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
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
