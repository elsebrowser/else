package weburl

import (
	"net/url"
	"testing"
)

func FuzzResolve(f *testing.F) {
	for _, s := range []string{"../a%2Fb?q=1#part", "//other.invalid", "http://127.0.0.1/", "http://[::1]:80/", "https:opaque", "javascript:alert(1)", "%zz", ""} {
		f.Add("https://example.invalid/docs/", s)
	}
	f.Add("http://localhost:8080/", "../local")
	f.Fuzz(func(t *testing.T, raw, href string) {
		base, err := url.Parse(raw)
		if err != nil {
			return
		}
		before := base.String()
		u := Resolve(base, href)
		if before != base.String() {
			t.Fatal("mutated base URL")
		}
		if u == nil {
			return
		}
		if u.Opaque != "" || u.Hostname() == "" || !(u.Scheme == "https" || LocalHTTP(base) && LocalHTTP(u)) {
			t.Fatalf("unsupported result %q", u)
		}
	})
}
