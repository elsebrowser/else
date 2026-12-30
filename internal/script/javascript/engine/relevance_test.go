package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

// A block with content-visibility: auto that goes out of view doesn't show
// those that are still far from it, and each is told in the order of the page.
func TestRelevanceAfterScroll(t *testing.T) {
	const page = `<!doctype html><style>body{margin:0}div{content-visibility:auto;contain-intrinsic-size:1px 4000px}i{display:block;height:4000px}</style>
 <body><div id=a><i></i></div><div id=b><i></i></div><div id=c><i></i></div><div id=d><i></i></div><p id=out></p>`
	for range 8 { // in case the order varies
		doc, _ := html.Parse(strings.NewReader(page))
		err := runInline(t, []string{`
			const said = [];
			for (const el of document.querySelectorAll("div"))
				el.addEventListener("contentvisibilityautostatechange", e => said.push(el.id + (e.skipped ? "-" : "+")));
			const after = (n, then) => requestAnimationFrame(() => n ? after(n - 1, then) : then());
			addEventListener("load", () => after(3, () => {
				scrollTo(0, 14000);
				after(5, () => { document.getElementById("out").textContent = said.join(" "); });
			}));
		`}, doc, protocol.Window{Frames: 100, Width: 800, Height: 600, SkipDistant: true})
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for n := range doc.Descendants() {
			if n.Type == html.TextNode && n.Parent.Data == "p" {
				got += n.Data
			}
		}
		if want := "a+ b- c- d- d+ a-"; got != want {
			t.Fatalf("events %q, want %q", got, want)
		}
	}
}
