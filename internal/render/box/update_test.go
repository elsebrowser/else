package box_test

import (
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/layout"
)

// Changing one element lays out that element and its ancestors only, and
// gives the same result as laying out the whole page again.
func TestUpdateReusesTheRestOfThePage(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<body style="font:16px Helvetica">`)
	for i := range 200 {
		fmt.Fprintf(&b, `<section><h3>Section %d</h3><div style="display:flex"><div style="flex:1"><p>Some text that wraps over a few lines in a narrow column, with <b>bold</b> words.</p></div><div style="flex:1;position:relative"><p id=p%d>Second column.</p><span style="position:absolute;right:0;top:0">x</span></div></div><div style="display:grid;grid-template-columns:1fr 1fr"><div>one</div><div>two</div></div></section>`, i, i)
	}
	page, err := html.Parse([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	p.EnsureStyles(600)
	r := styled(&page, p.Styles, nil, 600, 0)
	defer r.Close()
	full := r.Stats.Layouts
	before := r.Root.Size.Y

	// Borrow a 300px height from another declaration.
	donor, _ := html.Parse([]byte(`<div style="height:300px">`))
	d := layout.Prepared{Page: &donor}
	d.EnsureStyles(600)
	var tall style.Length
	for n := range donor.DOM.Descendants() {
		if n.Data == "div" {
			tall = d.Styles[n].Height
		}
	}
	for n := range page.DOM.Descendants() {
		if id, _ := state.Attr(n, "id"); id != "p100" {
			continue
		}
		c := p.Styles[n]
		c.Height = tall
		r.Update(n, c)
		changed := maps.Clone(p.Styles)
		changed[n] = c
		fresh := styled(&page, changed, nil, 600, 0)
		defer fresh.Close()
		if !reflect.DeepEqual(r.Geometry(), fresh.Geometry()) {
			t.Error("the updated layout differs from a fresh one")
		}
		if r.Root.Size.Y <= before {
			t.Errorf("page height %d did not grow from %d", r.Root.Size.Y, before)
		}
	}
	t.Logf("full layout: %d layouts; after the change: %d layouts, %d fragments reused", full, r.Stats.Layouts, r.Stats.Reused)
	if r.Stats.Layouts > 20 {
		t.Errorf("%d layouts after one change", r.Stats.Layouts)
	}
}
