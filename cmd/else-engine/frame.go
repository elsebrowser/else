package main

import (
	"cmp"
	_ "embed"
	"encoding/base64"
	"fmt"
	"image"
	"maps"
	"math"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/lib/version"
	"github.com/elsebrowser/else/internal/render/control"
	"github.com/elsebrowser/else/internal/render/graphics"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/raster"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/image/math/fixed"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

//go:embed builtin.css
var builtinCSS string

func builtinStyles(page string) string {
	return strings.Replace(page, "<style>", "<style>"+builtinCSS, 1)
}

//go:embed welcome.html
var welcome []byte

//go:embed privacy.html
var privacyPage string

//go:embed else.png
var aboutIcon []byte

//go:embed about.html
var about string

// Set by the linker for numbered macOS candidates.
var macBuild string

//go:embed commands.md
var commands []byte

// bundled returns a page built into the app, or nil for any other address.
func bundled(address string) []byte {
	switch address {
	case "else:commands":
		return commands
	case "else:welcome":
		return welcome
	case "else:privacy":
		return []byte(builtinStyles(privacyPage))
	case "else:about":
		number := version.Number
		if macBuild != "" {
			number += " (" + macBuild + ")"
		}
		return []byte(strings.NewReplacer("{{version}}", number, "{{icon}}", base64.StdEncoding.EncodeToString(aboutIcon)).Replace(builtinStyles(about)))
	}
	return nil
}

// pageDisplay is for preparing a page, which may be one that moves.
func pageDisplay(r request) graphics.Display {
	d := imageDisplay(r)
	d.TrustedFontsOnly = r.TrustedFontsOnly
	media.ReduceMotion(r.ReducedMotion)
	if r.Motion {
		d.Motion = &style.Motion{Still: r.ReducedMotion}
	}
	return d
}

func imageDisplay(r request) graphics.Display {
	return graphics.Display{OnDemand: r.FixedLayers && r.Staged, Width: r.Width, Height: r.Viewport, Top: r.Top, Density: float64(r.Scale) * r.Zoom}
}

type engine struct {
	consent       consentState
	renderSession graphics.Session
	pageResources *graphics.PageResources
	fixedHeight   int
	painter       raster.Painter
	nodes         []*xhtml.Node
	timing        timing
	video         videoStats
	layoutID      int64
	list          *paint.List
	prepared      *layout.Prepared
	generation    int
	clock         clock

	// The scripts of a page in the restricted renderer, if they go on running,
	// and the last layout that it was asked for.
	live    *live
	scripts *remoteLoader
	shown   request
}

// A navigation generation can span several layouts. A backing scale change
// only changes rasterisation, so it preserves the display list and its ID.
func (e *engine) prepareLayout(r request) error {
	if e.prepared == nil || r.Generation != e.generation {
		return fmt.Errorf("renderer has no navigation authority")
	}
	p := e.prepared
	var notice *xhtml.Node
	if noticesEnabled(r, p) {
		notice = goNotice(p)
	}
	if p.HiddenNotice != notice {
		p.HiddenNotice = notice
		e.list = nil
	}
	height := 0
	if r.FixedLayers {
		height = r.Viewport
	}
	backdrop := height > 0 && r.BackdropLayers
	sticky := height > 0 && r.StickyLayers
	bands := sticky && r.StickyBands
	if e.clock.outgrown || e.prepared.StickyBands != bands || !maps.Equal(e.prepared.Scrolled, r.Scrolled) || e.prepared.BackdropLayers != backdrop || e.prepared.StickyLayers != sticky || e.fixedHeight != height || e.list == nil || e.list.Bounds.Dx() != r.Width || e.list.Zoom != r.Zoom {
		start := time.Now()
		e.prepared.BackdropLayers = backdrop
		e.prepared.StickyLayers = sticky
		e.prepared.StickyBands = bands
		old := e.prepared.Scrolled
		e.prepared.Scrolled = maps.Clone(r.Scrolled)
		e.prepared.EnsureViewport(r.Width, height)
		list, err := e.firstLayout(r.Width, height, r.Zoom)
		if err == nil && notice != nil && goNotice(p) == nil {
			p.HiddenNotice = nil
			list, err = p.LayoutViewport(r.Width, height, r.Zoom)
		}
		e.timing.Layout = time.Since(start)
		if err != nil {
			e.prepared.Scrolled = old
			return err
		}
		e.fixedHeight, e.clock.outgrown = height, false
		e.list = layout.AtScroll(list, r.Top)
		e.layoutID++
		e.timing.Paint, e.timing.Geometry = 0, 0
		e.painter.Close()
	} else if moved := layout.AtScroll(e.list, r.Top); moved != e.list {
		e.list = moved
		e.layoutID++
		e.painter.Close()
	}
	return nil
}

func (e *engine) metadata(r request) event {
	list := e.list
	if r.Initial {
		r.Top = 0
		if target := e.prepared.Page.Target(); target != nil {
		outer:
			for _, command := range list.Commands {
				for node := command.Node; node != nil; node = node.Parent {
					if node == target {
						r.Top = max(0, min(command.Bounds.Min.Y, list.Bounds.Dy()-r.Viewport))
						break outer
					}
				}
			}
		}
	}
	p := e.prepared.Page
	t := e.timing
	h := event{CookieOutcome: e.cookieOutcome(), Timing: &t, Target: r.Top, DocumentHeight: list.Bounds.Dy(), Scale: r.Scale, FromForm: p.FromForm, URL: p.URL.String(), Title: p.Title}

	return h
}

func (e *engine) render(r request) (event, []byte, error) {
	if r.Zoom == 0 {
		r.Zoom = 1
	}
	if !r.ValidViewport() {
		return event{}, nil, fmt.Errorf("invalid frame parameters")
	}
	if err := e.prepareLayout(r); err != nil {
		return event{}, nil, err
	}
	list := e.list
	reply := e.metadata(r)
	r.Top = reply.Target
	region := list.Bounds
	if r.Viewport > 0 && r.Scale > 0 && r.Scale <= 4 {
		// Paint the visible rows with up to one screen of overscan on either side.
		// Snap the width as raster.Paint does. Fractional region edges can
		// contribute an extra pixel, so round the CSS row budget down.
		factor := r.Zoom * float64(r.Scale)
		pixels := int(math.Round(float64(r.Width) * factor))
		maxRows := int(math.Floor(float64((32<<20)/pixels) / factor))
		rows := min(region.Dy(), 3*r.Viewport, maxRows)
		region.Min.Y = max(0, min(r.Top-max(0, (rows-r.Viewport)/2), region.Dy()-rows))
		region.Max.Y = region.Min.Y + rows
	}
	start := time.Now()
	canvas, err := e.painter.Frame(list, region, r.Scale)
	if err != nil {
		return event{}, nil, err
	}
	e.timing.Paint = time.Since(start)
	img := canvas.Image
	reply.Type, reply.Top, reply.Bytes = "rgba", region.Min.Y, len(img.Pix)
	reply.Width, reply.Height = img.Rect.Dx(), img.Rect.Dy()
	reply.Timing.Paint = e.timing.Paint
	if !r.PixelsOnly {
		e.addGeometry(&reply)
	}
	return reply, img.Pix, nil
}

func (e *engine) addGeometry(reply *event) {
	start := time.Now()
	e.addRuns(e.list, reply)
	if reply.FixedLayer != nil {
		e.addRuns(e.list.Fixed, reply.FixedLayer)
	}
	e.timing.Geometry = time.Since(start)
	reply.Timing.Geometry = e.timing.Geometry
}

// Native views draw most controls. The page paints the others itself, and the
// view only adds a hit target or an editor over them.
func (e *engine) placeControl(field *forms.Control, b paint.ElementBox, visible image.Rectangle) {
	look := e.prepared.Styles[b.Node]
	// Native views sit outside page opacity groups. Hide them under a
	// transparent ancestor, but keep a transparent checkbox clickable.
	field.Bounds = image.Rectangle{}
	if look.Invisible {
		return
	}
	for n := b.Node.Parent; n != nil; n = n.Parent {
		if e.prepared.Styles[n].Fade == 1 {
			return
		}
	}
	field.Bounds = b.Bounds.Intersect(visible)
	field.Inert = look.Untouchable
	if b.Clip != nil {
		field.Bounds = field.Bounds.Intersect(*b.Clip)
	}
	col := look.Fill()
	appearance := &ipc.ControlStyle{Size: look.Size, Inset: look.Padding[3].Pixels(field.Bounds.Dx()) + look.Borders.Widths()[3],
		RGB: uint32(col.R)<<16 | uint32(col.G)<<8 | uint32(col.B)}
	switch {
	case b.Native:
		if field.Kind == "text" || field.Kind == "search" {
			appearance.Native = true
			field.TextStyle = appearance
		}
		if control.PageMenu(field) {
			// The view draws the label where the page would have, short of the arrow.
			appearance.End = look.Padding[1].Pixels(field.Bounds.Dx()) + look.Borders.Widths()[1]
			if !look.NoAppearance {
				zoom := look.Magnified()
				appearance.Inset += int(math.Round(control.SelectIndent * zoom))
				appearance.End += int(math.Round((control.SelectInset - control.SelectIndent) * zoom))
			}
			field.SelectStyle = appearance
		}
	case b.Node.DataAtom == atom.Button:
		field.PageButton = true
	case b.Node.DataAtom == atom.Textarea:
		appearance.Inset = b.Padding[3] + b.Border[3]
		appearance.Top = b.Padding[0] + b.Border[0]
		field.TextStyle = appearance
	case b.Node.DataAtom == atom.Input:
		field.TextStyle = appearance
	}
}

// Use the containing block, so wrapping and inline styling do not split a paragraph.
func (e *engine) textBlock(n *xhtml.Node) *xhtml.Node {
	for ; n != nil; n = n.Parent {
		if n.Type != xhtml.ElementNode {
			continue
		}
		if s, ok := e.prepared.Styles[n]; ok && !s.Contents {
			switch s.Display {
			case style.Block, style.Flex, style.Grid:
				return n
			}
		}
	}
	return nil
}

func (e *engine) addRuns(list *paint.List, reply *event) {
	faces := typography.Faces{}
	defer faces.Close()
	if d := e.prepared.Controls; d != nil {
		reply.Forms = d.Forms
		reply.Controls = append([]forms.Control(nil), d.Controls...)
		for _, b := range list.Boxes {
			if id, ok := d.Index[b.Node]; ok && !b.Content {
				e.placeControl(&reply.Controls[id], b, list.Bounds)
			}
		}
	}
	groups := map[*xhtml.Node]int{} // of text that is selected as a whole
	var lastNode, block *xhtml.Node
	for _, c := range list.Commands {
		if c.Image != nil {
			if b := e.imageRegion(&c); !b.Empty() {
				reply.ImageRegions = append(reply.ImageRegions, b)
			}
		}
		if h := c.Scroller; h != nil {
			b := c.Bounds.Intersect(list.Bounds)
			if c.Clip != nil {
				b = b.Intersect(*c.Clip)
			}
			if !b.Empty() {
				reply.Scrollers = append(reply.Scrollers, ipc.Scroller{ID: h.ID, Bounds: b, Max: h.Max, Offset: h.Offset})
			}
			continue
		}
		if c.Text != "" {
			span := run{Bounds: c.Bounds, Text: c.Text, Joined: c.Joined, RTL: c.RTL}
			if c.Node != lastNode {
				next := e.textBlock(c.Node)
				span.Paragraph = next != block
				lastNode, block = c.Node, next
			}
			switch whole := e.selects(c.Node); {
			case whole == nil:
			case e.prepared.Styles[whole].UserSelect == "none":
				span.Inert = true
			default:
				if groups[whole] == 0 {
					groups[whole] = len(groups) + 1
				}
				span.Group = groups[whole]
			}
			if len(c.Text) > 1 {
				style := c.FontStyle()
				face := faces.Face(style)
				x, way := c.Dot.X, fixed.Int26_6(1)
				if c.RTL {
					x, way = fixed.I(c.Bounds.Max.X), -1
				}
				var previous rune
				read := []rune(c.Text)
				drawn, letters := typography.Ligated(style, c.Shown())
				for i, ch := range []rune(drawn) {
					if i > 0 {
						x += way * face.Kern(previous, ch)
					}
					advance, _ := face.GlyphAdvance(ch)
					// The letters of a ligature share its width.
					n := 1
					if letters != nil {
						n = letters[i]
					}
					for k := range n {
						end := x + way*advance*fixed.Int26_6(k+1)/fixed.Int26_6(n)
						for range utf16.RuneLen(read[k]) {
							span.Ends = append(span.Ends, end.Round())
						}
					}
					read = read[n:]
					x += way * advance
					previous = ch
				}
			}
			reply.Runs = append(reply.Runs, span)
		}
	}
	for i, l := range list.Links {
		if l.URL != nil {
			id := len(reply.Links) + 1
			if i > 0 && list.Links[i-1].Node == l.Node && len(reply.Links) > 0 {
				id = reply.Links[len(reply.Links)-1].Group
			}
			reply.Links = append(reply.Links, run{Bounds: l.Bounds, Text: l.URL.String(), Group: id, Inert: l.Inert})
		}
	}
	for _, c := range list.Cursors {
		reply.Cursors = append(reply.Cursors, run{Bounds: c.Bounds, Text: cmp.Or(c.Kind, "auto")})
	}
}

// selects returns the outermost element whose text is selected as a whole with
// some text, or the element that stops the text being selected, or nil.
func (e *engine) selects(n *xhtml.Node) (whole *xhtml.Node) {
	for ; n != nil; n = n.Parent {
		if n.Type != xhtml.ElementNode {
			continue
		}
		mode := e.prepared.Styles[n].UserSelect
		if mode == "none" && whole == nil {
			// Authors can exclude control labels, but never ordinary page text.
			for parent := n; parent != nil; parent = parent.Parent {
				switch parent.DataAtom {
				case atom.Button, atom.Input, atom.Select, atom.Option, atom.Textarea:
					return n
				}
			}
			return nil
		}
		if mode != "all" {
			break
		}
		whole = n
	}
	return whole
}
