package main

import (
	"net/url"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/elsebrowser/else/internal/lib/resource"
)

func TestSubstitute(t *testing.T) {
	for in, want := range map[string]string{
		"//{{hosts[alt][www]}}:{{ports[http][0]}}/a":             "https://www.not-web-platform.test/a",
		"http://{{hosts[alt][www]}}:{{ports[http][0]}}/a":        "https://www.not-web-platform.test/a",
		"https://{{hosts[][]}}:{{ports[https][0]}}/a":            "https://web-platform.test/a",
		"http://{{host}}:{{ports[http][1]}}/a":                   "https://web-platform.test:8443/a",
		"http://{{domains[www1]}}:{{location[port]}}/a":          "https://www1.web-platform.test/a",
		"http://{{host}}:{{ports[http][0]}}{{location[path]}}/b": "https://web-platform.test/css/a.sub.html/b",
		"var a = '{{host}}', b = '{{ports[http][1]}}'":           "var a = 'web-platform.test', b = '8000'",
		"http://{{host}}/a":                                      "http://web-platform.test/a",
		"{{unknown()}}":                                          "{{unknown()}}",
	} {
		if got := substitute("css/a.sub.html", in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}

func TestUUIDSubstitution(t *testing.T) {
	a, b, ok := strings.Cut(substitute("test.sub.html", "{{uuid()}} {{uuid()}}"), " ")
	valid := regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$`)
	if !ok || a == b || !valid.MatchString(a) || !valid.MatchString(b) {
		t.Fatalf("UUIDs: %q %q", a, b)
	}
}

func TestServed(t *testing.T) {
	root := generated{fstest.MapFS{
		"css/a.sub.html": {Data: []byte(`<!DOCTYPE html><link rel=match href=a-ref.html><link rel=stylesheet href="http://{{hosts[alt][]}}:{{ports[http][0]}}/css/green.css"><div></div>`)},
		"css/green.css":  {Data: []byte("div{width:50px;height:50px;background:green}")},
		"css/a-ref.html": {Data: []byte(`<!DOCTYPE html><div style="width:50px;height:50px;background:green"></div>`)},
		"css/green.html": {Data: []byte(`<!DOCTYPE html><body style="background:green">`)},
		"css/b.sub.html": {Data: []byte(`<!DOCTYPE html><link rel=match href=a-ref.html>{{unknown()}}`)},
		"css/font.woff2": {Data: []byte("font")},
	}}
	r := &runner{root: root, timeout: time.Minute}
	if got := r.run("css/a.sub.html"); got == nil || got.Outcome != pass {
		t.Errorf("style sheet from another host: %+v", got)
	}
	if got := r.run("css/b.sub.html"); got == nil || got.Outcome != skipped || got.Detail != "needs server substitution" {
		t.Errorf("page that needs the server: %+v", got)
	}
	f := &files{root: root}
	for address, want := range map[string]bool{
		"https://web-platform.test/css/green.html":         true,
		"https://www.not-web-platform.test/css/green.html": true,
		"https://example.com/css/green.html":               false,
		"http://web-platform.test/css/green.html":          false,
		"https://evilweb-platform.test/css/green.html":     false,
	} {
		u, _ := url.Parse(address)
		if got := f.Load(t.Context(), u, resource.Frame) != nil; got != want {
			t.Errorf("%s: loaded is %v", address, got)
		}
	}
	// A font from elsewhere needs a permission that isn't read here.
	u, _ := url.Parse("https://not-web-platform.test/css/font.woff2")
	if f.Load(t.Context(), u, resource.Font) != nil {
		t.Error("loaded a font from another host")
	}
}
