package engine

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

// What the engine's own scripts share with each other and with Go is no part of
// the page's window.
func TestWindowHidesInternals(t *testing.T) {
	helpers := map[string]bool{}
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".js") {
			continue
		}
		src, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`\bhost\.([A-Za-z]+)`).FindAllStringSubmatch(string(src), -1) {
			helpers[m[1]] = true
		}
	}
	if len(helpers) < 20 {
		t.Fatal("helpers not found:", helpers)
	}
	for _, trace := range []bool{false, true} {
		doc, _ := html.Parse(strings.NewReader("<!doctype html><body>"))
		var names string
		if _, err := Start(t.Context(), protocol.Inline([]string{`
 const names = new Set(["elseHost", "host"].filter(k => k in window));
 for (let o = window; o; o = Object.getPrototypeOf(o)) for (const k of Reflect.ownKeys(o)) names.add(String(k));
 console.log([...names].join(" "));`}), doc,
			protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 8, TraceAPIs: trace},
			func(err error) { t.Error(err) }, func(n protocol.Note) {
				if n.Level != "debug" {
					names += n.Text
				}
			}, func(protocol.FetchRequest) *content.FetchResponse { return nil }); err != nil {
			t.Fatal(err)
		}
		for name := range strings.FieldsSeq(names) {
			if helpers[name] || name == "elseHost" || name == "host" {
				t.Error("the page can see", name)
			}
		}
	}
}
