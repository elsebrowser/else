package policy

import (
	"net/url"
	"testing"
)

func TestEasyList(t *testing.T) {
	f := compile(`||ads.test^
@@||ads.test/ok/$image,domain=example.org
||cdn.test/ads/*/x.js|$script,third-party
/promo/banner.$image,domain=~example.net
||promo.*/adframe
/^https?:\/\/example\.org\/ads[0-9]+$/$script
/(https?:\/\/)104\.154\..{5,}/
/(?:12345|abc)\/advert/
##.ad
example.org##.specific
example.org#@#.ad
@@||example.net^$generichide`, "")
	for _, tc := range []struct {
		target, origin, kind string
		block                bool
	}{
		{"104.154.10.20/x", "example.org", "image", true},
		{"example.org/abc/advert", "example.org", "image", true},
		{"promo.test/adframe", "example.org", "image", true},
		{"notpromo.test/adframe", "example.org", "image", false},
		{"example.org/ads123", "example.org", "script", true},
		{"example.org/ads123", "example.org", "image", false},
		{"sub.ads.test/x", "example.net", "image", true},
		{"notads.test/x", "example.net", "image", false},
		{"ads.test/ok/x", "news.example.org", "image", false},
		{"ads.test/ok/x", "example.org", "script", true},
		{"cdn.test/ads/1/x.js", "example.net", "script", true},
		{"cdn.test/ads/1/x.js", "www.cdn.test", "script", false},
		{"cdn.test/ads/1/x.js?y", "example.net", "script", false},
		{"x.test/promo/BANNER.jpg", "example.net", "image", false},
		{"x.test/promo/BANNER.jpg", "example.org", "image", true},
	} {
		u, _ := url.Parse("https://" + tc.target)
		if got := f.match(u, tc.origin, types[tc.kind]); (got != "") != tc.block {
			t.Errorf("%+v got %q", tc, got)
		}
	}
	s, e, g := f.cosmetics("news.example.org")
	if len(s) != 1 || s[0] != ".specific" || !e[".ad"] || !g {
		t.Fatal(s, e, g)
	}
	if _, _, g := f.cosmetics("example.net"); g {
		t.Fatal("generichide exception ignored")
	}
}

func BenchmarkCompileEasyList(b *testing.B) {
	for b.Loop() {
		compile(networkSnapshot, "")
		compile(selectorSnapshot, cosmetic)
	}
}

func TestSplitSnapshots(t *testing.T) {
	n, c := networkRules(), cosmeticRules()
	if len(n.domains) == 0 || len(n.byHost) == 0 || len(n.generic)+len(n.sites)+len(n.exceptions)+len(n.noGeneric) != 0 || n.genericExceptions != nil {
		t.Fatal("mixed or missing network rules")
	}
	if len(c.generic) == 0 || len(c.sites) == 0 || len(c.domains)+len(c.byHost)+len(c.byToken) != 0 {
		t.Fatal("mixed or missing cosmetic rules")
	}
}
