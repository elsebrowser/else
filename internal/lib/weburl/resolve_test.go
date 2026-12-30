package weburl

import (
	"net/url"
	"testing"
)

func TestResolve(t *testing.T) {
	base, err := url.Parse("https://example.invalid/docs/guide.html?q=1")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ href, want string }{
		{"chapter", "https://example.invalid/docs/chapter"},
		{"../files/a%2Fb", "https://example.invalid/files/a%2Fb"},
		{"/index", "https://example.invalid/index"},
		{"//other.invalid/test", "https://other.invalid/test"},
		{"?page=2", "https://example.invalid/docs/guide.html?page=2"},
		{"#part", "https://example.invalid/docs/guide.html?q=1#part"},
		{"", base.String()},
		{" https://other.invalid/ ", "https://other.invalid/"},
		{"javascript:void(0)", ""}, {"mailto:test@example.invalid", ""}, {"%zz", ""},
		{"http://localhost:8000/", ""}, {"http://example.invalid/", ""},
	} {
		var got string
		if u := Resolve(base, tc.href); u != nil {
			got = u.String()
		}
		if got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.href, got, tc.want)
		}
	}
}

func TestSameOrigin(t *testing.T) {
	a, _ := url.Parse("https://example.invalid/a")
	for raw, want := range map[string]bool{"https://EXAMPLE.invalid:443/b": true, "https://example.invalid:444/": false, "https://other.invalid/": false, "http://example.invalid/": false, "https://u@example.invalid": false} {
		b, _ := url.Parse(raw)
		if SameOrigin(a, b) != want {
			t.Error(raw)
		}
	}
}

func TestUpgradeAnchorOnly(t *testing.T) {
	doc, _ := url.Parse("https://example.invalid/")
	for _, href := range []string{"http://example.invalid/path", "http://example.invalid:80/path"} {
		if got := ResolveLink(doc, doc, href); got == nil || got.String() != "https://example.invalid/path" {
			t.Fatal(href, got)
		}
		if Resolve(doc, href) != nil {
			t.Fatal("upgraded subresource")
		}
	}
	for _, href := range []string{"http://other.invalid/", "http://localhost/", "http://user@example.invalid/", "http://example.invalid:8080/"} {
		if got := ResolveLink(doc, doc, href); got != nil {
			t.Fatal(href, got)
		}
	}
}

func TestDuckDuckGoResultLinks(t *testing.T) {
	const target = "https://example.org/a%2Fb?q=a+b&next=%23x#part"
	const results = "https://html.duckduckgo.com/html/?q=example"
	const redirect = "https://duckduckgo.com/l/?uddg="
	query := "uddg=" + url.QueryEscape(target) + "&rut=abc"
	href := "https://duckduckgo.com/l/?" + query
	doc, _ := url.Parse(results)
	got := ResolveLink(doc, doc, "//duckduckgo.com/l/?"+query)
	if got == nil || got.String() != target {
		t.Fatalf("result link = %v, want %s", got, target)
	}
	if got := Resolve(doc, href); got == nil || got.String() != href {
		t.Fatalf("changed a resource request to %v", got)
	}
	for _, tc := range []struct{ page, link string }{
		{"https://other.example/html/", href},
		{"https://html.duckduckgo.com/other", href},
		{results, "https://duckduckgo.com:8443/l/?" + query},
		{results, "https://other.example/l/?" + query},
		{results, "https://duckduckgo.com/other?" + query},
		{results, redirect + "javascript:alert(1)"},
		{results, redirect + "http://example.org/"},
		{results, redirect + "https://user@example.org/"},
		{results, redirect + "/relative"},
		{results, href + "&uddg=https://other.example/"},
		{results, href + "&bad=%zz"},
	} {
		page, _ := url.Parse(tc.page)
		if got := ResolveLink(page, page, tc.link); got == nil || got.String() != tc.link {
			t.Errorf("changed %s on %s to %v", tc.link, tc.page, got)
		}
	}
}

func TestAllowedTab(t *testing.T) {
	for _, address := range []string{"https://developers.cloudflare.com/docs#help", "https://CHALLENGES.cloudflare.com:443/help"} {
		if !AllowedTab(address) {
			t.Errorf("rejected %s", address)
		}
	}
	for _, address := range []string{"https://ct.captcha-delivery.com/c.js", "http://challenges.cloudflare.com/", "https://developers.cloudflare.com:8443/", "https://developers.cloudflare.com.example/", "https://a.challenges.cloudflare.com/", "https://user@developers.cloudflare.com/", "https://challenges.cloudflare.com@other.example/", "//developers.cloudflare.com/", "javascript:alert(1)"} {
		if AllowedTab(address) {
			t.Errorf("accepted %s", address)
		}
	}
	if ChallengeHosts(nil).Allows(Resolve(nil, "https://developers.cloudflare.com/")) {
		t.Error("documentation host allowed to run embedded scripts")
	}
}
