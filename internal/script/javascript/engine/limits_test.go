package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
)

// A page that asks for two gigabytes gets an error it can catch, and one that
// changes what every Set and Map does still has its animations finished.
func TestHostilePagesKeepRunning(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><body><p id=out>`))
	err := runInline(t, []string{`
		let caught = "";
		try { new Int32Array(536870911); } catch (e) { caught = e.name; }
		class Mine extends Uint8Array {}
		const small = new Mine(4);
		for (const type of [Set, Map]) {
			for (const key of Reflect.ownKeys(type.prototype)) {
				if (key !== "constructor") Object.defineProperty(type.prototype, key, {value: 1});
			}
		}
		document.getElementById("out").textContent = [caught, small.length, small instanceof Uint8Array, new Uint8Array(2).constructor === Uint8Array].join(" ");
	`}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
	var text func(n *html.Node) string
	text = func(n *html.Node) string {
		out := ""
		if n.Type == html.TextNode {
			out = n.Data
		}
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			out += text(k)
		}
		return out
	}
	if got, want := strings.TrimSpace(text(doc)), "RangeError 4 true true"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
