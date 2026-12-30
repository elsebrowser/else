package engine

import (
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
)

func TestModuleGraph(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p></p>"))
	const base = "https://example.invalid/a/"
	files := map[string]string{
		base + "main.js":    `import {message} from './lib/msg.js'; document.querySelector("p").textContent+=message;`,
		base + "lib/msg.js": `import "../main.js"; export const message=import.meta.url;`,
	}
	calls := 0
	fetch := func(r protocol.FetchRequest) *content.FetchResponse {
		calls++
		if !r.Module || r.Method != "GET" || files[r.URL] == "" {
			t.Fatalf("unexpected request %+v", r)
		}
		return &content.FetchResponse{URL: r.URL, Status: 200, Body: []byte(files[r.URL])}
	}
	entries := []protocol.Script{{Module: true, URL: base + "main.js"}, {Module: true, URL: base + "main.js"}, {Module: true, Code: `import("./lib/msg.js").then(m=>document.querySelector('p').textContent+=m.message)`}}
	err := RunDocument(t.Context(), entries, doc, protocol.Window{Base: base, ImportLimit: 2}, func(err error) { t.Error(err) }, fetch)
	p := selector.QueryAll(doc, "p")[0]
	if err != nil || calls != 2 || p.FirstChild == nil || p.FirstChild.Data != strings.Repeat(base+"lib/msg.js", 2) {
		t.Fatal(err, calls, p.FirstChild)
	}
}

func TestModuleFailureIsolation(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p></p>"))
	var warnings []error
	err := RunScripts(t.Context(), []protocol.Script{{Module: true, Code: `import "bare"`}, {Module: true, Code: `throw Error('broken')`}, {Module: true, Code: `document.querySelector("p").textContent="ok"`}}, doc, protocol.Window{}, func(e error) { warnings = append(warnings, e) })
	if err != nil || len(warnings) != 2 || selector.QueryAll(doc, "p")[0].FirstChild == nil {
		t.Fatal(err, warnings)
	}
}

func TestStaticImportHints(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p></p>"))
	const base = "https://example.invalid/"
	scripts := []protocol.Script{
		{ImportMap: true, Code: `{"imports":{"lib":"/b.js"}}`},
		{Module: true, URL: base + "entry.js"},
	}
	var calls []string
	fetch := func(r protocol.FetchRequest) *content.FetchResponse {
		calls = append(calls, r.URL)
		resp := &content.FetchResponse{URL: r.URL, Status: 200, Body: []byte("export const x=1")}
		var want []string
		switch r.URL {
		case base + "entry.js":
			resp.URL = base + "dir/entry.js"
			resp.Body = []byte(`import "./a.js"; import "lib"; import "../b.js"; export {x} from "./c.js"; if(false)import("./later.js")`)
		case base + "dir/a.js":
			want = []string{base + "b.js", base + "dir/c.js"}
		}
		if !slices.Equal(r.Imports, want) {
			t.Errorf("at %s got %v, want %v", r.URL, r.Imports, want)
		}
		return resp
	}
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{Base: base, URL: base, ImportLimit: 8}, func(e error) { t.Error(e) }, fetch)
	if err != nil || !slices.Equal(calls, []string{base + "entry.js", base + "dir/a.js", base + "b.js", base + "dir/c.js"}) {
		t.Fatal(err, calls)
	}
}
