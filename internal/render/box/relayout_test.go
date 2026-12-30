package box_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/box"
	"github.com/elsebrowser/else/internal/render/layout"

	xhtml "golang.org/x/net/html"
)

// matched pairs the nodes of a later page with those of an earlier one, as a
// script's changes do: a node that is as it was, in a parent that is too.
func matched(now, was *xhtml.Node, from map[*xhtml.Node]*xhtml.Node) {
	from[now] = was
	old := was.FirstChild
	for n := now.FirstChild; n != nil; n = n.NextSibling {
		for o := old; o != nil; o = o.NextSibling {
			if o.Type == n.Type && o.Data == n.Data && slices.Equal(o.Attr, n.Attr) && (n.FirstChild == nil || o.FirstChild == nil || slices.Equal(n.FirstChild.Attr, o.FirstChild.Attr)) {
				matched(n, o, from)
				old = o.NextSibling
				break
			}
		}
	}
}

func relaidPage(t *testing.T, markup string, width int) (*document.Page, *layout.Prepared) {
	t.Helper()
	page, err := html.Parse([]byte(markup))
	if err != nil {
		t.Fatal(err)
	}
	p := &layout.Prepared{Page: &page}
	p.EnsureStyles(width)
	return &page, p
}

// A page that a script has changed is laid out as it would be from nothing,
// with only the boxes that changed and those around them laid out again.
func TestRelayoutKeepsWhatIsTheSame(t *testing.T) {
	section := func(i int, edit string) string {
		extra, text, class, side, cell := "", "Some text that wraps over a few lines in a narrow column, with <b>bold</b> words.", "", "", "two"
		switch edit {
		case "add":
			extra = `<p class=new>A new paragraph <i>here</i>.</p><ul><li>and a list</ul>`
		case "text":
			text = "Short."
		case "class":
			class = ` class="open"`
		case "hide":
			side = ` hidden`
		case "cell":
			cell = "a cell with rather more in it than before"
		}
		return fmt.Sprintf(`<section%s><h3 id=h%d>Section %d</h3>%s<div style="display:flex"><aside%s style="width:120px">Side <a href="/x">link</a></aside><div style="flex:1"><p>%s</p><p>Text <span style="float:right">floated</span> around.</p></div>
<div style="flex:1;position:relative"><p id=p%d>Second column.</p><span style="position:absolute;right:0;top:0">x</span></div></div>
<ul><li>one<li>two <em>items</em></ul><table><tr><td>one<td>%s</table><div style="display:grid;grid-template-columns:1fr 1fr"><div>one</div><div class=q>two</div></div></section>`,
			class, i, i, extra, side, text, i, cell)
	}
	markup := func(edit string, at int) string {
		var b strings.Builder
		b.WriteString(`<style>body{font:16px Helvetica}.q::before{content:"> "}.open p{color:red}.open h3{font-size:30px}[hidden]{display:none}</style><body>`)
		for i := range 60 {
			if i == at {
				b.WriteString(section(i, edit))
			} else if edit != "remove" || i != at+1 {
				b.WriteString(section(i, ""))
			}
		}
		return b.String()
	}
	for _, edit := range []string{"", "add", "text", "class", "hide", "cell", "remove"} {
		before, p := relaidPage(t, markup("", 30), 600)
		old := box.Layout(box.Page{Root: before.DOM, Styles: p.Styles, Width: 600})
		full := old.Stats.Layouts
		after, q := relaidPage(t, markup(edit, 30), 600)
		from := map[*xhtml.Node]*xhtml.Node{}
		matched(after.DOM, before.DOM, from)
		page := box.Page{Root: after.DOM, Styles: q.Styles, Width: 600}
		start := time.Now()
		got := old.Relayout(page, from)
		quick := time.Since(start)
		start = time.Now()
		want := box.Layout(page)
		whole := time.Since(start)
		if !reflect.DeepEqual(got.Geometry(), want.Geometry()) {
			t.Errorf("%q: the layout differs from a fresh one", edit)
		}
		if !reflect.DeepEqual(got.Paint(nil), want.Paint(nil)) {
			t.Errorf("%q: what is painted differs from a fresh layout", edit)
		}
		t.Logf("%q: %d layouts, %d fragments reused, of %d, in %v and not %v", edit, got.Stats.Layouts, got.Stats.Reused, full, quick.Round(time.Millisecond/10), whole.Round(time.Millisecond/10))
		if got.Stats.Layouts > full/10 {
			t.Errorf("%q: %d layouts of %d after one change", edit, got.Stats.Layouts, full)
		}
		old.Close()
		got.Close()
		want.Close()
	}
}

// Hiding a row changes the table grid, but the tables inside the remaining
// cells can still use their measured widths and line breaks.
func TestRelayoutCollapsedRow(t *testing.T) {
	page := func(hidden bool) box.Page {
		var b strings.Builder
		b.WriteString("<table><tbody>")
		for i := range 30 {
			attr := ""
			if hidden && i == 1 {
				attr = " style='display:none'"
			}
			fmt.Fprintf(&b, "<tr id=r%d%s><td><table><tr><td>%d<td>Words to wrap over a few lines in a narrow cell.</table>", i, attr, i)
		}
		b.WriteString("</tbody></table>")
		doc, p := relaidPage(t, b.String(), 240)
		return box.Page{Root: doc.DOM, Styles: p.Styles, Width: 240, Hits: true}
	}
	before := page(false)
	old := box.Layout(before)
	for _, hidden := range []bool{true, false} {
		after := page(hidden)
		from := map[*xhtml.Node]*xhtml.Node{}
		matched(after.Root, before.Root, from)
		got := old.Relayout(after, from)
		old.Close()
		want := box.Layout(after)
		if !reflect.DeepEqual(got.Geometry(), want.Geometry()) || !reflect.DeepEqual(got.Paint(nil), want.Paint(nil)) {
			t.Errorf("hidden=%v: geometry or paint differs from a fresh layout", hidden)
		}
		if got.Stats.Layouts >= want.Stats.Layouts/2 {
			t.Errorf("hidden=%v: laid out %d of %d boxes again", hidden, got.Stats.Layouts, want.Stats.Layouts)
		}
		want.Close()
		before, old = after, got
	}
	old.Close()
}
