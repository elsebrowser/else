package csp

import (
	"net/url"
	"testing"
)

func TestSources(t *testing.T) {
	self, _ := url.Parse("https://www.example.com/page")
	for _, tc := range []struct {
		policy, address string
		want            bool
	}{
		{"", "https://other.example/a.js", true},
		{"img-src 'none'", "https://other.example/a.js", true},
		{"script-src 'none'", "https://www.example.com/a.js", false},
		{"script-src", "https://www.example.com/a.js", false},
		{"default-src 'self'", "https://www.example.com/a.js", true},
		{"default-src 'self'", "https://cdn.example.com/a.js", false},
		{"default-src 'none'; SCRIPT-SRC 'SELF'", "https://www.example.com/a.js", true},
		{"script-src 'self'; script-src *", "https://cdn.example.com/a.js", false},
		{"script-src 'self'; script-src-elem https:", "https://cdn.example.com/a.js", true},
		{"script-src *.example.com", "https://cdn.example.com/a.js", true},
		{"script-src *.example.com", "https://example.com/a.js", false},
		{"script-src *.example.com", "https://badexample.com/a.js", false},
		{"script-src http://cdn.example.com", "https://cdn.example.com/a.js", true},
		{"script-src cdn.example.com", "http://cdn.example.com/a.js", false},
		{"script-src cdn.example.com", "https://cdn.example.com:8443/a.js", false},
		{"script-src cdn.example.com:*", "https://cdn.example.com:8443/a.js", true},
		{"script-src cdn.example.com/js/", "https://cdn.example.com/js/a.js", true},
		{"script-src cdn.example.com/js", "https://cdn.example.com/js/a.js", false},
		{"script-src *, script-src 'self'", "https://cdn.example.com/a.js", false},
	} {
		u, _ := url.Parse(tc.address)
		l := Parse([]string{tc.policy})
		if got := l.Script(self, u, "", false); got != tc.want {
			t.Errorf("%q allows %s: %v", tc.policy, tc.address, got)
		}
		if got := l.Request(self, u); got != tc.want {
			t.Errorf("%q requests %s: %v", tc.policy, tc.address, got)
		}
	}
	far, _ := url.Parse("https://api.example.net/")
	if l := Parse([]string{"default-src 'self'; connect-src api.example.net"}); !l.Connect(self, far) || l.Connect(self, self) {
		t.Error("connect-src")
	}
	l := Parse([]string{"default-src 'self'; img-src pictures.example.net; style-src 'none'; style-src-elem https:"})
	pictures, _ := url.Parse("https://pictures.example.net/a.png")
	for _, tc := range []struct {
		address    *url.URL
		directives []string
		want       bool
	}{
		{pictures, []string{"img-src", "default-src"}, true},
		{self, []string{"img-src", "default-src"}, false},
		{pictures, []string{"font-src", "default-src"}, false},
		{self, []string{"font-src", "default-src"}, true},
		{pictures, []string{"style-src-elem", "style-src", "default-src"}, true},
		{pictures, []string{"style-src", "default-src"}, false},
	} {
		if l.Load(self, tc.address, tc.directives...) != tc.want {
			t.Errorf("%v from %s: %v", tc.directives, tc.address, !tc.want)
		}
	}
	if !(List)(nil).Load(self, pictures, "img-src") {
		t.Error("no policy refuses a picture")
	}
}

func TestInline(t *testing.T) {
	const hash = "'sha256-CihokcEcBW4atb/CW/XWsvWwbTjqwQlE9nj9ii5ww5M='" // console.log(1)
	for _, tc := range []struct {
		policy                 string
		plain, nonce, handlers bool
		eval                   bool
	}{
		{"", true, true, true, true},
		{"script-src 'self'", false, false, false, false},
		{"script-src 'self' 'unsafe-inline' 'unsafe-eval'", true, true, true, true},
		{"script-src 'nonce-Ab1' 'unsafe-inline'", false, true, false, false},
		{"script-src 'nonce-ab1'", false, false, false, false},
		{"script-src 'nonce-Ab1' 'strict-dynamic'; script-src-attr 'unsafe-inline'", false, true, true, false},
		{"script-src " + hash, true, true, false, false},
		{"default-src 'unsafe-inline', script-src 'none'", false, false, false, false},
	} {
		l := Parse([]string{tc.policy})
		if got := l.Inline("", "console.log(1)"); got != tc.plain {
			t.Errorf("%q: inline %v", tc.policy, got)
		}
		if got := l.Inline("Ab1", "console.log(1)"); got != tc.nonce {
			t.Errorf("%q: nonce %v", tc.policy, got)
		}
		if l.Handlers() != tc.handlers || l.Eval() != tc.eval {
			t.Errorf("%q: handlers %v, eval %v", tc.policy, l.Handlers(), l.Eval())
		}
	}
	self, _ := url.Parse("https://www.example.com/")
	l := Parse([]string{"script-src 'self' 'nonce-Ab1' 'strict-dynamic'"})
	if l.Script(self, self, "", false) || !l.Script(self, self, "Ab1", false) || !l.Script(self, self, "", true) || !l.Request(self, self) {
		t.Error("strict-dynamic")
	}
	if Parse([]string{"sandbox allow-forms"}).Blocked() == "" || Parse([]string{"default-src 'none'"}).Blocked() == "" || Parse([]string{"img-src 'none'"}).Blocked() != "" || Parse([]string{"require-trusted-types-for 'script'"}).Blocked() != "" ||
		Parse([]string{"sandbox allow-scripts; script-src 'self'"}).Blocked() != "" {
		t.Error("blocked")
	}
}

func TestIntact(t *testing.T) {
	const small, large = "sha256-LPJNul+wow4m6DsqxbninhsWHlwfp0JecwQzYpOLmCQ=", "sha384-WeF0h3dEjGnea4ANejO7+5/xtGPkQ1TDVTvNucZm+pASWjx5+QOXvfX2oT3oKGhP"
	for integrity, want := range map[string]bool{
		"": true, "md5-x": true, small: true, " " + small + "?x ": true, "sha256-x": false, "sha256-x " + small: true, "SHA384-x " + small: false,
		large + " " + small: true, "sha512-x": false,
	} {
		if Intact(integrity, []byte("hello")) != want {
			t.Errorf("%q isn't %v", integrity, want)
		}
	}
}

func TestWorker(t *testing.T) {
	self, _ := url.Parse("https://example.org/page")
	for _, test := range []struct {
		policy, address string
		want            bool
	}{
		{"", "blob:https://example.org/1", true},
		{"worker-src 'self'", "https://example.org/w.js", true},
		{"worker-src 'self'", "blob:https://example.org/1", false},
		{"worker-src *", "data:,1", false},
		{"worker-src blob:", "blob:https://example.org/1", true},
		{"child-src 'none'; script-src 'self'", "https://example.org/w.js", false},
		{"worker-src 'self'; script-src 'none'", "https://example.org/w.js", true},
		{"default-src 'self'", "https://other.example/w.js", false},
		{"script-src 'nonce-a' 'strict-dynamic'", "https://example.org/w.js", true},
	} {
		u, err := url.Parse(test.address)
		if err != nil {
			t.Fatal(err)
		}
		if got := Parse([]string{test.policy}).Worker(self, u); got != test.want {
			t.Errorf("%q with %q: %t", test.address, test.policy, got)
		}
	}
}

func TestTrustedTypes(t *testing.T) {
	list := Parse([]string{"trusted-types * 'allow-duplicates'; require-trusted-types-for 'other'", "trusted-types Site; require-trusted-types-for 'script'"})
	if !list.RequiresTrustedTypes() || !list.TrustedPolicy("Site", false) || list.TrustedPolicy("site", false) || list.TrustedPolicy("Site", true) {
		t.Error("all policies must allow the name and duplication")
	}
	if !list[:1].TrustedPolicy("Site", true) || list[:1].RequiresTrustedTypes() || Parse([]string{"trusted-types 'none'"}).TrustedPolicy("default", false) {
		t.Error("wildcard, sink group or empty allowlist")
	}
}

func TestUpgradeInsecureRequests(t *testing.T) {
	base, _ := url.Parse("https://example.org/")
	policy := Parse([]string{"default-src 'self'", "img-src https:; Upgrade-Insecure-Requests"})
	if Parse([]string{"report-uri /upgrade-insecure-requests"}).Upgrade() || !policy.Upgrade() {
		t.Fatal("incorrect directive matching")
	}
	for raw, want := range map[string]string{
		"http://cdn.example.org:80/a%2Fb?v=3#id": "https://cdn.example.org/a%2Fb?v=3#id",
		"http://example.org:8080/image":          "https://example.org:8080/image",
		"https://example.org:80/":                "https://example.org:80/",
		"/relative":                              "https://example.org/relative",
		"http://user@example.org/":               "",
		"ftp://example.org/":                     "",
	} {
		got := ""
		if u := policy.Upgrade().Resolve(base, raw); u != nil {
			got = u.String()
		}
		if got != want {
			t.Errorf("%s got %q want %q", raw, got, want)
		}
	}
}
