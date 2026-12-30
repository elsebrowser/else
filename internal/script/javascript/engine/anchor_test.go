package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
)

// A scrolled box keeps what it shows in place as content above it grows,
// unless the page opts out or moves that element itself.
func TestScrolledBoxKeepsItsPlace(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>
		.box { overflow: scroll; width: 300px; height: 300px }
		.above { height: 50px }
		.shown { position: relative; top: 0; margin-top: 100px; margin-bottom: 600px; height: 20px }
		#c { overflow-anchor: none }
	</style><body>
	<div class=box id=a><div class=above></div><div class=shown></div></div>
	<div class=box id=b><div class=above></div><div class=shown></div></div>
	<div class=box id=c><div class=above></div><div class=shown></div></div>
	<p id=out>`))
	err := runInline(t, []string{`
		const got = [];
		for (const id of ["a", "b", "c"]) {
			const box = document.getElementById(id);
			box.scrollTop = 100;
			if (id === "b") box.lastElementChild.style.top = "10px";
			box.firstElementChild.style.height = "100px";
			got.push(box.scrollTop);
		}
		document.getElementById("out").textContent = got.join(" ");
	`}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for n := range doc.Descendants() {
		if n.Type == html.TextNode && n.Parent.Data == "p" {
			got += n.Data
		}
	}
	if want := "150 100 100"; got != want {
		t.Errorf("boxes scrolled to %q, want %q", got, want)
	}
}
