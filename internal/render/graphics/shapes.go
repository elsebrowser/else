package graphics

import (
	"bytes"
	"image"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/render/box"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/raster"
	"github.com/elsebrowser/else/internal/render/svg"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// maxShared limits the shapes that one inline SVG takes from elsewhere.
const maxShared = 64

// svgNodes keeps drawing order, since drawings share a pixel budget.
// Index only longer lists, as most shapes have few users.
type svgNodes struct {
	nodes []*html.Node
	seen  map[*html.Node]bool
}

func (l *svgNodes) add(n *html.Node) {
	if l.seen == nil && len(l.nodes) == 8 {
		l.seen = make(map[*html.Node]bool, len(l.nodes)+1)
		for _, old := range l.nodes {
			l.seen[old] = true
		}
	}
	if l.seen != nil {
		if l.seen[n] {
			return
		}
		l.seen[n] = true
	} else if slices.Contains(l.nodes, n) {
		return
	}
	l.nodes = append(l.nodes, n)
}

// inlineShapes draws the SVGs in a page. They can show shapes that are in other
// SVGs of the page, or in files from the same site.
type inlineShapes struct {
	ready     bool
	deferred  svgNodes
	page      *layout.Prepared
	remaining *int
	own       map[string]*html.Node            // the shapes of the page by id
	files     map[string]map[string]*html.Node // the same for each file, by URL
	waiting   map[string]*svgNodes             // the SVGs that use a file
	urls      []*url.URL                       // the files to load
	pictures  map[shapePicture]image.Image     // what image elements show, or nil while it is not known
	shows     map[shapePicture]*svgNodes       // the SVGs that show each
	asked     []shapePicture                   // the pictures to load
	drawn     map[*html.Node]*drawing
	users     map[*html.Node]*svgNodes // the SVGs that show a shape from elsewhere
}

// shapePicture is what an image element in an SVG asks for.
type shapePicture struct {
	url              string
	unturned, shared bool
}

func (s *inlineShapes) pictureOf(n *html.Node) (shapePicture, bool) {
	if n.Data != "image" || n.Namespace != "svg" {
		return shapePicture{}, false
	}
	href, _ := state.Attr(n, "href")
	if href = strings.TrimSpace(href); href == "" || href[0] == '#' || strings.HasPrefix(href, "data:") {
		return shapePicture{}, false
	}
	u := s.page.Page.Upgrade.Resolve(s.page.Page.BaseURL, href)
	if u == nil {
		return shapePicture{}, false
	}
	_, shared := state.Attr(n, "crossorigin")
	return shapePicture{u.String(), s.page.Styles[n].Unturned, shared}, true
}

// ask adds the picture of an image element to those to load.
func (s *inlineShapes) ask(picture shapePicture, n *html.Node) {
	if s.shows[picture] == nil {
		s.shows[picture] = &svgNodes{}
		s.asked = append(s.asked, picture)
	}
	s.shows[picture].add(n)
}

// drawing is what the picture of an SVG was made from.
type drawing struct {
	nodes  []*html.Node // the shapes in it, and those from elsewhere
	paints []svg.ElementPaint
	width  style.Length
	zoom   float64
	text   style.Inherited
	pixels int // taken from what the page has left
}

func shapesByID(root *html.Node) map[string]*html.Node {
	ids := map[string]*html.Node{}
	for n := range root.Descendants() {
		if n.Type != html.ElementNode || n.Namespace != "svg" {
			continue
		}
		if id, _ := state.Attr(n, "id"); id != "" && ids[id] == nil {
			ids[id] = n
		}
	}
	return ids
}

// accessible excludes resources inside skipped content, even when layout
// was forced to answer a script measurement.
func (s *inlineShapes) accessible(target *html.Node) *html.Node {
	for a := target; a != nil; a = a.Parent {
		if a != target && s.page.Styles[a].Skipped {
			return nil
		}
	}
	return target
}

func (s *inlineShapes) paint(n *html.Node) svg.ElementPaint {
	c := s.page.Styles[n]
	if ref := c.Route.Reference(s.page.Page.URL); ref != "" {
		if s.own == nil {
			s.own = shapesByID(s.page.Page.DOM)
		}
		c.Route = svg.ResolveMotion(c.Route, s.accessible(s.own[ref]), [2]float64{})
	}
	e := svg.ElementPaint{Fade: c.Fade, Blend: c.Blend, Isolate: c.Isolate, Mask: c.Mask, Clip: c.ClipPath, Fill: c.SVGFill, Stroke: c.SVGStroke, Line: c.SVGLine, Hidden: c.Invisible || c.Display == style.None, Unboxed: c.Contents, Placing: svg.PlacingOf(&c)}
	// What a use element shows takes its colour from there, unless it has one of
	// its own. A pattern is painted as it is where it is defined.
	if n.Data == "pattern" || n.Parent != nil && c.Colour != s.page.Styles[n.Parent].Colour {
		e.Colour = &c.Colour
	}
	if len(c.Filters) == 1 {
		e.Shadow = c.Filters[0].Shadow
	}
	if c.Backdrop != nil && len(c.Backdrop.Filters) == 1 && c.Backdrop.Filters[0].Shadow == nil {
		e.BackdropBlur = c.Backdrop.Filters[0].Blur
	}
	if picture, ok := s.pictureOf(n); ok {
		e.Picture = s.pictures[picture]
	}
	// Groups and images have no path of their own to measure.
	if c.TransformBox != "" && c.TransformBox != "view-box" && (c.Route != nil || c.Transform != nil || c.Origin != nil) {
		if bounds, ok := box.Reference(box.Page{Root: s.page.Page.DOM, URL: s.page.Page.URL, Styles: s.page.Styles}, n, c.TransformBox); ok {
			e.Placing.Area = &bounds
		}
	}
	if e.Clip == nil {
		if raw, _ := state.Attr(n, "clip-path"); strings.Contains(raw, "url(") {
			if clip := style.ClipAttribute(raw); clip != nil && clip.File.Src != "" {
				e.Clip = clip
			}
		}
	}
	if n.Data == "rect" {
		if !c.Width.Auto {
			e.Width = c.Width.CSS()
		}
		if !c.Height.Auto {
			e.Height = c.Height.CSS()
		}
	}
	return e
}

// file returns the address of another file that a use element refers to. As in
// other browsers, it has to be from the same site.
func (s *inlineShapes) file(href string) *url.URL {
	if href == "" || href[0] == '#' || !strings.Contains(href, "#") {
		return nil
	}
	u := s.page.Page.Upgrade.Resolve(s.page.Page.BaseURL, href)
	if u == nil || !weburl.SameOrigin(u, s.page.Page.URL) {
		return nil
	}
	plain := *u
	plain.Fragment, plain.RawFragment = "", ""
	return &plain
}

// embedded reads the shapes in a data URL, if it is one.
func (s *inlineShapes) embedded(address string) (map[string]*html.Node, bool) {
	if !strings.HasPrefix(address, "data:") {
		return nil, false
	}
	if ids, ok := s.files[address]; ok {
		return ids, true
	}
	u, err := url.Parse(address)
	if err != nil {
		return nil, true
	}
	doc := content.InlineImage(u)
	if doc == nil {
		return nil, true
	}
	if root, err := html.Parse(bytes.NewReader(doc.Body)); err == nil {
		s.files[address] = shapesByID(root)
	}
	return s.files[address], true
}

// add reads a file of shapes.
func (s *inlineShapes) add(u *url.URL, body []byte) bool {
	root, err := html.Parse(bytes.NewReader(body))
	if err == nil {
		s.files[u.String()] = shapesByID(root)
	}
	return err == nil
}

// styleOf is the style of a drawing, with the zoom that layout gives it.
func (s *inlineShapes) styleOf(n *html.Node) style.Computed {
	c := s.page.Styles[n]
	if c.Zoom != 0 {
		c.Zoom = s.page.Styles.Magnified(n)
	}
	return c
}

// draw makes the picture of an SVG, or an empty one if it can't be drawn. The
// one it had before gives back its pixels.
func (s *inlineShapes) draw(n *html.Node) {
	if was := s.drawn[n]; was != nil {
		*s.remaining += was.pixels
	}
	before := *s.remaining
	c := s.styleOf(n)
	d := &drawing{nodes: []*html.Node{n}, width: c.Width, zoom: c.Zoom, text: c.Inherited}
	s.picture(n, c, d)
	d.pixels = before - *s.remaining
	s.drawn[n] = d
}

func (s *inlineShapes) picture(n *html.Node, c style.Computed, d *drawing) {
	var data svgBuffer
	elements := []svg.ElementPaint{s.paint(n)}
	elements[0].Clip = nil // it has a box on the page, which is clipped
	defer func() { d.paints = elements }()
	if html.Render(&data, n) != nil {
		// One that is too long to draw still takes up its space.
		data = svgBuffer{}
		html.Render(&data, shallow(n, n.Attr))
		s.page.Images[n] = svg.DecodeStyled(unmarked(data.data.Bytes()), s.remaining, content.MaxImagePixels, c, elements)
		return
	}
	for child := range n.Descendants() {
		if child.Type == html.ElementNode {
			elements = append(elements, s.paint(child))
			d.nodes = append(d.nodes, child)
			if picture, ok := s.pictureOf(child); ok {
				s.ask(picture, n)
			}
		}
	}
	var refs, files []string
	wait := false
	for i := 1; i < len(elements); i++ {
		if c := elements[i].Clip; c != nil && c.File.Src != "" {
			files = append(files, c.File.Src)
		} else if c != nil && c.Ref != "" {
			refs = append(refs, c.Ref)
		}
		m := elements[i].Mask
		if m == nil {
			continue
		}
		images := decoration.Images{}
		for _, im := range m.Images {
			if id, ok := strings.CutPrefix(im.Src, "#"); ok {
				refs = append(refs, id)
			} else if im.Src != "" {
				images[im.ImageSource] = s.page.Backgrounds[im.ImageSource]
				wait = true
			}
		}
		// A failed single image leaves an SVG shape unmasked. In a list
		// the failed layer still participates as transparent black.
		if len(m.Images) > 1 || len(m.Images) == 1 && (images[m.Images[0].ImageSource] != nil || m.Images[0].Gradient != nil && len(m.Sizes) > 0 && m.Sizes[0] != style.LayerSize{}) {
			elements[i].PaintMask = maskPainter(m, images)
		}
	}
	body := data.data.Bytes()
	if shared, nodes := s.shared(n, body, refs, files); len(shared) > 0 {
		end := bytes.LastIndex(body, []byte("</"))
		body = append(append(body[:end:end], shared...), "</svg>"...)
		for _, n := range nodes {
			var e svg.ElementPaint
			if n != nil {
				e = s.paint(n)
			}
			elements = append(elements, e)
		}
		d.nodes = append(d.nodes, nodes...)
	}
	// Discover shared SVG files before the resource plan runs, but draw
	// image masks only after the plan has decoded the CSS images.
	if wait && !s.ready {
		s.deferred.add(n)
		return
	}
	s.page.Images[n] = svg.DecodeStyled(unmarked(body), s.remaining, content.MaxImagePixels, c, elements)
}

// moved is whether an SVG would be drawn otherwise than it is.
func (s *inlineShapes) moved(n *html.Node) bool {
	d := s.drawn[n]
	if d == nil {
		return true
	}
	c := s.styleOf(n)
	if c.Width != d.width || c.Zoom != d.zoom || !reflect.DeepEqual(&c.Inherited, &d.text) {
		return true
	}
	for i, n := range d.nodes {
		if n == nil {
			continue
		}
		was := d.paints[i]
		was.PaintMask = nil // It is made from the mask.
		now := s.paint(n)
		if i == 0 {
			// The page applies the root transform, opacity and clip when it
			// composites the SVG. They don't change the drawing inside it.
			now.Placing, now.Fade, now.Clip = was.Placing, was.Fade, was.Clip
		}
		if !reflect.DeepEqual(was, now) {
			return true
		}
	}
	return false
}

// redraw draws again the SVGs that look different, given the styles that some
// elements had before. Without any, all of the page may have changed.
func (s *inlineShapes) redraw(old style.Map) {
	seen := map[*html.Node]bool{}
	again := func(n *html.Node) {
		if seen[n] {
			return
		}
		seen[n] = true
		if inlineSVG(s.page, n) && s.moved(n) {
			if v, ok := s.page.Images[n].(*svg.Scalable); ok {
				v.Release()
			}
			s.draw(n)
		}
	}
	within := func(n *html.Node) {
		for n := range n.Descendants() {
			if n.DataAtom == atom.Svg && n.Namespace == "svg" {
				again(n)
			}
		}
	}
	if old == nil {
		within(s.page.Page.DOM)
		return
	}
	for n, was := range old {
		if n.Namespace != "svg" {
			// What can't be seen has no styles, so nothing in it is among these.
			if c := s.page.Styles[n]; was.Invisible != c.Invisible || was.Display != c.Display {
				within(n)
			}
			continue
		}
		for ; n != nil && n.Namespace == "svg"; n = n.Parent {
			if users := s.users[n]; users != nil {
				for _, user := range users.nodes {
					again(user)
				}
			}
			if n.DataAtom == atom.Svg {
				again(n)
			}
		}
	}
}

var marks = regexp.MustCompile(` \x00[^=\s]*="[^"]*"`)

// unmarked leaves out the marks for focus and the like, which XML can't have.
func unmarked(svg []byte) []byte { return marks.ReplaceAll(svg, nil) }

// shared returns definitions of the shapes and colours that an SVG refers to
// but doesn't have, and their elements in order. That of the definitions is nil.
func (s *inlineShapes) shared(n *html.Node, body []byte, refs, files []string) ([]byte, []*html.Node) {
	if len(refs)+len(files) == 0 && !bytes.Contains(body, []byte("<use")) && !bytes.Contains(body, []byte("url(#")) {
		return nil, nil
	}
	if s.own == nil {
		s.own = shapesByID(s.page.Page.DOM)
	}
	within := shapesByID(n)
	done := map[string]bool{}
	var out svgBuffer
	out.Write([]byte("<defs>"))
	nodes := []*html.Node{nil}
	count := 0
	var include func(ids map[string]*html.Node, id, as string)
	colours := func(ids map[string]*html.Node, text []byte) {
		for _, part := range bytes.Split(text, []byte("url(#"))[1:] {
			if id, _, ok := bytes.Cut(part, []byte(")")); ok {
				include(ids, string(id), string(id))
			}
		}
	}
	include = func(ids map[string]*html.Node, id, as string) {
		target := ids[id]
		if target == nil || within[as] != nil || done[as] || count >= maxShared {
			return
		}
		done[as] = true
		if s.accessible(target) == nil {
			return
		}
		count++
		attr := []html.Attribute{{Key: "id", Val: as}}
		for _, a := range target.Attr {
			if a.Key != "id" {
				attr = append(attr, a)
			}
		}
		named := shallow(target, attr)
		named.FirstChild, named.LastChild = target.FirstChild, target.LastChild
		var shape svgBuffer
		if html.Render(&shape, named) != nil {
			return
		}
		if _, err := out.Write(shape.data.Bytes()); err != nil {
			return
		}
		if s.users[target] == nil {
			s.users[target] = &svgNodes{}
		}
		s.users[target].add(n)
		nodes = append(nodes, target)
		for child := range target.Descendants() {
			if child.Type == html.ElementNode {
				nodes = append(nodes, child)
			}
		}
		colours(ids, shape.data.Bytes())
	}
	for use := range n.Descendants() {
		if use.Type != html.ElementNode || use.Data != "use" {
			continue
		}
		href, _ := state.Attr(use, "href")
		if id, ok := strings.CutPrefix(href, "#"); ok {
			include(s.own, id, id)
		} else if u := s.file(href); u != nil {
			_, id, _ := strings.Cut(href, "#")
			if ids, loaded := s.lookupFile(u, n); loaded {
				include(ids, id, href)
			}
		}
	}
	for _, id := range refs {
		include(s.own, id, id)
	}
	for _, address := range files {
		at, id, _ := strings.Cut(address, "#")
		if ids, ok := s.embedded(at); ok {
			include(ids, id, "#"+address)
		} else if u := s.file(address); u != nil {
			if ids, loaded := s.lookupFile(u, n); loaded {
				include(ids, id, "#"+address)
			}
		}
	}
	colours(s.own, body)
	if count == 0 {
		return nil, nil
	}
	return append(out.data.Bytes(), "</defs>"...), nodes
}

// lookupFile registers n for redraw if the file hasn't loaded yet.
func (s *inlineShapes) lookupFile(u *url.URL, n *html.Node) (map[string]*html.Node, bool) {
	key := u.String()
	if ids, loaded := s.files[key]; loaded {
		return ids, true
	}
	waiting := s.waiting[key]
	if waiting == nil {
		s.urls = append(s.urls, u)
		waiting = &svgNodes{}
		s.waiting[key] = waiting
	}
	waiting.add(n)
	return nil, false
}

func shallow(n *html.Node, attr []html.Attribute) *html.Node {
	return &html.Node{Type: n.Type, DataAtom: n.DataAtom, Data: n.Data, Namespace: n.Namespace, Attr: attr}
}

// inlineSVG reports whether n is an SVG that shows, and isn't inside another.
func inlineSVG(p *layout.Prepared, n *html.Node) bool {
	for parent := n; parent != nil; parent = parent.Parent {
		if p.Styles[parent].Display == style.None || parent != n && (parent.DataAtom == atom.Svg || parent.DataAtom == atom.Video) {
			return false
		}
	}
	return true
}

// Keep only the decoded images used by this shape for later viewport redraws.
func maskPainter(mask *style.Mask, images decoration.Images) svg.MaskPainter {
	return func(size image.Point, stroke int, local func(string) (*image.RGBA, bool)) *image.RGBA {
		mask := mask.OnShape()
		cmd := decoration.Mask(nil, &style.Computed{Mask: mask}, decoration.Box{Bounds: image.Rectangle{Max: size}, Padding: [4]int{stroke, stroke, stroke, stroke}}, images)
		for i, im := range mask.Images {
			if !strings.HasPrefix(im.Src, "#") {
				continue
			}
			img, alpha := local(im.Src)
			if img == nil {
				continue
			}
			layer := &cmd.Mask[len(cmd.Mask)-1-i]
			layer.Content = paint.Command{Bounds: img.Bounds(), Image: img}
			if mask.Mode(i) == "match-source" {
				layer.Luminance = !alpha
			}
		}
		return raster.MaskImage(cmd)
	}
}
