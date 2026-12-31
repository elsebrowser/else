package paint

import (
	"encoding/binary"
	"encoding/json/v2"
	"image"
	"image/color"
	"math"
	"net/url"
	"reflect"

	"github.com/elsebrowser/else/internal/render/typography"
	"golang.org/x/image/math/fixed"
	"golang.org/x/net/html"
)

// Snapshots describe flat display lists. DOM references are preorder indexes
// into the new document. Images and link targets come from that document too.
// Unsupported drawing primitives require ordinary layout.
type Snapshot struct {
	Font        func(*html.Node) typography.Style
	Root        *html.Node
	Backgrounds map[string]image.Image
	Images      map[*html.Node]image.Image
	Link        func(*html.Node) *url.URL
}

type codec struct {
	Snapshot
	read, bad bool
	data      []byte
	ids       map[*html.Node]int
	nodes     []*html.Node
	pictures  map[image.Image]*html.Node
	styles    map[typography.Style]int
	fonts     []*typography.Style
}

func (s Snapshot) Encode(l *List) []byte {
	if l == nil || s.Root == nil || l.Fixed != nil || l.Backdrop != nil || l.Sticky != nil || l.StickyOnly != nil || l.ScrollDependent || len(l.Snaps)+len(l.Bands)+len(l.Pins) != 0 || l.ScrollLeft != 0 || l.ScrollTop != 0 {
		return nil
	}
	c := codec{Snapshot: s, ids: map[*html.Node]int{nil: 0, s.Root: 1}, styles: make(map[typography.Style]int)}
	for n := range s.Root.Descendants() {
		c.ids[n] = len(c.ids)
	}
	c.pictures = make(map[image.Image]*html.Node, len(s.Images))
	for n, img := range s.Images {
		if img != nil && reflect.TypeOf(img).Comparable() {
			c.pictures[img] = n
		}
	}
	c.list(l)
	if c.bad {
		return nil
	}
	return c.data
}

func (s Snapshot) Decode(data []byte) *List {
	if s.Root == nil || len(data) == 0 {
		return nil
	}
	c := codec{Snapshot: s, read: true, data: data, nodes: []*html.Node{nil, s.Root}}
	for n := range s.Root.Descendants() {
		c.nodes = append(c.nodes, n)
	}
	l := new(List)
	c.list(l)
	if c.bad || len(c.data) != 0 {
		return nil
	}
	return l
}

// Read and write in the same field order. Keep allocations bounded even on
// corrupt input from another sandbox.
func (c *codec) number(i *int) {
	if !c.read {
		c.data = binary.AppendVarint(c.data, int64(*i))
		return
	}
	v, n := binary.Varint(c.data)
	if n <= 0 {
		c.bad = true
		return
	}
	*i = int(v)
	c.data = c.data[n:]
}

func (c *codec) flag(v *bool) {
	if !c.read {
		if *v {
			c.data = append(c.data, 1)
		} else {
			c.data = append(c.data, 0)
		}
		return
	}
	if len(c.data) == 0 || c.data[0] > 1 {
		c.bad = true
		return
	}
	*v = c.data[0] != 0
	c.data = c.data[1:]
}

func (c *codec) str(v *string) {
	n := len(*v)
	c.number(&n)
	if !c.read {
		c.data = append(c.data, *v...)
		return
	}
	if n < 0 || n > len(c.data) {
		c.bad = true
		return
	}
	*v = string(c.data[:n])
	c.data = c.data[n:]
}

func (c *codec) real(v *float64) {
	i := int(math.Float64bits(*v))
	c.number(&i)
	if c.read {
		*v = math.Float64frombits(uint64(i))
		if math.IsNaN(*v) || math.IsInf(*v, 0) {
			c.bad = true
		}
	}
}

func (c *codec) point(p *image.Point) { c.number(&p.X); c.number(&p.Y) }

func (c *codec) rect(r *image.Rectangle) { c.point(&r.Min); c.point(&r.Max) }

func (c *codec) clip(p **image.Rectangle) {
	yes := *p != nil
	c.flag(&yes)
	if yes {
		if c.read {
			*p = new(image.Rectangle)
		}
		c.rect(*p)
	}
}

func (c *codec) colour(p *color.RGBA) {
	if !c.read {
		c.data = append(c.data, p.R, p.G, p.B, p.A)
		return
	}
	if len(c.data) < 4 {
		c.bad = true
		return
	}
	*p = color.RGBA{R: c.data[0], G: c.data[1], B: c.data[2], A: c.data[3]}
	c.data = c.data[4:]
}

func (c *codec) node(n **html.Node) {
	id, ok := c.ids[*n]
	c.number(&id)
	if !c.read {
		if !ok {
			c.bad = true
		}
		return
	}
	if id < 0 || id >= len(c.nodes) {
		c.bad = true
		return
	}
	*n = c.nodes[id]
}

func (c *codec) extra(v any) {
	var s string
	if !c.read {
		b, err := json.Marshal(v, json.OmitZeroStructFields(true))
		if err != nil {
			c.bad = true
			return
		}
		s = string(b)
	}
	c.str(&s)
	if c.read && json.Unmarshal([]byte(s), v) != nil {
		c.bad = true
	}
}

func (c *codec) font(p *Command) {
	id := 0
	if !c.read && p.Style != nil {
		s := *p.Style
		id = c.styles[s]
		if id == 0 {
			id = len(c.styles) + 1
			c.styles[s] = id
		}
	}
	c.number(&id)
	if id == 0 {
		return
	}
	if id == len(c.fonts)+1 {
		if c.Font == nil || p.Node == nil {
			c.bad = true
			return
		}
		s := c.Font(p.Node)
		if !c.read && *p.Style != s {
			c.bad = true
			return
		}
		c.fonts = append(c.fonts, &s)
	}
	if id < 1 || id > len(c.fonts) {
		c.bad = true
		return
	}
	if c.read {
		p.Style = c.fonts[id-1]
	}
}

func items[T any](c *codec, s *[]T, visit func(*T)) {
	n := len(*s)
	c.number(&n)
	if n < 0 || n > 150_000 || c.read && n > len(c.data) || c.bad {
		c.bad = true
		return
	}
	if c.read && n > 0 {
		*s = make([]T, n)
	}
	for i := range *s {
		visit(&(*s)[i])
		if c.bad {
			return
		}
	}
}

func (c *codec) list(l *List) {
	c.flag(&l.Dark)
	c.colour(&l.CanvasColor)
	c.real(&l.Zoom)
	c.rect(&l.Bounds)
	items(c, &l.Commands, c.command)
	items(c, &l.Boxes, c.box)
	items(c, &l.Hits, func(h *Hit) {
		if h.Shape != nil || len(h.Cuts) > 0 {
			c.bad = true
			return
		}
		c.node(&h.Node)
		c.rect(&h.Bounds)
		c.flag(&h.Text)
	})
	items(c, &l.Cursors, func(p *Cursor) { c.node(&p.Node); c.rect(&p.Bounds); c.str(&p.Kind) })
	items(c, &l.Links, func(p *Link) {
		c.node(&p.Node)
		c.rect(&p.Bounds)
		c.flag(&p.Inert)
		if p.Node == nil || c.Link == nil {
			c.bad = true
			return
		}
		u := c.Link(p.Node)
		if u == nil || !c.read && (p.URL == nil || u.String() != p.URL.String()) {
			c.bad = true
			return
		}
		if c.read {
			p.URL = u
		}
	})
}

func (c *codec) command(p *Command) {
	if p.Transform != nil || len(p.Layers)+len(p.Mask)+len(p.Shadows) > 0 ||
		p.Letters != nil || p.Cut != nil || p.Pattern != nil || p.Backdrop != nil ||
		p.Scroller != nil || p.Group != nil || p.Rounds != nil || p.ImageClip != nil || p.Exact != nil {
		c.bad = true
		return
	}
	c.node(&p.Node)
	c.rect(&p.Bounds)
	c.clip(&p.Clip)
	c.colour(&p.Colour)
	c.flag(&p.Crop)
	c.flag(&p.RTL)
	c.flag(&p.Central)
	c.flag(&p.Joined)
	c.str(&p.Text)
	c.str(&p.Drawn)
	x, y := int(p.Dot.X), int(p.Dot.Y)
	c.number(&x)
	c.number(&y)
	if c.read {
		p.Dot = fixed.Point26_6{X: fixed.Int26_6(x), Y: fixed.Int26_6(y)}
	}
	c.font(p)
	b, l, pic := p.Box != nil, p.Line != nil, p.Image != nil
	c.flag(&b)
	c.flag(&l)
	c.flag(&pic)
	if b {
		c.extra(&p.Box)
	}
	if l {
		c.extra(&p.Line)
	}
	gradient := p.Gradient != nil
	c.flag(&gradient)
	if gradient {
		c.extra(&p.Gradient)
	}
	if pic {
		var ref *html.Node
		var src string
		if !c.read {
			if !reflect.TypeOf(p.Image).Comparable() {
				c.bad = true
				return
			}
			ref = c.pictures[p.Image]
			if ref == nil {
				for key, img := range c.Backgrounds {
					if img == p.Image {
						src = key
						break
					}
				}
			}
		}
		c.node(&ref)
		img := c.Images[ref]
		if ref == nil {
			c.str(&src)
			img = c.Backgrounds[src]
		}
		if img == nil || !c.read && img != p.Image {
			c.bad = true
			return
		}
		if c.read {
			p.Image = img
		}
	}
	c.flag(&p.DarkImage)
	c.flag(&p.Pixelated)
	c.clip(&p.Source)
	c.point(&p.ImageSize)
}

func (c *codec) box(b *ElementBox) {
	if b.AnchorValues != nil || b.Transform != nil || b.Tracks != nil || b.Scrolls != nil {
		c.bad = true
		return
	}
	c.node(&b.Node)
	c.rect(&b.Bounds)
	c.clip(&b.Clip)
	c.real(&b.PaddingBasis)
	for i := range 2 {
		c.flag(&b.AnchorInsets[i])
		c.real(&b.ExactSize[i])
		c.real(&b.Fraction[i])
		c.real(&b.Holds[i])
	}
	for i := range 4 {
		c.number(&b.Border[i])
		c.number(&b.Padding[i])
		c.number(&b.Margin[i])
	}
	c.number(&b.FloatBands)
	c.point(&b.Size)
	c.point(&b.Inside)
	c.point(&b.TimelineShift)
	c.point(&b.Moved)
	c.point(&b.StickyOffset)
	c.flag(&b.Content)
	c.flag(&b.Native)
	c.flag(&b.Inline)
	c.flag(&b.Continued)
	c.flag(&b.Drawn)
}
