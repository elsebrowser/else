package svg

import (
	"bytes"
	"cmp"
	"image"
	"math"
	"strings"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/image/vector"
	"golang.org/x/net/html"
)

// MaskSources resolves same-document SVG masks for CSS boxes during one paint.
type MaskSources struct {
	nodes        state.ByID
	images       map[maskKey]maskImage
	budget, work int
}
type maskKey struct {
	mask *html.Node
	size image.Point
}
type maskImage struct {
	img    *image.RGBA
	alpha  bool
	origin image.Point
}

// RemoteMask returns the mask in another drawing that an address names, if any.
func RemoteMask(img image.Image, address string) *html.Node {
	return remote(img, address, "mask")
}

// RemoteClip returns the clipPath in another drawing that an address names, if any.
func RemoteClip(img image.Image, address string) *html.Node {
	return remote(img, address, "clipPath")
}

// RemoteFilter looks up a filter in an already loaded SVG image.
func RemoteFilter(img image.Image, address string) *html.Node {
	return remote(img, address, "filter")
}

func remote(img image.Image, address, name string) *html.Node {
	drawing, ok := img.(*Scalable)
	_, id, named := strings.Cut(address, "#")
	if !ok || !named || strings.HasPrefix(address, "data:") && strings.Contains(id, "<") {
		return nil
	}
	drawing.shared.Do(func() {
		if !bytes.Contains(drawing.source, []byte("<mask")) && !bytes.Contains(drawing.source, []byte("<clipPath")) && !bytes.Contains(drawing.source, []byte("<filter")) {
			return
		}
		if doc, err := html.Parse(bytes.NewReader(drawing.source)); err == nil {
			drawing.sharedIDs = state.SVGByID(doc, "")
		}
	})
	if n := drawing.sharedIDs.For(nil, id, nil); n != nil && n.Data == name {
		return n
	}
	return nil
}

// Local returns the mask in the page that an id in the style of a node names.
func (s *MaskSources) Local(root, n *html.Node, id string) *html.Node {
	if root == nil {
		return nil
	}
	if s.nodes == nil {
		s.nodes = state.SVGByID(root, "mask")
	}
	return s.nodes.For(n, id, root)
}

// Image returns the coloured source and whether match-source uses its alpha.
func (s *MaskSources) Image(n *html.Node, styles style.Map, size image.Point) (*image.RGBA, image.Point, bool) {
	if n == nil || size.X <= 0 || size.Y <= 0 || size.X > 8_000_000/size.Y {
		return nil, image.Point{}, false
	}
	if s.images == nil {
		s.images = map[maskKey]maskImage{}
		s.budget, s.work = 150000, 32000000
	}
	key := maskKey{n, size}
	if m, ok := s.images[key]; ok {
		return m.img, m.origin, m.alpha
	}
	// A region can be much larger than all that shows through it.
	area := maskArea(n, size).Intersect(image.Rectangle{Max: size}.Inset(-512))
	if area.Empty() || area.Dx() > 8_000_000/area.Dy() {
		return nil, image.Point{}, false
	}
	s.work -= area.Dx() * area.Dy()
	if s.work < 0 {
		return nil, image.Point{}, false
	}
	s.images[key] = maskImage{}
	var d *maskDef
	var collect func(*html.Node, transform, string, int) bool
	collect = func(node *html.Node, tr transform, fill string, depth int) bool {
		s.budget--
		if depth >= 32 || s.budget < 0 {
			return false
		}
		a := attrs{}
		for _, attr := range node.Attr {
			a[attr.Key] = attr.Val
		}
		definitions{}.apply(a)
		c := styles[node]
		if c.SVGFill != "" {
			a["fill"] = c.SVGFill
		}
		if a["fill"] == "" {
			a["fill"] = fill
		}
		if !tr.apply(a) {
			return false
		}
		if node == n {
			d = newMaskDef("mask", a, c.SVGLine)
		} else if node.Data != "g" {
			before := len(d.shapes)
			if !d.add(node.Data, a, tr) {
				return false
			}
			if len(d.shapes) > before {
				d.shapes[before].clipping = readClipping(a, ElementPaint{Clip: c.ClipPath})
			}
			return true
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == html.ElementNode && !collect(child, tr, a["fill"], depth+1) {
				return false
			}
		}
		return true
	}
	unit := transform{scale: 1, scaleY: 1}
	if !collect(n, unit, "", 0) {
		return nil, image.Point{}, false
	}
	w, h := float64(size.X), float64(size.Y)
	unit.x, unit.y = -float64(area.Min.X), -float64(area.Min.Y)
	p := pen{transform: unit, view: vec{w, h}}
	img := d.draw(image.Rectangle{Max: area.Size()}, p, transform{scale: w, scaleY: h}, new(vector.Rasterizer), &s.budget, &s.work)
	s.images[key] = maskImage{img, d.alpha, area.Min}
	return img, area.Min, d.alpha
}

// The mask region may include ink outside the border box, such as a shadow.
// maskUnits controls this region independently of maskContentUnits.
func maskArea(n *html.Node, size image.Point) image.Rectangle {
	units, _ := state.Attr(n, "maskUnits")
	edge := func(name, fallback string, base int) float64 {
		raw, _ := state.Attr(n, name)
		raw = cmp.Or(raw, fallback)
		if units == "userSpaceOnUse" {
			return length(raw, float64(base))
		}
		return length(raw, 1) * float64(base)
	}
	x, y := edge("x", "-10%", size.X), edge("y", "-10%", size.Y)
	w, h := edge("width", "120%", size.X), edge("height", "120%", size.Y)
	if !(w > 0 && h > 0 && math.Abs(x)+math.Abs(y)+w+h < 1<<30) {
		return image.Rectangle{}
	}
	return image.Rect(int(math.Floor(x)), int(math.Floor(y)), int(math.Ceil(x+w)), int(math.Ceil(y+h)))
}
