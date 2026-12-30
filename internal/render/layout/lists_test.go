package layout_test

import (
	"strings"
	"testing"
)

func TestListsAndPre(t *testing.T) {
	list := build(t, "<ol start=3><li>First<ul><li>Inside</li></ul></li><li value=7>Last</li></ol><pre>  a  b\n  c</pre><img alt='photo'>", 400)
	r := runs(list)
	var words []string
	for _, run := range r {
		words = append(words, run.Text)
	}
	if got := strings.Join(words, "|"); got != "3. |First|Inside|7. |Last|  a  b|  c|photo" {
		t.Fatal(got)
	}
	if r[2].Dot.X <= r[1].Dot.X || !r[5].Style.Mono || r[6].Dot.Y <= r[5].Dot.Y {
		t.Fatal("indentation or preformatted line break")
	}
}

func TestNestedListMarkerDefaults(t *testing.T) {
	r := build(t, `<ul style="list-style:none"><li>Outer<ul><li>Inner<ul><li>Deep</li></ul></li><li style="list-style:none">Plain</li></ul></li></ul>`, 400).Commands
	var words []string
	for _, cmd := range r {
		switch {
		case cmd.Text != "":
			words = append(words, cmd.Text)
		case cmd.Box != nil && cmd.Box.Border[0] > 0:
			words = append(words, "circle")
		case cmd.Box == nil && cmd.Bounds.Dx() < 10:
			words = append(words, "square")
		}
	}
	if got := strings.Join(words, "|"); got != "Outer|circle|Inner|square|Deep|Plain" {
		t.Fatal(got)
	}
}

func TestListAndHeadingDefaultMarginsScaleWithFont(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:flex;flex-direction:column}ul,h3{font-size:24px;line-height:24px}h3{margin-top:0}</style><main><ul><li style="list-style:none">A</li></ul><h3>B</h3><h3>C</h3></main>`, 390)
	if l.line("B").Min.Y-l.line("A").Max.Y != 24 || l.line("C").Min.Y-l.line("B").Max.Y != 24 {
		t.Fatal(l)
	}
}
