package box

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/affine"
	pictures "github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/svg"
	"github.com/elsebrowser/else/internal/render/svg/pathdata"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/image/math/fixed"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// maxLetters limits the text of one drawing.
const maxLetters = 20000

// drawing places the text of an inline SVG, which its picture leaves out. The
// text goes over the shapes, whatever the order they are in.
type drawing struct {
	p     *painter
	at    spot
	root  *html.Node
	top   *html.Node // the document
	ids   state.ByID
	count int
	view  [2]float64
	uses  int // of texts by use elements
	// placed takes each character in place of painting it.
	// It is given how each is moved, or nothing if that is off the end of a path.
	placed func(l letters, x, y float64, m affine.Matrix)
	// trace takes the box around each element, before it is moved by a matrix.
	trace     func(n *html.Node, box outline, m affine.Matrix)
	measuring *html.Node // explicit geometry query forces layout through its ancestors
	bare      bool       // only measured, with no list to add to
	using     []*html.Node
	// extents keeps the boxes of the elements that transforms are measured from.
	extents map[*html.Node][2]outline
	solid   bool // text is only a shape to clip to, whatever its colour
	// lettered takes the text of a clipPath element, if it can have some.
	lettered *styles.Shape
}

// Character is where a character of the text of an SVG starts and ends.
type Character struct {
	Node       *html.Node // the element it is in
	X, Y, EndX float64
	Up, Down   int
}

// Characters places the text of an SVG text element that lays it out on its own.
func Characters(page Page, n *html.Node) []Character {
	faces := typography.Faces{}
	defer faces.Close()
	var out []Character
	d := drawing{p: &painter{page: &page, e: &engine{faces: faces}}, root: n.Parent, placed: func(l letters, x, y float64, _ affine.Matrix) {
		up, down := faces.Line(page.Styles[l.node].Style)
		out = append(out, Character{l.node, x, y, x + l.width, int(up), int(down)})
	}}
	d.text(n, affine.Translate(0, 0))
	return out
}

// letters is some text in one style: a letter if each has a place of its own.
type letters struct {
	node  *html.Node
	text  string
	width float64
	lift  unit // accumulated shift from enclosing text spans
	edge  string
	kern  float64 // between it and the one before
	// Where the text was moved to, or by, before this. An unset place is NaN.
	x, y, dx, dy float64
}

// drawing paints the text of an inline SVG whose picture is painted by cmd.
func (p *painter) drawing(b *Box, cmd paint.Command, at spot) {
	if b.Node.DataAtom != atom.Svg {
		return
	}
	src := cmd.ImageSource()
	if src.Empty() {
		return
	}
	if _, blank := b.Image.(pictures.Blank); blank {
		return
	}
	d := drawing{p: p, at: at, root: b.Node}
	size := cmd.Image.Bounds().Size()
	w, h := float64(size.X), float64(size.Y)
	sx := float64(cmd.Bounds.Dx()) / float64(src.Dx())
	sy := float64(cmd.Bounds.Dy()) / float64(src.Dy())
	if cmd.Exact != nil {
		// Its shapes are drawn at this size, not stretched from the picture.
		w, h = cmd.Exact[0], cmd.Exact[1]
		src, sx, sy = image.Rectangle{Max: cmd.Bounds.Size()}, 1, 1
	}
	view, ok := b.svgView(w, h)
	if !ok {
		return
	}
	picture := affine.Matrix{
		sx, 0, float64(cmd.Bounds.Min.X) - sx*float64(src.Min.X),
		0, sy, float64(cmd.Bounds.Min.Y) - sy*float64(src.Min.Y),
	}
	d.at.narrow(cmd.Bounds)
	d.view = [2]float64{float64(src.Dx()) / view[0], float64(src.Dy()) / view[4]}
	d.walk(b.Node, picture.Mul(view))
}

func (d *drawing) walk(n *html.Node, m affine.Matrix) {
	for k := range n.ChildNodes() {
		if k.Type != html.ElementNode || d.p.page.Styles[k].Display == styles.None {
			continue
		}
		switch k.Data {
		case "g", "a", "text", "use", "svg":
		default:
			continue
		}
		if own, ok := d.placement(k); !ok {
			continue
		} else {
			own, at := m.Mul(own), d.at
			d.clipText(k, own)
			switch k.Data {
			case "text":
				d.text(k, own)
			case "use":
				d.use(k, own)
			default:
				d.walk(k, own)
			}
			d.at = at
		}
	}
}

// clipText clips the text in an element that has a clip-path. The picture of
// the drawing has the shapes in it clipped already.
func (d *drawing) clipText(n *html.Node, m affine.Matrix) {
	if d.clipOf(n) == nil {
		return
	}
	text := n.Data == "text"
	for k := range n.Descendants() {
		text = text || k.Type == html.ElementNode && k.Data == "text"
	}
	if !text {
		return
	}
	depth := 0
	for s, lines := range d.clips(n, nowhere()) {
		box := nowhere()
		for _, line := range slices.Concat(lines.Lines, lines.Letters) {
			for i, p := range line {
				x, y := move(m, p)
				line[i] = [2]float64{x, y}
				box.add(x, y)
			}
		}
		var bounds image.Rectangle
		if !box.empty() {
			bounds = box.pixels()
		}
		if len(lines.Lines) == 1 && len(s.Text) == 0 && d.at.m == nil && upright(lines.Lines[0]) {
			d.at.narrow(bounds)
			continue
		}
		for _, line := range slices.Concat(lines.Lines, lines.Letters) {
			for i := range line {
				line[i][0] -= float64(bounds.Min.X)
				line[i][1] -= float64(bounds.Min.Y)
			}
		}
		if d.p.isolated == nil {
			d.p.isolated = map[*html.Node]bool{}
		}
		d.p.isolated[n] = true
		lines.Depth = depth
		depth++
		d.p.emit(d.at, paint.Command{Node: n, Bounds: bounds, Cut: lines, Letters: d.p.lettering(s, m, d.at)})
	}
}

// upright reports whether a line goes around a rectangle that isn't turned and
// is on whole pixels.
func upright(line [][2]float64) bool {
	if len(line) > 1 && line[0] == line[len(line)-1] {
		line = line[:len(line)-1]
	}
	if len(line) != 4 {
		return false
	}
	for i, p := range line {
		q := line[(i+1)%4]
		if across := i%2 == 0 == (line[0][1] == line[1][1]); across && p[1] != q[1] || !across && p[0] != q[0] {
			return false
		}
		if p[0] != math.Trunc(p[0]) || p[1] != math.Trunc(p[1]) {
			return false
		}
	}
	return true
}

// placement is how an element moves what is in it. One with no box does not.
func (d *drawing) placement(n *html.Node) (affine.Matrix, bool) {
	at := affine.Translate(0, 0)
	if d.p.page.Styles[n].Contents {
		return at, true
	}
	if n.Data == "svg" || n.Data == "use" {
		if n.Data == "svg" && attribute(n, "viewBox") != "" {
			return at, false
		}
		x, _ := d.length(n, "x")
		y, _ := d.length(n, "y")
		at = affine.Translate(x, y)
	}
	style := d.p.page.Styles[n]
	own := d.matrix(n, &style)
	return own.Mul(at), true
}

// use paints the text of what a use element refers to.
func (d *drawing) use(n *html.Node, m affine.Matrix) {
	const most = 100
	ref, ok := strings.CutPrefix(strings.TrimSpace(attribute(n, "href")), "#")
	to := d.byID(n, ref)
	if d.uses++; !ok || to == nil || d.uses > most || d.p.page.Styles[to].Display == styles.None {
		return
	}
	for k := n; k != nil; k = k.Parent {
		if k == to {
			return // it is inside what it refers to
		}
	}
	own, ok := d.placement(to)
	switch own = m.Mul(own); {
	case !ok:
	case to.Data == "text":
		d.text(to, own)
	case to.Data == "g" || to.Data == "a" || to.Data == "symbol" && attribute(to, "viewBox") == "":
		d.walk(to, own)
	}
}

func (d *drawing) byID(n *html.Node, id string) *html.Node {
	if d.top == nil {
		d.top = d.root
		for d.top.Parent != nil {
			d.top = d.top.Parent
		}
		d.ids = state.SVGByID(d.top, "")
	}
	target := d.ids.For(n, id, d.top)
	if d.p.page.skippedOutside(target, d.measuring) {
		return nil
	}
	return target
}

// unseen is whether a node is in the skipped contents of another.
func (p *Page) unseen(n *html.Node) bool {
	return p.skippedOutside(n, nil)
}

// Geometry queries can resolve references under the same skipped ancestor.
// Other hidden subtrees stay locked, including when painting.
func (p *Page) skippedOutside(n, measured *html.Node) bool {
	if n == nil {
		return false
	}
	for a := n.Parent; a != nil; a = a.Parent {
		if p.Styles[a].Skipped || p.Idle[a] {
			for up := measured; up != nil; up = up.Parent {
				if up == a {
					return false
				}
			}
			return true
		}
	}
	return false
}

// text paints a text element, a part at a time: each path that text runs along,
// and what is between them.
func (d *drawing) text(n *html.Node, m affine.Matrix) {
	x, y := 0., 0.
	var part []letters
	space := true // at the start, or after a space
	next := letters{x: math.NaN(), y: math.NaN()}
	flush := func(path *html.Node) {
		if len(part) > 0 {
			x, y = d.place(n, path, part, x, y, m)
		}
		part = nil
	}
	var walk func(n, path *html.Node, lift unit, edge string)
	walk = func(n, path *html.Node, lift unit, edge string) {
		c := d.p.page.Styles[n]
		switch c.BaselineShift {
		case "top", "center", "bottom":
			edge = c.BaselineShift
		default:
			lift += baselineRaise(&c, d.p.page.Styles[n.Parent].Size)
		}
		for _, a := range []struct {
			name string
			to   *float64
			add  bool
		}{{"x", &next.x, false}, {"y", &next.y, false}, {"dx", &next.dx, true}, {"dy", &next.dy, true}} {
			if v, ok := d.length(n, a.name); ok && !d.p.page.Styles[n].Contents {
				if a.add {
					v += *a.to
				}
				*a.to = v
			}
		}
		single := path != nil || d.placed != nil || d.stretched(n)
		for k := range n.ChildNodes() {
			switch {
			case k.Type == html.TextNode:
				text := &strings.Builder{}
				for _, ch := range typography.Visible(k.Data) {
					if blank := strings.ContainsRune(" \t\r\n", ch); blank && space {
						continue
					} else if space = blank; blank {
						ch = ' '
					}
					if d.count++; d.count > maxLetters {
						return
					}
					text.WriteRune(ch)
				}
				next.lift, next.edge = lift, edge
				part = d.measure(part, n, text.String(), single, &next)
			case k.Type != html.ElementNode || d.p.page.Styles[k].Display == styles.None:
			case k.Data == "textPath":
				flush(path)
				walk(k, k, lift, edge)
				flush(k)
			case k.Data == "tspan" || k.Data == "a":
				walk(k, path, lift, edge)
			}
		}
	}
	walk(n, nil, 0, "")
	flush(nil)
}

// measure adds some text to a part, whole or by the letter.
func (d *drawing) measure(part []letters, n *html.Node, text string, single bool, next *letters) []letters {
	style := d.p.page.Styles[n].Style
	face := d.p.e.faces.Face(style)
	var last rune
	add := func(text string, kern fixed.Int26_6) {
		l := *next
		next.x, next.y, next.dx, next.dy = math.NaN(), math.NaN(), 0, 0
		var w fixed.Int26_6
		l.text, w = d.p.e.faces.Measure(style, text)
		l.node, l.width, l.kern = n, float64(w)/64, float64(kern)/64
		part = append(part, l)
	}
	if !single {
		if text != "" {
			add(text, 0)
		}
		return part
	}
	for _, ch := range text {
		var kern fixed.Int26_6
		if last != 0 {
			kern = face.Kern(last, ch)
		}
		add(string(ch), kern)
		last = ch
	}
	return part
}

// place paints a part of a text element that starts at a point, and returns
// the point where it ends.
func (d *drawing) place(n, path *html.Node, part []letters, x, y float64, m affine.Matrix) (float64, float64) {
	if last := &part[len(part)-1]; strings.HasSuffix(last.text, " ") {
		// Space at the end only separates the text from what follows.
		_, w := d.p.e.faces.Measure(d.p.page.Styles[last.node].Style, " ")
		last.text = strings.TrimSuffix(last.text, " ")
		if last.width = max(0, last.width-float64(w)/64); last.text == "" {
			if part = part[:len(part)-1]; len(part) == 0 {
				return x, y
			}
		}
	}
	var line course
	if path != nil {
		line = d.course(path)
		x, y = 0, 0
		if v, ok := attributeLength(path, "startOffset", line.length()); ok {
			x = v
		}
	}
	extra := 0.
	if want, ok := d.textLength(n, path); ok && len(part) > 1 {
		total := 0.
		for _, l := range part {
			total += l.kern + l.width
		}
		extra = (want - total) / float64(len(part)-1)
	}
	for start := 0; start < len(part); {
		// The anchor holds the text up to the next that has a place.
		end, width := start+1, part[start].width+extra
		for ; end < len(part) && math.IsNaN(part[end].x) && math.IsNaN(part[end].y); end++ {
			width += part[end].kern + part[end].dx + part[end].width + extra
		}
		if !math.IsNaN(part[start].x) {
			x = part[start].x
		}
		width -= extra
		switch d.anchor(part[start].node) {
		case "middle":
			x -= width / 2
		case "end":
			x -= width
		}
		chunk := part[start:end]
		var bounds extent
		if slices.ContainsFunc(chunk, func(l letters) bool { return l.edge != "" }) {
			for _, l := range chunk {
				bounds = bounds.join(d.textExtent(l.node))
			}
		}
		for _, l := range chunk {
			if !math.IsNaN(l.y) {
				y = l.y
			}
			x += l.kern + l.dx
			y += l.dy
			// Keep the pen position for the next span independent of this shift.
			atY := y - pixels(l.lift)
			if l.edge != "" {
				atY -= pixels(bounds.anchorShift(d.textExtent(l.node), l.edge))
			}
			if d.placed != nil {
				at := affine.Translate(x, atY)
				if path != nil {
					on, _ := line.at(x + l.width/2)
					at = on.Mul(affine.Translate(-l.width/2, atY))
				}
				d.placed(l, x, atY, at)
			} else if path == nil {
				d.paint(l, m.Mul(affine.Translate(x, atY)))
			} else if on, ok := line.at(x + l.width/2); ok {
				d.paint(l, m.Mul(on).Mul(affine.Translate(-l.width/2, atY)))
			}
			x += l.width + extra
		}
		start = end
	}
	if path != nil {
		if on, ok := line.at(line.length()); ok {
			return on[2], on[5]
		}
	}
	return x, y
}

func (d *drawing) textExtent(n *html.Node) extent {
	up, down := d.p.e.faces.Line(d.p.page.Styles[n].Style)
	return extent{px(up), px(down)}
}

// paint draws letters from the origin of a matrix.
func (d *drawing) paint(l letters, m affine.Matrix) {
	c := d.p.page.Styles[l.node]
	if strings.TrimSpace(l.text) == "" || c.Invisible {
		return
	}
	colour := c.Colour
	switch fill := d.inherited(l.node, "fill"); {
	case d.solid:
		colour = color.RGBA{A: 255}
	case fill == "none":
		return
	case fill == "":
		colour.R, colour.G, colour.B, colour.A = 0, 0, 0, 255
	default:
		if v, ok := styles.Colour(fill); ok && !strings.EqualFold(fill, "currentcolor") {
			colour = v
		}
	}
	alpha := 1.
	if v, ok := plainLength(d.inherited(l.node, "fill-opacity")); ok {
		alpha = max(0, min(1, v))
	}
	if d.solid {
		alpha = 1
	}
	for n := l.node; !d.solid && n != nil && n != d.root; n = n.Parent {
		if v, ok := plainLength(attribute(n, "opacity")); ok && !d.p.page.Styles[n].Contents {
			alpha *= max(0, min(1, v))
		}
	}
	colour = svg.Fade(colour, alpha)
	// Draw at the size on the page, so that a matrix only has to turn letters.
	scale := math.Sqrt(math.Abs(m[0]*m[4] - m[1]*m[3]))
	style := c.Style
	if style.Size *= scale; !(style.Size > 0.1 && style.Size < 2000) {
		return
	}
	style.LetterSpacing *= scale
	style.WordSpacing *= scale
	for _, i := range []int{0, 1, 3, 4} {
		m[i] /= scale
	}
	m = m.Mul(affine.Translate(0, d.baseline(l.node, style)))
	at := d.at
	var origin image.Point
	var dot fixed.Point26_6
	if near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6 }; near(m[0], 1) && near(m[4], 1) && near(m[1], 0) && near(m[3], 0) {
		// Letters that stand upright need no matrix, which would blur them.
		dot = fixed.Point26_6{X: units(m[2]), Y: units(m[5])}
		origin = image.Pt(dot.X.Floor(), dot.Y.Floor())
	} else {
		if at.m != nil {
			m = at.m.Mul(m)
		}
		at.m = &m
	}
	up, down := d.p.e.faces.Line(style)
	bounds := image.Rect(0, -up, int(math.Ceil(l.width*scale))+1, down).Add(origin)
	cmd := paint.Command{Shadows: decoration.Shadows(c.TextShadows, c.Colour), Text: l.text, Style: d.p.font(style), Colour: colour, Node: l.node, Bounds: bounds, Dot: dot}
	if d.solid && !at.hidden {
		d.p.list.Commands = append(d.p.list.Commands, at.apply(cmd))
		return
	}
	d.p.emit(at, cmd)
}

// textLength is the length that a part is spaced out to.
func (d *drawing) textLength(n, path *html.Node) (float64, bool) {
	if path != nil {
		if v, ok := d.length(path, "textLength"); ok {
			return v, true
		}
	}
	return d.length(n, "textLength")
}

func (d *drawing) stretched(n *html.Node) bool {
	for ; n != nil && n != d.root; n = n.Parent {
		if _, ok := d.length(n, "textLength"); ok {
			return true
		}
	}
	return false
}

func (d *drawing) anchor(n *html.Node) string { return d.inherited(n, "text-anchor") }

// baseline returns how far below its place text is drawn, for the part of the
// letters that is to be there.
func (d *drawing) baseline(n *html.Node, s typography.Style) float64 {
	name := attribute(n, "alignment-baseline")
	if name == "" || name == "auto" || name == "baseline" {
		name = d.inherited(n, "dominant-baseline")
	}
	up, down := d.p.e.faces.Line(s)
	switch name {
	case "central":
		return float64(up-down) / 2
	case "middle":
		return d.p.e.faces.XHeight(s) / 2
	case "hanging":
		return float64(up) * .8
	case "mathematical":
		return float64(up) / 2
	case "text-before-edge", "before-edge":
		return float64(up)
	case "text-after-edge", "after-edge", "ideographic":
		return -float64(down)
	}
	return 0
}

// inherited returns the nearest value of a property of SVG, from the styles for
// the fill or else from the attributes.
func (d *drawing) inherited(n *html.Node, name string) string {
	for ; n != nil && n.Type == html.ElementNode; n = n.Parent {
		if c := d.p.page.Styles[n]; name == "fill" && c.SVGFill != "" {
			return c.SVGFill
		}
		if c := d.p.page.Styles[n]; name == "stroke" && c.SVGStroke != "" {
			return c.SVGStroke
		}
		if v := strings.TrimSpace(attribute(n, name)); v != "" && v != "inherit" {
			return v
		}
		if n == d.root {
			break
		}
	}
	return ""
}

// length reads a distance along or across the drawing. Only the first of a
// list of them is used.
func (d *drawing) length(n *html.Node, name string) (float64, bool) {
	v, _, _ := strings.Cut(strings.TrimSpace(strings.ReplaceAll(attribute(n, name), ",", " ")), " ")
	if em, ok := strings.CutSuffix(v, "em"); ok {
		x, err := value.Number(em)
		return x * d.p.page.Styles[n].Style.Size, err == nil && math.Abs(x) <= 1e6
	}
	return plainLength(v)
}

func plainLength(v string) (float64, bool) {
	x, unit, ok := value.Dimension(v)
	return x, ok && (unit == "" || unit == "px") && math.Abs(x) <= 1e6
}

func attribute(n *html.Node, name string) string {
	v, _ := state.Attr(n, name)
	return v
}

// attributeLength reads a length that can be a percentage of another.
func attributeLength(n *html.Node, name string, whole float64) (float64, bool) {
	v := strings.TrimSpace(attribute(n, name))
	if part, ok := strings.CutSuffix(v, "%"); ok {
		x, ok := plainLength(part)
		return x * whole / 100, ok
	}
	return plainLength(v)
}

// course is a path that text runs along, as short straight lines, each with its
// distance from the start.
type course []step

type step struct{ x, y, dx, dy, start, length float64 }

func (d *drawing) course(n *html.Node) course {
	ref, ok := strings.CutPrefix(strings.TrimSpace(attribute(n, "href")), "#")
	path := d.byID(n, ref)
	if !ok || path == nil || path.Data != "path" {
		return nil
	}
	m, ok := svg.Matrix(attribute(path, "transform"))
	if !ok {
		return nil
	}
	var out course
	total := 0.
	for _, line := range pathdata.Trace(attribute(path, "d")) {
		for i := range line {
			p := line[i]
			line[i] = [2]float64{m[0]*p[0] + m[1]*p[1] + m[2], m[3]*p[0] + m[4]*p[1] + m[5]}
			if i == 0 {
				continue
			}
			from := line[i-1]
			dx, dy := line[i][0]-from[0], line[i][1]-from[1]
			if l := math.Hypot(dx, dy); l > 0 {
				out = append(out, step{from[0], from[1], dx / l, dy / l, total, l})
				total += l
			}
		}
	}
	return out
}

func (t course) length() float64 {
	if len(t) == 0 {
		return 0
	}
	last := t[len(t)-1]
	return last.start + last.length
}

// at returns the place and direction at a distance along the path, unless
// that is off either end.
func (t course) at(x float64) (affine.Matrix, bool) {
	if len(t) == 0 || !(x >= 0 && x <= t.length()) {
		return affine.Matrix{}, false
	}
	i, _ := slices.BinarySearchFunc(t, x, func(s step, x float64) int {
		switch {
		case s.start+s.length < x:
			return -1
		case s.start > x:
			return 1
		}
		return 0
	})
	i = min(i, len(t)-1)
	s := t[i]
	along := x - s.start
	x, y := s.x+s.dx*along, s.y+s.dy*along
	// The direction of a line is right in its middle. From there it turns
	// steadily to that of the next, as the curve does, unless there is a corner.
	part, near := along/s.length-0.5, []int{i + 1, i - 1}
	if part < 0 {
		slices.Reverse(near)
	}
	dx, dy := s.dx, s.dy
	for _, j := range near {
		if j < 0 || j >= len(t) {
			continue // the turn at an end of the path goes on from its other side
		}
		if o := t[j]; o.dx*dx+o.dy*dy > 0.95 && math.Hypot(o.x-s.x, o.y-s.y) < 1.01*max(o.length, s.length) {
			part *= float64(j - i)
			dx, dy = dx+(o.dx-dx)*part, dy+(o.dy-dy)*part
			l := math.Hypot(dx, dy)
			dx, dy = dx/l, dy/l
		}
		break
	}
	return affine.Matrix{dx, -dy, x, dy, dx, y}, true
}

// A viewBox already maps to the zoomed viewport. Without one, CSS zoom
// scales user units for text, hit testing and embedded HTML alike.
func (b *Box) svgView(w, h float64) (affine.Matrix, bool) {
	box := attribute(b.Node, "viewBox")
	if box == "" {
		if z := b.Style.Magnified(); z != 1 {
			return affine.Matrix{z, 0, 0, 0, z, 0}, true
		}
	}
	return svg.View(box, attribute(b.Node, "preserveAspectRatio"), w, h)
}
