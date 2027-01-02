package layout

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// marked returns the element whose id is x followed by a number.
func marked(p *Prepared, i int) *html.Node {
	for n := range p.Page.DOM.Descendants() {
		if id, _ := state.Attr(n, "id"); id == fmt.Sprint("x", i) {
			return n
		}
	}
	return nil
}

// Adding, changing or taking out a row of a long list must not style, lay out or
// paint the others again, which takes about a hundred allocations for each. They
// only have to be put in their new places.
func TestEditWorkIsLocal(t *testing.T) {
	work := func(rows int) float64 {
		p, _ := hoverPage(t, hoverRowsCSS, hoverRows(rows))
		i := 0
		return testing.AllocsPerRun(10, func() { editRow(t, p, i); i++ })
	}
	if short, long := work(50), work(2000); long > short+8*(2000-50) {
		t.Errorf("an edit made %.0f allocations with 50 rows and %.0f with 2000", short, long)
	}
}

// editRow takes a row out, or puts one in.
func editRow(t testing.TB, p *Prepared, i int) *paint.List {
	body := p.Page.DOM.LastChild.LastChild
	at := body.FirstChild.NextSibling
	e := Edit{Gone: []*html.Node{at}}
	if i%2 == 1 {
		e = Edit{Added: []Addition{{clone(at), body, at}}}
	}
	list, ok, err := p.Edit(e)
	if err != nil || !ok {
		t.Fatal("not edited in place", err)
	}
	return list
}

func BenchmarkEditRow(b *testing.B) {
	for _, rows := range []int{50, 1000, 10000} {
		b.Run(fmt.Sprint(rows), func(b *testing.B) {
			p, _ := hoverPage(b, hoverRowsCSS, hoverRows(rows))
			b.ReportAllocs()
			b.ResetTimer()
			for i := range b.N {
				editRow(b, p, i)
			}
		})
	}
}

// A page that is changed in place has to be the one that it would be if it had
// been like that from the start.
func TestEditMatchesFreshPage(t *testing.T) {
	// Each has its rows marked, which are changed in turn.
	rows := func(format string) string {
		var b strings.Builder
		for i := range 6 {
			fmt.Fprintf(&b, strings.ReplaceAll(format, "#", fmt.Sprintf(" id=x%d ", i)), i)
		}
		return b.String()
	}
	const tall = `.r{height:30px;background:#eee}`
	usual := []string{"rows", "menu", "nested", "boxed", "after", "links", "hovered", "gradient", "flex", "icons", "margins", "badges", "buttons", "inline", "between text", "counter", "sticky", "fixed", "row faded", "row turned", "scrolls", "z-index", "floats in rows"}
	for name, tt := range map[string][2]string{
		"rows":           {hoverRowsCSS, rows(`<div#class=r><i></i>File %d<span>9 KB</span></div>`)},
		"menu":           {tall + `.m{position:absolute;top:20px;width:90px;padding:4px;border:1px solid red;border-radius:4px;box-shadow:0 2px 4px #0005;background:white}`, `<p>before</p><div class=m>` + rows(`<div#class=r>%d</div>`) + `</div>`},
		"nested":         {tall + `section{margin:9px;border:2px solid red}`, `<section><section>` + rows(`<div#class=r>%d</div>`) + `</section><div class=r>in</div></section><div class=r>out</div>`},
		"boxed":          {tall + `main{background:pink;padding:5px}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"after":          {tall, rows(`<div#class=r>%d</div>`) + `<p style="height:20px">text <b>after</b></p>`},
		"links":          {tall + `a{cursor:pointer}`, rows(`<div#class=r><a href=x%d>link</a></div>`)},
		"hovered":        {tall + `.r:hover{background:red}`, rows(`<div#class=r>%d</div>`)},
		"gradient":       {tall + `.r{background:linear-gradient(red,blue);border:1px solid}`, rows(`<div#class=r>%d</div>`)},
		"flex":           {tall + `main{display:flex;flex-direction:column;gap:4px}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"flex row":       {tall + `main{display:flex}.r{flex:1}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"icons":          {tall, rows(`<div#class=r><svg width=9 height=9><rect width=9 height=9 /></svg>%d <b style="display:inline-block">x</b></div>`)},
		"margins":        {tall + `.r{margin:10px 0}`, rows(`<div#class=r>%d</div>`)},
		"uneven":         {`.r{font-size:13px;line-height:1.37}`, rows(`<div#class=r>%d</div>`)},
		"own margins":    {tall + `#x2{margin:40px 0 -7px}`, rows(`<div#class=r>%d</div>`)},
		"grid":           {tall + `main{display:grid;grid-template-columns:1fr 1fr}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"centred":        {tall + `main{display:flex;flex-direction:column;justify-content:center;height:290px}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"striped":        {tall + `.r:nth-child(2n){background:pink}`, rows(`<div#class=r>%d</div>`)},
		"first":          {tall + `.r:first-child{background:pink}`, rows(`<div#class=r>%d</div>`)},
		"last":           {tall + `.r:last-child{background:pink}`, rows(`<div#class=r>%d</div>`)},
		"not last":       {tall + `.r:not(:last-child){background:pink}`, rows(`<div#class=r>%d</div>`)},
		"next to":        {tall + `.r+.r{background:pink}`, rows(`<div#class=r>%d</div>`)},
		"follows":        {tall + `#x0~.r b{color:red}`, rows(`<div#class=r><b>%d</b></div>`)},
		"has":            {tall + `main:has(#x1){background:pink}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"empty":          {tall + `main{min-height:20px}main:empty{background:pink}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"counted":        {tall + `.r::before{counter-increment:a;content:counter(a)}`, rows(`<div#class=r>%d</div>`)},
		"list":           {``, `<ol>` + rows(`<li#>%d</li>`) + `</ol>`},
		"in an item":     {tall, `<ul><li>` + rows(`<div#class=r>%d</div>`) + `</ul>`},
		"sibling count":  {`.r{height:calc(1px*sibling-count() + 20px)}`, rows(`<div#class=r>%d</div>`)},
		"between text":   {tall, `a<div id=x0 class=r>0</div>b<div id=x1 class=r>1</div>c`},
		"inline":         {``, `<p>` + rows(`<b#>%d </b>`) + `</p>`},
		"float":          {`.r{float:left;width:90px;height:30px}`, rows(`<div#class=r>%d</div>`) + `<p>text beside</p>`},
		"beside float":   {tall + `aside{float:right;height:200px;width:50px;background:red}`, `<aside>f</aside>` + rows(`<div#class=r>%d</div>`)},
		"scrolls":        {tall + `main{overflow:auto;height:90px}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"clips":          {tall + `main{overflow:hidden;height:90px;border-radius:9px}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"row clips":      {tall + `.r{overflow:hidden;border-radius:9px}`, rows(`<div#class=r><b style="background:red">%d long</b></div>`)},
		"turned":         {tall + `main{transform:rotate(3deg)}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"row turned":     {tall + `.r{transform:rotate(3deg)}`, rows(`<div#class=r>%d</div>`)},
		"faded":          {tall + `main{opacity:.5}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"row faded":      {tall + `.r{opacity:.5}`, rows(`<div#class=r>%d</div>`)},
		"table":          {``, `<table>` + rows(`<tr#><td>%d<td>x</tr>`) + `</table>`},
		"in a cell":      {tall, `<table><tr><td>` + rows(`<div#class=r>%d</div>`) + `<td>x</table>`},
		"columns":        {tall + `main{columns:2}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"escapes":        {tall + `main{position:relative}b{position:absolute;right:0}`, `<main>` + rows(`<div#class=r>%d<b>out</b></div>`) + `</main>`},
		"pinned":         {tall + `b{position:absolute;bottom:0;right:0}main{position:relative}`, `<main><b>foot</b>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"z-index":        {tall + `.r{position:relative}#x1,#x4{z-index:-1}#x2{z-index:3}`, rows(`<div#class=r>%d</div>`)},
		"sticky":         {tall + `header{position:sticky;top:0;background:red}`, `<header>top</header>` + rows(`<div#class=r>%d</div>`) + `<p style="height:900px">`},
		"fixed":          {tall + `header{position:fixed;top:0;background:red}`, `<header>top</header>` + rows(`<div#class=r>%d</div>`)},
		"body":           {tall + `body{background:linear-gradient(red,blue)}`, rows(`<div#class=r>%d</div>`)},
		"html":           {tall + `html{background:pink}body{background:red;border:1px solid}`, rows(`<div#class=r>%d</div>`)},
		"outlined":       {tall + `main{outline:2px solid red}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"row outlined":   {tall + `.r{outline:2px solid red}`, rows(`<div#class=r>%d</div>`)},
		"container":      {tall + `main{container-type:inline-size}@container (width>90px){.r{color:red}}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"hidden":         {tall + `#x1,#x3{display:none}`, rows(`<div#class=r>%d</div>`)},
		"zoomed":         {tall + `main{zoom:1.5}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"first line":     {tall + `main::first-line{color:red}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"first letter":   {tall + `main::first-letter{color:red}`, `<main>` + rows(`<div#class=r>a%d</div>`) + `</main>`},
		"wide":           {tall + `main{width:fit-content}`, `<main>` + rows(`<div#class=r>%[1]d<span style="padding-left:%[1]d0px"></span></div>`) + `</main>`},
		"badges":         {tall + `.r{position:relative}i{position:absolute;right:4px;top:2px;background:red}`, rows(`<div#class=r>%d<i>new</i></div>`)},
		"buttons":        {tall + `button{background:pink;border:1px solid}`, rows(`<div#class=r>%d <button>x</button></div>`)},
		"counter":        {tall + `footer{background:#eee}`, rows(`<div#class=r>%d</div>`) + `<footer><b id=n>6</b> items left</footer>`},
		"floats in rows": {tall + `b{float:right;background:pink}`, rows(`<div#class=r>%d<b>f</b></div>`)},
		"rooted floats":  {tall + `.r{display:flow-root}b{float:right;background:pink}`, rows(`<div#class=r>%d<b>f</b></div>`)},
		"raised in rows": {tall + `.r p{position:relative;margin:0;background:pink}`, rows(`<div#class=r>%d<p>p</p></div>`)},
		"last raised":    {tall + `.r p{margin:0;background:pink}#x5 p{position:relative}`, rows(`<div#class=r>%d<p>p</p></div>`)},
		"last float":     {tall + `.r{display:flow-root}b{background:pink}#x5 b{float:right}`, rows(`<div#class=r>%d<b>f</b></div>`)},
		"beside a class": {tall + `.tall+.r{border:1px solid}.red~.r{color:blue}`, rows(`<div#class=r>%d</div>`)},
		"has a class":    {tall + `main:has(.tall){border:1px solid}`, `<main>` + rows(`<div#class=r>%d</div>`) + `</main>`},
		"words":          {``, `<p id=n>one</p>` + rows(`<div#class=r>%d</div>`)},
		"details":        {tall, `<details open><summary>s</summary>` + rows(`<div#class=r>%d</div>`) + `</details>`},
		"fieldset":       {tall, `<fieldset><legend>s</legend>` + rows(`<div#class=r>%d</div>`) + `</fieldset>`},
	} {
		t.Run(name, func(t *testing.T) {
			tt[0] += changesCSS
			p, list := hoverPage(t, tt[0], tt[1])
			apart, all := 0, 0
			now := 0.
			check := func(what string, e Edit) {
				t.Helper()
				// Leave the pointer on a row, which may be one that goes.
				at := Pointer{Page: image.Pt(20, 15+30*(all%6))}
				at.Fixed = at.Page
				now++
				if next, err := p.Advance(now, p.Point(list, at), 400, 300, 1); err != nil {
					t.Fatal(err)
				} else if next != nil {
					list = next
				}
				was := p.kept.laid
				var ok bool
				var err error
				before := p.kept.list
				if list, ok, err = p.Edit(e); err != nil {
					t.Fatal(err)
				} else if ok && list == nil {
					list = before
				}
				all++
				if ok && p.kept.laid == was {
					apart++
				}
				if !ok {
					// It has to be prepared again, which the one below is.
					for _, n := range e.Gone {
						if n.Parent != nil {
							n.Parent.RemoveChild(n)
						}
					}
					for _, a := range e.Added {
						if a.Node.Parent == nil {
							a.Parent.InsertBefore(a.Node, a.Before)
						}
					}
					for _, c := range e.Changed {
						c.Node.Attr = append(slices.Clone(c.Attr), marksOf(c.Node)...)
					}
				}
				fresh, _ := hoverPage(t, tt[0], "")
				fresh.Page.DOM = p.Page.DOM // with the same nodes, and what is marked on them
				fresh.PrepareRenderStyles()
				want, err := fresh.LayoutViewport(400, 300, 1)
				if err != nil {
					t.Fatal(err)
				}
				if !ok {
					fresh.PointerAt(p.over, p.pressed)
					p, list = fresh, want
					return
				}
				if diff := unlike(rounded(list), rounded(want)); diff != "" {
					t.Fatalf("%s: %s differ from those of a fresh page", what, diff)
				}
				if !slices.Equal(pixels(t, list), pixels(t, want)) {
					t.Fatalf("%s: the pixels differ from those of a fresh page", what)
				}
				if len(p.Styles) != len(fresh.Styles) {
					t.Fatalf("%s: there are %d styles, want %d", what, len(p.Styles), len(fresh.Styles))
				}
			}
			// What is added is like a row that is there.
			like := func(text string) *html.Node {
				n := clone(marked(p, 1))
				for k := range n.Descendants() {
					if k.Type == html.TextNode {
						k.Data = text
						break
					}
				}
				return n
			}
			first, last := marked(p, 0), marked(p, 1)
			if n := marked(p, 5); n != nil {
				last = n
			}
			parent := first.Parent
			check("row at the end", Edit{Added: []Addition{{like("end"), last.Parent, last.NextSibling}}})
			check("row at the start", Edit{Added: []Addition{{like("start"), parent, first}}})
			check("two rows", Edit{Added: []Addition{{like("a"), parent, first}, {like("b"), parent, first}}})
			check("row replaced", Edit{Gone: []*html.Node{last}, Added: []Addition{{like("other"), parent, last.NextSibling}}})
			check("row changed", func() Edit {
				text := first.FirstChild
				for text.FirstChild != nil {
					text = text.FirstChild
				}
				if text.Type != html.TextNode {
					text = &html.Node{Type: html.TextNode, Data: "more"}
					return Edit{Added: []Addition{{text, first, nil}}}
				}
				return Edit{Gone: []*html.Node{text}, Added: []Addition{{&html.Node{Type: html.TextNode, Data: "other words"}, text.Parent, text.NextSibling}}}
			}())
			for i, n := range []int{2, 0, 3, 1, 4} {
				row := marked(p, n)
				if row == nil {
					continue
				}
				e := Edit{Gone: []*html.Node{row}}
				if left := labelled(p); left != nil {
					// Most lists say how long they are as well.
					text := left.FirstChild
					e.Gone = append(e.Gone, text)
					e.Added = append(e.Added, Addition{&html.Node{Type: html.TextNode, Data: fmt.Sprint(9 - i)}, left, text.NextSibling})
				}
				check(fmt.Sprintf("without row %d", n), e)
			}
			check("row between", Edit{Added: []Addition{{plainRow(), parent, parent.FirstChild.NextSibling}}})
			counted, kept := all, apart
			for _, class := range strings.Fields("red tall gone wide loose raised over clip round last bold out faded flex turned red") {
				for _, n := range []*html.Node{marked(p, 1), marked(p, 4), parent, p.Page.DOM.LastChild.LastChild} {
					if n == nil {
						continue
					}
					for _, on := range []string{"on", "off"} {
						check(class+" "+on+" for "+n.Data, Edit{Changed: []Change{toggled(n, class)}})
					}
				}
			}
			if slices.Contains(usual, name) && apart-kept < 20 {
				t.Errorf("kept the layout in %d of %d changes of a class", apart-kept, all-counted)
			}
			all, apart = counted, kept
			if row := marked(p, 1); row != nil {
				check("row changed and another added", Edit{Changed: []Change{toggled(row, "tall")}, Added: []Addition{{plainRow(), parent, parent.FirstChild}}})
				check("row back and another gone", Edit{Changed: []Change{toggled(row, "tall")}, Gone: []*html.Node{parent.FirstChild}})
			}
			if slices.Contains(usual, name) && apart < all-2 {
				t.Errorf("changed only what differs in %d of %d edits", apart, all)
			}
		})
	}
}

// rounded leaves out how the steps to a matrix were rounded, and what is marked
// on the nodes that a style generates, as each page has its own.
func rounded(list *paint.List) *paint.List {
	round := func(m *affine.Matrix) *affine.Matrix {
		if m == nil {
			return nil
		}
		near := *m
		for k := range near {
			near[k] = math.Round(near[k]*1e6) / 1e6
		}
		return &near
	}
	next := *list
	next.Commands, next.Hits = slices.Clone(list.Commands), slices.Clone(list.Hits)
	for i := range next.Commands {
		c := &next.Commands[i]
		c.Transform, c.Node = round(c.Transform), unmarked(c.Node)
	}
	for i := range next.Hits {
		h := &next.Hits[i]
		h.Node = unmarked(h.Node)
		if h.Shape = soften(h.Shape); h.Cuts != nil {
			h.Cuts = slices.Clone(h.Cuts)
			for k := range h.Cuts {
				h.Cuts[k] = soften(h.Cuts[k])
			}
		}
	}
	return &next
}

func unmarked(n *html.Node) *html.Node {
	for up := n; up != nil; up = up.Parent {
		if strings.HasPrefix(up.Data, "::") {
			return &html.Node{Type: n.Type, Data: up.Data + " " + n.Data, Parent: up.Parent}
		}
	}
	return n
}

func soften(s *paint.Shape) *paint.Shape {
	if s == nil {
		return nil
	}
	next := *s
	next.Lines = slices.Clone(s.Lines)
	for i, line := range next.Lines {
		next.Lines[i] = slices.Clone(line)
		for k, p := range line {
			next.Lines[i][k] = [2]float64{math.Round(p[0]*1e6) / 1e6, math.Round(p[1]*1e6) / 1e6}
		}
	}
	return &next
}

func clone(n *html.Node) *html.Node {
	c := &html.Node{Type: n.Type, DataAtom: n.DataAtom, Data: n.Data, Namespace: n.Namespace}
	for _, a := range n.Attr {
		if a.Key == "class" || a.Key == "href" || a.Key == "style" || n.Namespace != "" {
			c.Attr = append(c.Attr, a)
		}
	}
	for k := range n.ChildNodes() {
		c.AppendChild(clone(k))
	}
	return c
}

func plainRow() *html.Node {
	n := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div, Attr: []html.Attribute{{Key: "class", Val: "r"}}}
	n.AppendChild(&html.Node{Type: html.TextNode, Data: "between"})
	return n
}

func labelled(p *Prepared) *html.Node {
	for n := range p.Page.DOM.Descendants() {
		if id, _ := state.Attr(n, "id"); id == "n" {
			return n
		}
	}
	return nil
}

// toggled gives an element a class, or takes it away.
func toggled(n *html.Node, class string) Change {
	c := Change{Node: n}
	old, _ := state.Attr(n, "class")
	names := strings.Fields(old)
	if i := slices.Index(names, class); i >= 0 {
		names = slices.Delete(names, i, i+1)
	} else {
		names = append(names, class)
	}
	for _, a := range n.Attr {
		if a.Key != "class" && a.Key != state.HoverMark && a.Key != state.ActiveMark {
			c.Attr = append(c.Attr, a)
		}
	}
	c.Attr = append(c.Attr, html.Attribute{Key: "class", Val: strings.Join(names, " ")})
	return c
}

// marksOf returns what the renderer marked on an element.
func marksOf(n *html.Node) (out []html.Attribute) {
	for _, a := range n.Attr {
		if a.Key == state.HoverMark || a.Key == state.ActiveMark {
			out = append(out, a)
		}
	}
	return out
}

const changesCSS = `.red.red{background:#c00;color:#fff}.tall.tall{height:60px;padding:3px}.gone.gone{display:none}.wide.wide{width:70%;margin:7px 9px}` +
	`.loose.loose{float:left;width:90px}.raised.raised{position:relative;top:4px;z-index:2}.over.over{position:relative;z-index:-1}` +
	`.clip.clip{overflow:hidden;border-radius:9px;height:33px}.round.round{border-radius:14px}.last.last{order:3}.bold.bold{font-weight:700;font-size:20px}.out.out{position:absolute;right:9px;top:9px}` +
	`.faded.faded{opacity:.5}.flex.flex{display:flex;gap:9px}.turned.turned{transform:rotate(4deg)}.red.red b{color:#ff0}`

// TestEditKeepsPointer checks that an element that gets another class is still the
// one under the pointer.
func TestEditKeepsPointer(t *testing.T) {
	p, list := hoverPage(t, hoverRowsCSS, hoverRows(5))
	at := Pointer{Page: image.Pt(20, 20), Fixed: image.Pt(20, 20)}
	if _, err := p.Advance(1, p.Point(list, at), 400, 300, 1); err != nil {
		t.Fatal(err)
	}
	row := p.over
	for row.Parent.DataAtom != atom.Body {
		row = row.Parent
	}
	if _, ok, err := p.Edit(Edit{Changed: []Change{toggled(row, "x")}}); err != nil || !ok {
		t.Fatal("not edited in place", err)
	}
	if _, over := state.Attr(row, state.HoverMark); !over {
		t.Error("the pointer is no longer on the row")
	}
}
