package graphics

import (
	"context"
	"fmt"
	"html"
	"image"
	"image/draw"
	"slices"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/value"

	"github.com/elsebrowser/else/internal/css/style"
	markup "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/raster"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type pageRule struct {
	name, side, body string
	rank             int
	layer            int
	rootMargin       [4]style.Length
}

func pageRules(p *layout.Prepared) (rules []pageRule) {
	layers := map[string]int{}
	var rootMargin [4]style.Length
	var collect func(string, int)
	collect = func(src string, layer int) {
		for _, block := range parser.Blocks(src) {
			pre := strings.TrimSpace(block.Prelude)
			if strings.HasPrefix(pre, "@layer ") {
				names := strings.Split(pre[7:], ",")
				if block.Body != "" && len(names) != 1 {
					continue
				}
				for _, name := range names {
					name = strings.TrimSpace(name)
					if layers[name] == 0 {
						layers[name] = len(layers) + 1
					}
					if block.Body != "" {
						collect(block.Body, layers[name])
					}
				}
				continue
			}
			if len(pre) < 5 || !strings.EqualFold(pre[:5], "@page") {
				continue
			}
			for _, sel := range strings.Split(pre[5:], ",") {
				name, side, _ := strings.Cut(strings.TrimSpace(sel), ":")
				rule := pageRule{layer: layer, rootMargin: rootMargin, name: strings.TrimSpace(name), side: side, body: block.Body}
				if rule.name != "" {
					rule.rank = 4
				}
				if side == "first" {
					rule.rank += 2
				} else if side != "" {
					rule.rank++
				}
				rules = append(rules, rule)
			}
		}
	}
	for n := range p.Page.DOM.Descendants() {
		if n.DataAtom == atom.Html {
			rootMargin = p.Styles[n].Margin
		}
		var src string
		if n.DataAtom == atom.Style && n.FirstChild != nil {
			src = n.FirstChild.Data
		} else if sh := p.Sheets[n]; sh != nil && sh.Document != nil {
			src = string(sh.Body)
		}
		if !strings.Contains(src, "@") {
			continue
		}
		collect(src, 0)
	}
	slices.SortStableFunc(rules, func(a, b pageRule) int {
		if a.layer != b.layer {
			if a.layer == 0 {
				return 1
			}
			if b.layer == 0 {
				return -1
			}
			return a.layer - b.layer
		}
		return a.rank - b.rank
	})
	return
}

func paperSize(v string, def image.Point) image.Point {
	named := map[string]image.Point{"letter": {816, 1056}, "legal": {816, 1344}, "ledger": {1056, 1632}, "a5": {559, 794}, "a4": {794, 1123}, "a3": {1123, 1587}, "b4": {945, 1334}, "b5": {665, 945}, "jis-b5": {688, 971}, "jis-b4": {971, 1376}}
	size := def
	var orient string
	var lengths []int
	for _, part := range strings.Fields(strings.ToLower(v)) {
		if s, ok := named[part]; ok {
			size = s
			continue
		}
		switch part {
		case "portrait", "landscape":
			orient = part
		case "auto":
		default:
			l, ok := value.ParseLength(part, 16, 16, def.X)
			if !ok || l.DependsOnBase() || l.Pixels(0) <= 0 {
				return def
			}
			lengths = append(lengths, l.Pixels(0))
		}
	}
	if len(lengths) > 0 && len(lengths) <= 2 {
		return image.Pt(lengths[0], lengths[len(lengths)-1])
	}
	if orient == "portrait" && size.X > size.Y || orient == "landscape" && size.Y > size.X {
		size.X, size.Y = size.Y, size.X
	}
	return size
}

type sheetBox struct {
	writingMode           string
	inherited             string
	reset, increment, set string
	counters              style.PageCounters

	offset                 int
	bands                  []printBand
	total                  int
	size                   image.Point
	area, frame            image.Rectangle
	decoration, background string
	padding                image.Rectangle
	boxes                  map[string]string
}

func sheetFor(rules []pageRule, index int, name string, def image.Point, margin int, vertical, rl bool) (sheetBox, error) {
	s := sheetBox{size: def, boxes: map[string]string{}}
	var props strings.Builder
	fmt.Fprintf(&props, "margin:%dpx;", margin)
	if vertical {
		if rl {
			props.WriteString("writing-mode:vertical-rl;")
		} else {
			props.WriteString("writing-mode:vertical-lr;")
		}
	}
	for _, r := range rules {
		if r.name != "" && name != r.name {
			continue
		}
		right := (index%2 == 0) != rl
		if !(r.side == "" || r.side == "first" && index == 0 || r.side == "right" && right || r.side == "left" && !right) {
			continue
		}
		for _, block := range parser.NestedBlocks(r.body) {
			if block.Braces {
				s.boxes[strings.TrimSpace(block.Prelude)] += block.Body + ";"
				continue
			}
			for _, d := range parser.Declarations(block.Body) {
				if d.Name == "margin" && d.Value == "inherit" {
					for i, k := range []string{"top", "right", "bottom", "left"} {
						base := def.X
						if i%2 == 0 {
							base = def.Y
						}
						fmt.Fprintf(&props, "margin-%s:%dpx;", k, r.rootMargin[i].Pixels(base))
					}
				} else {
					props.WriteString(d.Name + ":" + d.Value + ";")
				}
			}
		}
	}
	var boxStyle strings.Builder

	for _, d := range parser.Declarations(props.String()) {
		if d.Name == "writing-mode" {
			s.writingMode = d.Value
		}
		if d.Name == "size" {

			s.size = paperSize(d.Value, def)
			continue
		}
		boxStyle.WriteString(d.Name + ":" + d.Value + ";")
		if strings.HasPrefix(d.Name, "font") || d.Name == "line-height" || d.Name == "white-space" || d.Name == "color" || d.Name == "quotes" {
			s.inherited += d.Name + ":" + d.Value + ";"
		}
		switch d.Name {
		case "counter-increment":
			s.increment = d.Value
		case "counter-reset":
			s.reset = d.Value
		case "counter-set":
			s.set = d.Value
		}
		if strings.HasPrefix(d.Name, "border") || strings.HasPrefix(d.Name, "outline") || d.Name == "color" {
			s.decoration += d.Name + ":" + d.Value + ";"
		} else if strings.HasPrefix(d.Name, "background") {
			s.background += d.Name + ":" + d.Value + ";"
		}
	}
	if s.size.X < 1 || s.size.Y < 1 || s.size.X > 16384 || s.size.Y > 16384 || s.size.X*s.size.Y > 32<<20 {
		return s, fmt.Errorf("invalid paper dimensions %v", s.size)
	}
	doc, err := markup.Parse([]byte(`<!doctype html><div style="` + html.EscapeString(boxStyle.String()) + `"></div>`))
	if err != nil {
		return s, err
	}
	styles, _ := style.ComputeViewport(doc.DOM, nil, s.size.X, s.size.Y, nil, nil)
	var c style.Computed
	for n, v := range styles {
		if n.DataAtom == atom.Div {
			c = v
		}
	}
	border := c.Borders.Widths()
	var m, pad [4]int
	for i := range m {
		base := s.size.X
		if i%2 == 0 {
			base = s.size.Y
		}
		m[i] = c.Margin[i].Pixels(base)
		pad[i] = c.Padding[i].Pixels(base) + border[i]
	}
	fit := func(start, end, total int, length style.Length) {
		if !length.Set || length.Auto {
			return
		}
		extra := total - length.Pixels(total) - pad[start] - pad[end] - m[start] - m[end]
		if c.Margin[start].Auto {
			if c.Margin[end].Auto {
				m[start] += extra / 2
				m[end] += extra - extra/2
			} else {
				m[start] += extra
			}
		} else {
			m[end] += extra
		}
	}
	// With no auto margin, a specified page area and its margins
	// determine the sheet. Resolve percentages against the requested size.
	if !c.Margin[1].Auto && !c.Margin[3].Auto && c.Width.Set && !c.Width.Auto {
		s.size.X = c.Width.Pixels(s.size.X) + pad[1] + pad[3] + m[1] + m[3]
	} else {
		fit(3, 1, s.size.X, c.Width)
	}
	if !c.Margin[0].Auto && !c.Margin[2].Auto && c.Height.Set && !c.Height.Auto {
		s.size.Y = c.Height.Pixels(s.size.Y) + pad[0] + pad[2] + m[0] + m[2]
	} else {
		fit(0, 2, s.size.Y, c.Height)
	}
	if s.size.X <= 0 || s.size.Y <= 0 || s.size.X > 16384 || s.size.Y > 16384 || s.size.X*s.size.Y > 32<<20 {
		return s, fmt.Errorf("invalid paper dimensions %v", s.size)
	}
	s.frame = image.Rectangle{Min: image.Pt(m[3], m[0]), Max: s.size.Sub(image.Pt(m[1], m[2]))}
	s.padding = image.Rectangle{Min: s.frame.Min.Add(image.Pt(border[3], border[0])), Max: s.frame.Max.Sub(image.Pt(border[1], border[2]))}
	s.area = image.Rectangle{Min: s.frame.Min.Add(image.Pt(pad[3], pad[0])), Max: s.frame.Max.Sub(image.Pt(pad[1], pad[2]))}
	if s.area.Empty() || s.area.Dx() > 16384 || s.area.Dy() > 16384 {
		return s, fmt.Errorf("invalid page area %v", s.area)
	}
	return s, nil
}

type printBand struct{ source, height int }

// Slice the original layout so rowspans and percentages retain their
// unfragmented geometry. Repaint header and footer groups at each break.
type printTable struct {
	bounds, header, footer image.Rectangle
	keep                   []image.Rectangle
}

func (t printTable) split(offset, height int) ([]printBand, int) {
	var bands []printBand
	if offset >= t.bounds.Max.Y || offset+height <= t.bounds.Min.Y {
		return nil, offset + height
	}
	if offset > t.bounds.Min.Y && t.header.Dy() > 0 && offset >= t.header.Max.Y && t.header.Dy() < height {
		bands = append(bands, printBand{t.header.Min.Y, t.header.Dy()})
		height -= t.header.Dy()
	}
	end := offset + height
	if end >= t.bounds.Max.Y {
		return append(bands, printBand{offset, height}), end
	}
	footer := t.footer.Dy()
	if footer >= height || offset >= t.footer.Min.Y {
		footer = 0
	}
	end -= footer
	for _, row := range t.keep {
		if row.Min.Y > offset && row.Min.Y < end && row.Max.Y > end && row.Dy() <= height-footer {
			end = row.Min.Y
			break
		}
	}
	bands = append(bands, printBand{offset, end - offset})
	if footer > 0 {
		bands = append(bands, printBand{t.footer.Min.Y, footer})
	}
	return bands, end
}

func (s sheetBox) paint(ctx context.Context, loader Loader, p *layout.Prepared) (*image.RGBA, error) {
	sheet := image.NewRGBA(image.Rectangle{Max: s.size})
	draw.Draw(sheet, sheet.Bounds(), image.White, image.Point{}, draw.Src)
	// The document is a stacking context at level zero, between
	// negative margin boxes and the regular clockwise sequence.
	content := image.NewRGBA(sheet.Bounds())
	list, err := p.LayoutViewport(s.area.Dx(), s.area.Dy(), 1)
	if err != nil {
		return nil, err
	}
	bands := s.bands
	if len(bands) == 0 {
		bands = []printBand{{s.offset, s.area.Dy()}}
	}
	y := s.area.Min.Y
	for _, band := range bands {
		region := image.Rect(0, band.source, s.area.Dx(), band.source+band.height)
		if len(list.Commands) > 0 {
			list.Bounds = list.Bounds.Union(region)
			list.Commands[0].Colour = list.CanvasColor
			list.Commands[0].Bounds = region
		}
		canvas, err := raster.Paint(list, region, 1)
		if err != nil {
			return nil, err
		}
		draw.Draw(content, image.Rect(s.area.Min.X, y, s.area.Max.X, y+band.height), canvas.Image, image.Point{}, draw.Over)
		y += band.height
	}
	if list.CanvasColor.A > 0 {
		for _, r := range []image.Rectangle{
			image.Rect(s.padding.Min.X, s.padding.Min.Y, s.padding.Max.X, s.area.Min.Y),
			image.Rect(s.padding.Min.X, s.area.Max.Y, s.padding.Max.X, s.padding.Max.Y),
			image.Rect(s.padding.Min.X, s.area.Min.Y, s.area.Min.X, s.area.Max.Y),
			image.Rect(s.area.Max.X, s.area.Min.Y, s.padding.Max.X, s.area.Max.Y)} {
			draw.Draw(content, r, image.NewUniform(list.CanvasColor), image.Point{}, draw.Over)
		}
	}

	if list.Fixed != nil {
		front, err := raster.Paint(list.Fixed, list.Fixed.Bounds, 1)
		if err != nil {
			return nil, err
		}
		draw.Draw(content, s.area, front.Image, front.Image.Bounds().Min, draw.Over)
	}

	if s.decoration != "" || s.background != "" || len(s.boxes) > 0 {
		var buf strings.Builder
		fmt.Fprintf(&buf, `<!doctype html><body style="margin:0;%s">`, html.EscapeString(s.background))
		fmt.Fprintf(&buf, `<div style="position:absolute;box-sizing:border-box;left:%dpx;top:%dpx;width:%dpx;height:%dpx;%s"></div>`, s.frame.Min.X, s.frame.Min.Y, s.frame.Dx(), s.frame.Dy(), html.EscapeString(s.decoration))
		if len(s.boxes) > 0 {
			fmt.Fprintf(&buf, `<img style="position:absolute;left:0;top:0;width:%dpx;height:%dpx">`, s.size.X, s.size.Y)
		}
		s.marginBoxes(&buf)
		doc, err := markup.ParseAt([]byte(buf.String()), p.Page.BaseURL)
		if err != nil {
			return nil, err
		}
		frame := &layout.Prepared{Page: &doc, Fonts: p.Fonts}
		if loader != nil && (strings.Contains(buf.String(), "url(") || len(s.boxes) > 0) {
			for n, sh := range p.Sheets {
				if n == nil || n.DataAtom != atom.Link || sh == nil || sh.Document == nil {
					continue
				}
				for _, block := range parser.Blocks(string(sh.Body)) {
					if strings.EqualFold(strings.TrimSpace(block.Prelude), "@font-face") {
						// Use the same linked fonts in generated content.
						link := xhtml.Node{Type: xhtml.ElementNode, Data: "link", DataAtom: atom.Link, Attr: slices.Clone(n.Attr)}
						for k := range doc.DOM.Descendants() {
							if k.DataAtom == atom.Head {
								k.AppendChild(&link)
								break
							}
						}
						break
					}
				}
			}
			frame, _, err = PrepareRemote(ctx, loader, &doc, Display{TrustedFontsOnly: p.TrustedFontsOnly, Width: s.size.X, Height: s.size.Y, Density: 1}, nil)
			if err != nil {
				return nil, err
			}
		}
		if len(s.boxes) > 0 {
			if frame.Images == nil {
				frame.Images = map[*xhtml.Node]image.Image{}
			}
			for n := range doc.DOM.Descendants() {
				if n.DataAtom == atom.Img {
					frame.Images[n] = content
					break
				}
			}
			if err := s.sizeMargins(frame); err != nil {
				return nil, err
			}
		}
		commands, err := frame.LayoutViewport(s.size.X, s.size.Y, 1)
		if err != nil {
			return nil, err
		}
		commands.Bounds = commands.Bounds.Union(sheet.Bounds())
		commands.Commands[0].Bounds = sheet.Bounds()
		canvas, err := raster.Paint(commands, sheet.Bounds(), 1)
		if err != nil {
			return nil, err
		}
		draw.Draw(sheet, sheet.Bounds(), canvas.Image, image.Point{}, draw.Over)
	}
	if len(s.boxes) == 0 {
		draw.Draw(sheet, sheet.Bounds(), content, image.Point{}, draw.Over)
	}
	return sheet, nil
}

// PrintSnapshot lays successive paper sheets out at CSS pixel resolution.
// Each sheet gets its own containing block. The first establishes viewport units.
func PrintSnapshot(ctx context.Context, loader Loader, p *layout.Prepared, def image.Point, margin int, pages string) (*image.RGBA, error) {
	p.EnsureViewport(def.X, def.Y)
	rules := pageRules(p)
	var children []*xhtml.Node
	text := map[*xhtml.Node]string{}
	defer func() {
		for n, data := range text {
			n.Data = data
		}
	}()
	var body *xhtml.Node
	var vertical, rl bool
	counters := style.PageCounters{}
	for n := range p.Page.DOM.Descendants() {
		if n.DataAtom == atom.Html {
			counters = p.Styles[n].PageCounters()
			vertical, rl = p.Styles[n].Sideways, p.Styles[n].VerticalRL
		}
		if n.DataAtom == atom.Body {
			body = n
			for k := range n.ChildNodes() {
				if k.Type == xhtml.TextNode && strings.TrimSpace(k.Data) != "" {
					children = append(children, k)
					text[k] = k.Data
				}
				if k.Type == xhtml.ElementNode && p.Styles[k].Display != style.None {
					children = append(children, k)
				}
			}
			break
		}
	}
	// A top inset relative to the initial containing block is independent
	// of forced page breaks earlier in DOM order.
	initial := func(n *xhtml.Node) bool {
		c := p.Styles[n]
		_, set := c.Top.Used(0)
		return c.Position == "absolute" && set && (p.Styles[body].Position == "" || p.Styles[body].Position == "static")
	}
	type fragment struct {
		paper       sheetBox
		first, last int
		breaks      map[*xhtml.Node][4]style.Length
	}
	var plan []fragment

	var sheets []*image.RGBA
	var bounds image.Point
	selectPage, _ := strconv.Atoi(strings.TrimSpace(pages))
	// Viewport units resolve against the first page area, including
	// when a later named page has a different width or height.
	var viewport image.Point
	prepare := func(start int, paper sheetBox) (*layout.Prepared, func(*xhtml.Node)) {
		for n, data := range text {
			n.Data = data
		}
		part := *p
		w, h := paper.area.Dx(), paper.area.Dy()
		if viewport.X == 0 {
			viewport = image.Pt(w, h)
		}
		part.ViewportHeight = viewport.Y
		part.Styles = nil
		part.EnsureStyles(viewport.X)
		part.Width, part.ViewportHeight = w, h
		if !vertical {
			for n, c := range part.Styles {
				if c.FillAuto && (c.ColumnCount > 0 || c.ColumnWidth.Set) && !c.ColumnHeight.Set {
					c.PageHeight = h
					part.Styles[n] = c
				}
			}
		}

		if start > 0 && body != nil {
			c := part.Styles[body]
			c.Margin[0] = style.Length{}
			part.Styles[body] = c
		}
		hide := func(n *xhtml.Node) {
			if part.Styles[n].Position == "fixed" {
				return
			}
			if n.Type == xhtml.TextNode {
				n.Data = ""
				return
			}
			c := part.Styles[n]
			c.Display = style.None
			part.Styles[n] = c
		}
		for _, n := range children[:start] {
			hide(n)
		}
		return &part, hide
	}
	var plannedPixels int
	for start := 0; len(plan) == 0 || start < len(children); {
		index := len(plan)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := ""
		if start < len(children) {
			name = p.Styles[children[start]].PageName
		}
		paper, err := sheetFor(rules, index, name, def, margin, vertical, rl)
		if err != nil {
			return nil, err
		}
		part, _ := prepare(start, paper)
		w, h := paper.area.Dx(), paper.area.Dy()
		end := len(children)
		extent := 0
		var tables []printTable
		var spanners []image.Rectangle
		var breaks map[*xhtml.Node][4]style.Length
		if start < len(children) {
			g, err := part.Measure(w, h)
			if err != nil {
				return nil, err
			}
			// Absolute descendants can overlap several sheets of normal flow.
			// Preserve their common coordinate system across automatic breaks.
			positioned := false
			for _, n := range children[start:] {
				if part.Styles[n].Position == "absolute" {
					positioned = true
					break
				}
			}
			for i := start + 1; i < len(children); i++ {
				n := children[i]
				prev, c := part.Styles[children[i-1]], part.Styles[n]
				box := g[n].Bounds
				full := !box.Empty() && box.Min.Y >= h || box.Max.Y > h && box.Dy() <= h && box.Min.Y > 0
				if vertical {
					full = !box.Empty() && (box.Min.X >= w || rl && box.Max.X <= 0)
				}
				if c.PageBefore || prev.PageAfter || c.PageName != name || full && !positioned && !c.Detached() {
					end = i
					break
				}
			}
			if !vertical {
				var spans []*xhtml.Node
				// Advance flow to the next sheet at a nested forced break.
				// Retain the surrounding box so its border and background are sliced.
				for _, root := range children[start:end] {
					for n := range root.Descendants() {
						if err := ctx.Err(); err != nil {
							return nil, err
						}
						c := part.Styles[n]
						if c.SpanAll && !c.Detached() {
							if parent := part.Styles[n.Parent]; parent.ColumnCount > 0 || parent.ColumnWidth.Set || parent.ColumnHeight.Set {
								spans = append(spans, n)
							}
						}
						if !c.PageBefore && !c.PageAfter {
							continue
						}
						box, ok := g[n]
						if !ok {
							continue
						}
						side, y := 0, box.Bounds.Min.Y
						if !c.PageBefore {
							side, y = 2, box.Bounds.Max.Y
						}
						if y <= 0 || y%h == 0 {
							continue
						}
						if breaks == nil {
							breaks = make(map[*xhtml.Node][4]style.Length)
						}
						c.Margin[side] = style.Length{Set: true, Value: float64(box.Margin[side] + h - y%h)}
						part.Styles[n] = c
						breaks[n] = c.Margin
						g, err = part.Measure(w, h)
						if err != nil {
							return nil, err
						}
					}
				}
				// Measure spanners after any forced breaks have moved them.
				for _, n := range spans {
					spanners = append(spanners, g[n].Bounds)
				}
				for _, n := range children[start:end] {
					if (part.Styles[n].Table || n.DataAtom == atom.Table && !part.Styles[n].DisplaySet) && g[n].Bounds.Max.Y > h {
						t := printTable{bounds: g[n].Bounds}
						for group := range n.ChildNodes() {
							c := part.Styles[group]
							if c.TablePart == "header" || !c.DisplaySet && group.DataAtom == atom.Thead {
								t.header = g[group].Bounds
							}
							if c.TablePart == "footer" || !c.DisplaySet && group.DataAtom == atom.Tfoot {
								t.footer = g[group].Bounds
							}
							for row := range group.ChildNodes() {
								if part.Styles[row].AvoidPage {
									t.keep = append(t.keep, g[row].Bounds)
								}
							}
						}
						tables = append(tables, t)
					}
					if start > 0 && initial(n) {
						continue
					}
					if box := g[n].Bounds; box.Dy() > 0 && part.Styles[n].Position != "fixed" {
						extent = max(extent, box.Max.Y)
					}
					if positioned {
						for k := range n.Descendants() {
							if part.Styles[k].Position == "absolute" {
								extent = max(extent, g[k].Bounds.Max.Y)
							}
						}
					}
				}
			}
		}
		for offset := 0; ; {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			plannedPixels += paper.size.X * paper.size.Y
			if plannedPixels > 32<<20 {
				return nil, fmt.Errorf("printed document exceeds 32 megapixels")
			}
			paper.offset = offset
			next := offset + paper.area.Dy()
			for _, t := range tables {
				if t.bounds.Min.Y < next && t.bounds.Max.Y > offset {
					paper.bands, next = t.split(offset, paper.area.Dy())
					break
				}
			}
			// Break before a spanner that fits intact on a fresh sheet.
			// End the painted band here so the column background ends too.
			if len(paper.bands) == 0 {
				for _, span := range spanners {
					if span.Min.Y > offset && span.Min.Y < next && span.Max.Y > next && span.Dy() <= paper.area.Dy() {
						next = span.Min.Y
						paper.bands = []printBand{{offset, next - offset}}
						break
					}
				}
			}
			paper.counters = counters.Apply(paper.reset, paper.increment, paper.set, true)
			plan = append(plan, fragment{paper, start, end, breaks})
			offset = next
			if offset >= extent {
				break
			}
			paper, err = sheetFor(rules, len(plan), name, def, margin, vertical, rl)
			if err != nil {
				return nil, err
			}
		}
		start = end
	}
	for index, f := range plan {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		paper := f.paper
		paper.total = len(plan)
		part, hide := prepare(f.first, paper)
		for n, m := range f.breaks {
			c := part.Styles[n]
			c.Margin = m
			part.Styles[n] = c
		}
		for i, n := range children {
			if initial(n) {
				if f.first != 0 {
					hide(n)
				}
				continue
			}
			if i >= f.last {
				hide(n)
			}
		}
		if selectPage > 0 && index+1 != selectPage {
			continue
		}
		bounds.X = max(bounds.X, paper.size.X)
		bounds.Y += paper.size.Y
		if bounds.Y > 32<<20/bounds.X {
			return nil, fmt.Errorf("printed document exceeds 32 megapixels")
		}
		img, err := paper.paint(ctx, loader, part)
		if err != nil {
			return nil, err
		}
		sheets = append(sheets, img)
	}
	if len(sheets) == 0 {
		return nil, fmt.Errorf("requested print page is missing")
	}
	if len(sheets) == 1 {
		return sheets[0], nil
	}
	out := image.NewRGBA(image.Rectangle{Max: bounds})
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	y := 0
	for _, sheet := range sheets {
		draw.Draw(out, sheet.Bounds().Add(image.Pt(0, y)), sheet, image.Point{}, draw.Src)
		y += sheet.Bounds().Dy()
	}
	return out, nil
}
