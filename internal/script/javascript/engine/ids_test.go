package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

// Lookups by ID stay right through every kind of edit made between them.
func TestIDsAfterEdits(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<!doctype html><main id=main><p id=a></p></main>`))
	if err != nil {
		t.Fatal(err)
	}
	source := `
const get = id => document.getElementById(id), main = get("main"), a = get("a");
const check = (id, want, why) => { if (get(id) !== want) throw Error(why); };
const make = id => { const e = document.createElement("div"); if (id) e.id = id; return e; };
main.append(make()); check("a", a, "plain insert"); check("b", null, "not there yet");
const b = make("b"); main.append(b); check("b", b, "insert");
const outer = make(), c = make("c"); outer.append(c); check("c", null, "outside the document");
main.append(outer); check("c", c, "inside an insert");
const first = make("a"); main.prepend(first); check("a", first, "first of two");
main.append(first); check("a", a, "moved after the other");
first.remove(); check("a", a, "removed copy");
outer.remove(); check("c", null, "inside a removal");
const f = document.createDocumentFragment(), d = make("d"); f.append(make(), d); main.append(f); check("d", d, "fragment");
b.innerHTML = "<i id=e></i>"; check("e", b.firstChild, "innerHTML");
b.textContent = "x"; check("e", null, "textContent over an ID");
b.id = "g"; check("b", null, "renamed"); check("g", b, "new name");
b.firstChild.data = "y"; check("g", b, "text edited");
const shadow = make(); main.append(shadow); shadow.attachShadow({mode: "open"}).append(make("h")); check("h", null, "in a shadow tree");
main.replaceChildren(); check("a", null, "emptied"); check("main", main, "kept");`
	if err := runInline(t, []string{source}, doc, protocol.Window{Width: 800, Height: 600}); err != nil {
		t.Fatal(err)
	}
}
