package client

import (
	"net/http"
	"net/url"
	"testing"
)

func TestEmbeddedCookieIsolation(t *testing.T) {
	for _, host := range []string{"api.example.org", "api.example.net"} {
		t.Run(host, func(t *testing.T) {
			page, _ := url.Parse("https://www.example.org/")
			foreign, _ := url.Parse("https://" + host + "/")
			var records []RequestInfo
			c := redirectClient(func(req *http.Request) (*http.Response, error) {
				h := http.Header{"Content-Type": {"text/plain"}, "Access-Control-Allow-Origin": {"https://www.example.org"}, "Access-Control-Allow-Credentials": {"true"}}
				resp := &http.Response{Request: req, Header: h, StatusCode: 200, Body: http.NoBody}
				want := ""
				switch req.URL.Path {
				case "/login":
					h.Add("Set-Cookie", "login=yes; Secure; Path=/")
				case "/cart":
					want = "login=yes"
					h.Add("Set-Cookie", "cart=book; Secure; Path=/")
				case "/redirect":
					resp.StatusCode = 302
					h.Set("Location", foreign.JoinPath("embed").String())
				case "/embed":
					h["Set-Cookie"] = []string{"new=1; Secure; Path=/", "login=no; Secure; Path=/", "cart=; Max-Age=0; Secure; Path=/", "bad field"}
				case "/logout":
					want = "login=yes; cart=book"
					h.Add("Set-Cookie", "login=; Max-Age=0; Secure; Path=/")
				case "/after":
					want = "cart=book"
				}
				if got := req.Header.Get("Cookie"); got != want {
					t.Errorf("%s cookies %q, want %q", req.URL, got, want)
				}
				return resp, nil
			})
			c.OnRequest = func(i RequestInfo) { records = append(records, i) }
			c.DisableCrossSiteBlocking = true
			c.SetCookies(true, nil)
			visit := func(path string) {
				t.Helper()
				if _, err := c.Fetch(foreign.JoinPath(path).String()); err != nil {
					t.Fatal(err)
				}
			}
			visit("login")
			visit("cart")
			r := c.Resources(page)
			defer r.Close()
			for _, path := range []string{"embed", "redirect"} {
				if r.SendWithCredentials(t.Context(), "GET", foreign.JoinPath(path), nil, nil, "include") == nil {
					t.Fatalf("failed %s: %+v", path, records)
				}
				last := records[len(records)-1]
				if last.CookiesBlocked != 3 || last.CookieRejection != "cross-origin resource" || last.CookiesReceived != 4 || records[0].CookiesAccepted != 1 || records[0].CookiesBlocked != 0 {
					t.Fatalf("%+v", records)
				}
			}
			ad, _ := url.Parse("https://ads.doubleclick.net/")
			if r.Load(t.Context(), ad, Frame) != nil {
				t.Fatal("blocked frame loaded")
			}
			if last := records[len(records)-1]; last.BlockedBy == "" || last.CookiesBlocked != 0 {
				t.Fatalf("blocked request: %+v", last)
			}
			visit("logout")
			visit("after")
			c.SetCookies(false, nil)
			visit("login")
			if last := records[len(records)-1]; last.CookiesBlocked != 1 || last.CookieRejection != "cookies disabled" {
				t.Fatalf("%+v", last)
			}
		})
	}
}
