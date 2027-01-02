// Package layout prepares a retained document for internal/render/box, and arranges
// the display list that comes back for the view, scripts and the inspector.
package layout

import (
	"cmp"
	"encoding/json"
	"fmt"
	"image"
	"iter"
	"maps"
	"math"
	"net/url"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/elsebrowser/else/internal/css/sheet"
	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/forms"
	domframe "github.com/elsebrowser/else/internal/dom/frame"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/render/box"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
)

// Prepared is a page with what its layout needs: styles, fonts and pictures.
type Prepared struct {
	TrustedFontsOnly bool
	AnchorMotion     *styles.Motion
	// LockedScroll preserves scrollable overflow while hidden content is
	// temporarily laid out for script measurements.
	LockedScroll      func(*html.Node, image.Point, image.Point) image.Point
	ExternalAnchor    func(*html.Node)
	PreferredPosition func(*html.Node, *styles.Anchoring) int
	PositionChoice    func(*html.Node, *styles.Anchoring, int) int

	// Hits is filled in with where the pointer is on each element, when a
	// layout is measured for scripts that ask.
	Hits   *Hits
	probe  *box.StyleBuffer // shared only by successive measurements
	render *renderCascade   // nil for full styles, including hidden descendants.
	// Motion is the clock of a page that is being watched. It is nil for one
	// that is shown at rest.
	Motion *styles.Motion
	// Redraw draws again the pictures of the page that its styles change, given
	// those that some elements had before, or nil if any may have changed.
	Redraw func(old styles.Map)
	// Scripted is whether the page's scripts are told where the pointer is.
	Scripted bool
	// A scripted page and its pointer and animation frames share one layout.
	// Before is the layout from before a script changed the page. See Follow.
	kept     *kept
	before   *followed
	commands int // size of the last scripted frame
	// idle are the elements whose contents the last layout skipped for being
	// far from view.
	idle map[*html.Node]bool
	// The elements that the pointer is on and is pressing.
	over, pressed *html.Node
	// text is the document made for a page that has none. See root.
	text         *html.Node
	HiddenNotice *html.Node
	HiddenAds    map[*html.Node]bool
	Frames       map[*html.Node]*Prepared
	Scrolled     map[int]image.Point // by the ordinal of the element
	StickyLayers bool
	NoScrollbars bool // leave out those that the page styles
	// Snapshot paints the visible viewport in stacking order, including
	// fixed boxes, instead of keeping separate layers for later scrolling.
	Snapshot   bool
	ImageBoxes bool // Track placeholders until their images load.
	// SkipDistant leaves out what content-visibility: auto hides while it is
	// far from view. Nothing lays the page out again as it scrolls, so only
	// the test runner sets it.
	SkipDistant bool
	enlarged    float64 // how many times larger the zoom of its frame makes a page, or 0
	// Shown are elements that SkipDistant leaves alone wherever they are, as
	// those that were in view at the last frame are until the next.
	Shown            map[*html.Node]bool
	StickyBands      bool
	BackdropLayers   bool
	Controls         *forms.Document
	Background       image.Image
	BackgroundNode   *html.Node
	BackgroundSource string
	Fonts            styles.Fonts
	Width            int
	ViewportHeight   int
	Backgrounds      map[styles.ImageSource]image.Image
	// Shapes are the ones of the page's own origin that shape-outside names, as
	// text around a picture shows what is in it.
	Shapes       map[styles.ImageSource]image.Image
	ImageDensity map[*html.Node]float64
	Images       map[*html.Node]image.Image
	ImageURLs    map[*html.Node]*url.URL
	Broken       map[*html.Node]bool // pictures that failed to load
	// Draw makes the picture of an inline SVG that was added to a page with
	// scripts. It is false if that needs something else to be loaded.
	Draw func(*html.Node) bool
	// WebFamilies are the font families that the page's style sheets declare.
	WebFamilies map[string]bool
	Page        *document.Page
	Styles      styles.Map
	Sheets      sheet.Sheets
}

// Copies of Prepared share one compiled viewport for this immutable DOM
// and its sheets. The selector index has mutable matching scratch space.
type renderCascade struct {
	mu             sync.Mutex
	root           *html.Node
	width, height  int
	base, measured compiledCascade
	// Only the first independent layout can take the initial measurements'
	// storage. Other copies of Prepared may already be laying out the page.
	spare atomic.Pointer[box.StyleBuffer]

	// For a page with a clock:
	motion *styles.Motion
	full   bool // include hidden descendants
	last   *styles.Moving
}

type compiledCascade struct {
	run     func(styles.Fonts) (styles.Map, []styles.FontRule)
	moving  *styles.Moving
	metrics map[*html.Node]styles.ContainerMetrics
}

func (r *renderCascade) compute(cache *styles.RenderCache, root *html.Node, sheets sheet.Sheets, width, height int, metrics map[*html.Node]styles.ContainerMetrics, fonts styles.Fonts) (styles.Map, []styles.FontRule) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.root != root || r.width != width || r.height != height {
		r.root, r.width, r.height = root, width, height
		r.base, r.measured = compiledCascade{}, compiledCascade{}
	}
	// Compilation distinguishes the base pass from the measured passes.
	// Query sizes and scroll state are read only when the rules run.
	pass := &r.base
	if metrics != nil {
		pass = &r.measured
	}
	if pass.run == nil {
		// The caller keeps the previous measurements to check convergence.
		pass.metrics = maps.Clone(metrics)
		pass.run, pass.moving = cache.Compile(root, sheets, width, height, pass.metrics, r.motion, r.full)
	} else if metrics != nil {
		clear(pass.metrics)
		maps.Copy(pass.metrics, metrics)
	}
	r.last = pass.moving
	return pass.run(fonts)
}

// PrepareRenderStyles starts a rendering cascade before loading resources.
// Resizes and font changes use the same mode until full styles are requested.
func (p *Prepared) PrepareRenderStyles() []styles.FontRule {
	return p.PrepareWithCache(new(styles.RenderCache))
}

// PrepareWithCache consumes the initial DOM index and reload hints.
func (p *Prepared) PrepareWithCache(cache *styles.RenderCache) []styles.FontRule {
	p.render = &renderCascade{motion: p.Motion}
	cache.Initial = len(p.Fonts) == 0
	computed, rules := p.computeStyles(p.Width, cache)
	p.Styles = computed
	return rules
}

// BindFonts selects the loaded faces, and measures again any lengths that
// depend on them.
func (p *Prepared) BindFonts() {
	if p.Styles.FontMetricsChanged(p.Fonts) {
		old := p.Styles
		p.Styles, _ = p.ComputeStyles(p.Width)
		if p.Redraw != nil {
			p.Redraw(old)
		}
	}
	p.Styles.BindFonts(p.Fonts)
}

// EnsureStyles retains the full cascade, including hidden descendants. Call
// only on the owner between layouts of an unchanged document and sheets.
func (p *Prepared) EnsureStyles(width int) {
	p.ensureFullViewport(width, p.ViewportHeight)
}

func (p *Prepared) ensureFullViewport(width, height int) {
	if p.render != nil && !p.render.full {
		p.render, p.Styles = nil, nil
		if p.Motion != nil {
			p.render = &renderCascade{motion: p.Motion, full: true}
		}
	}
	p.EnsureViewport(width, height)
}

func (p *Prepared) EnsureViewport(width, height int) {
	if p.Styles != nil && p.Width == width && p.ViewportHeight == height {
		return
	}
	p.Width, p.ViewportHeight = width, height
	p.Styles, _ = p.ComputeStyles(width)
	p.Styles.BindFonts(p.Fonts)
}

// Page lays out a full document at a CSS viewport width. Backing scale is
// chosen separately when painting. No linked resources are loaded here.
func Page(page *document.Page, width int) (*paint.List, error) {
	return (&Prepared{Page: page}).Layout(width)
}

func (p *Prepared) Layout(width int) (*paint.List, error) {
	return p.LayoutZoom(width, 1)
}

// LayoutZoom rounds font metrics on the zoomed pixel grid while keeping
// document coordinates and the viewport width in CSS pixels.
func (p *Prepared) LayoutZoom(width int, zoom float64) (*paint.List, error) {
	return p.LayoutViewport(width, 0, zoom)
}

// LayoutViewport separates fixed elements when height is positive.
// A zero height preserves the flattened full-document export.
func (p *Prepared) LayoutViewport(width, height int, zoom float64) (*paint.List, error) {
	p.Rest() // Something other than the clock has changed.
	return p.layoutViewport(width, height, zoom, recordNone)
}

// viewportStyles checks the size of a layout and returns the styles for it.
func (p *Prepared) viewportStyles(width, height int, zoom float64, record recording) (styles.Map, error) {
	if !(zoom >= 0.5 && zoom <= 4) {
		return nil, fmt.Errorf("invalid layout zoom %g", zoom)
	}
	if width < 1 || width > 16384 {
		return nil, fmt.Errorf("width must be between 1 and 16384 CSS pixels")
	}
	if p.Styles != nil && (p.render == nil || p.render.full || record != recordInspector) && width == p.Width && (height <= 0 || p.ViewportHeight == height) {
		return p.Styles, nil
	}
	viewport := *p
	if height > 0 {
		viewport.ViewportHeight = height
	}
	if record != recordNone {
		viewport.render = nil
	} else if viewport.render == nil {
		viewport.render = new(renderCascade)
	}
	computed, _ := viewport.ComputeStyles(width)
	computed.BindFonts(p.Fonts)
	return computed, nil
}

// Shaped reports whether an element takes its shape, or that of its clip, from a
// picture.
func (p *Prepared) Shaped(source styles.ImageSource) bool {
	for _, c := range p.Styles {
		if c.ShapeImage != nil && c.ShapeImage.ImageSource == source || c.ClipPath != nil && c.ClipPath.File == source {
			return true
		}
	}
	return false
}

// scrollers returns the boxes that can scroll. DOM ordinals stay
// stable when media queries show or hide elements.
func (p *Prepared) scrollers(computed styles.Map, hidden map[*html.Node]bool) map[*html.Node]paint.Scroller {
	var found map[*html.Node]paint.Scroller
	id := 0
	for n := range p.root().Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		id++
		// The reader's scrolling replaces that of scripts.
		offset, moved := p.Scrolled[id]
		if _, marked := state.Attr(n, state.ScrollMark); !moved && marked {
			offset, moved = state.Scrolled(n, p.Styles.ScrollZoom(n)*cmp.Or(p.enlarged, 1))
		}
		if !hidden[n] && (moved || computed[n].ScrollX || computed[n].ScrollY) {
			if found == nil {
				found = make(map[*html.Node]paint.Scroller)
			}
			found[n] = paint.Scroller{ID: id, Offset: offset, Placed: moved}
		}
	}
	return found
}

// hidden returns the elements to leave out.
func (p *Prepared) hidden() map[*html.Node]bool {
	if p.HiddenNotice == nil {
		return p.HiddenAds
	}
	out := map[*html.Node]bool{p.HiddenNotice: true}
	maps.Copy(out, p.HiddenAds)
	return out
}

func (p *Prepared) layoutViewport(width, height int, zoom float64, record recording) (*paint.List, error) {
	laid, computed, err := p.lay(width, height, zoom, record)
	if err != nil {
		return nil, err
	}
	if record == recordNone && p.Scripted {
		p.Rest()
		p.kept = p.keep(laid, width, height, zoom)
	} else {
		defer laid.Close()
	}
	if record == recordContainers {
		return laid.ContainerGeometry(p.Backgrounds), nil
	}
	if record == recordScript {
		return p.probe.Measure(laid, p.Backgrounds), nil
	}
	return p.draw(laid, computed, height), nil
}

// draw makes the display list of a layout.
func (p *Prepared) draw(laid *box.Result, computed styles.Map, height int) *paint.List {
	list := laid.PaintFrame(p.Backgrounds, p.commands)
	if laid.Rest(list) {
		list = laid.PaintFrame(p.Backgrounds, len(list.Commands))
	}
	return p.finish(laid, list, computed, height)
}

// finish puts what doesn't scroll with the page in layers of its own, and keeps
// the list for the next frame.
func (p *Prepared) finish(laid *box.Result, list *paint.List, computed styles.Map, height int) *paint.List {
	if p.Scripted {
		p.commands = len(list.Commands)
	}
	p.illustrate(list, computed)
	arrangePins(list, laid.Pins(), p.Controls, p.StickyBands)
	p.anchorBackgrounds(list, height)
	if p.kept != nil && p.kept.laid == laid {
		list.Mark()
		p.kept.list = list
	}
	return list
}

// resolveLinks remembers one destination per anchor for a retained layout.
// Hovering over a link should not reparse every href in the document.
func (p *Prepared) resolveLinks(retain bool) func(*html.Node) *url.URL {
	type target struct {
		href string
		link *url.URL
	}
	var links map[*html.Node]target
	snapshot := func(u *url.URL) *url.URL {
		if u == nil {
			return nil
		}
		return new(*u)
	}
	same := func(a, b *url.URL) bool { return a == b || a != nil && b != nil && *a == *b }
	var doc, base *url.URL
	return func(n *html.Node) *url.URL {
		href, ok := state.Attr(n, "href")
		if !ok {
			return nil
		}
		if !retain {
			return weburl.ResolveLink(p.Page.URL, p.Page.BaseURL, href)
		}
		if !same(doc, p.Page.URL) || !same(base, p.Page.BaseURL) {
			clear(links)
			doc, base = snapshot(p.Page.URL), snapshot(p.Page.BaseURL)
		}
		if t, ok := links[n]; ok && t.href == href {
			return t.link
		}
		if links == nil {
			links = make(map[*html.Node]target)
		}
		link := weburl.ResolveLink(doc, base, href)
		links[n] = target{href, link}
		return link
	}
}

func (p *Prepared) lay(width, height int, zoom float64, record recording) (*box.Result, styles.Map, error) {
	root := p.root() // Before the styles, which name its nodes.
	// The page in a zoomed frame has as many pixels fewer to fill as each is larger.
	across, down := width, height
	if p.enlarged > 0 {
		across, down = max(1, int(math.Round(float64(width)/p.enlarged))), int(math.Round(float64(height)/p.enlarged))
	}
	computed, err := p.viewportStyles(across, down, zoom, record)
	if err != nil {
		return nil, nil, err
	}
	baseStyles := computed
	if p.enlarged > 0 {
		computed = computed.Enlarged(p.enlarged)
	}
	computed = computed.Zoomed()
	// Scripts measure the original tree, including ad slots.
	ads := p.hidden()
	if record == recordScript {
		ads = nil
	}
	menus := closableMenus(p.Page, computed, ads)
	containersOnly := record == recordContainers
	if containersOnly {
		// Scroll timelines also need the geometry of descendant boxes.
		for _, c := range computed {
			if c.SelfScrollTimeline || c.StateContainer {
				containersOnly = false
				break
			}
		}
	}
	geometryOnly := record == recordScript || record == recordContainers
	scroll := p.scrollers(computed, ads)
	var selection styles.Map
	var highlights map[*html.Node][]box.Highlight
	if !geometryOnly {
		named := map[string]styles.Map{}
		var metrics map[*html.Node]styles.ContainerMetrics
		for n := range root.Descendants() {
			if _, ok := state.Attr(n, state.SelectionMark); ok && selection == nil {
				if metrics == nil {
					metrics = p.ContainerMetrics(across, baseStyles)
				}
				selection = styles.Selection(root, p.Sheets, width, height, metrics).Zoomed()
			}
			raw, ok := state.Attr(n, state.HighlightMark)
			if !ok {
				continue
			}
			var spans []state.HighlightSpan
			if json.Unmarshal([]byte(raw), &spans) != nil {
				continue
			}
			origin := n
			if n.Type == html.TextNode {
				origin = n.Parent
			}
			for _, span := range spans {
				if span.Caret != "" {
					look := styles.BlockCaret(computed[origin], span.Caret)
					if highlights == nil {
						highlights = map[*html.Node][]box.Highlight{}
					}
					highlights[n] = append(highlights[n], box.Highlight{Name: "caret", From: span.From, To: span.To, Style: &look})
					continue
				}
				name := "highlight(" + span.Name + ")"
				if span.Name == "*" {
					name = `highlight(\*)`
				}
				if span.Target {
					name = "target-text"
				}
				if named[name] == nil {
					if len(named) == 0 && metrics == nil {
						metrics = p.ContainerMetrics(across, baseStyles)
					}
					named[name] = styles.MeasuredHighlight(root, p.Sheets, width, height, name, metrics).Zoomed()
				}
				look, ok := named[name][origin]
				if !ok {
					continue
				}
				if highlights == nil {
					highlights = map[*html.Node][]box.Highlight{}
				}
				highlights[n] = append(highlights[n], box.Highlight{Name: name, From: span.From, To: span.To, Style: &look})
			}
		}
	}
	// A label may be the only way to reach a checkbox, even without
	// scripts or :hover rules. A click needs hits but no mouse tracking.
	checkboxes := p.Controls != nil && p.Controls.HasCheckbox
	page := box.Page{
		AnchorMotion: p.AnchorMotion, ExternalAnchor: p.ExternalAnchor, PreferredPosition: p.PreferredPosition, PositionChoice: p.PositionChoice,
		Selection: selection, Highlights: highlights,
		URL: p.Page.URL, Root: root, Styles: computed, Images: p.Images, Shapes: p.Shapes, Density: p.ImageDensity, Broken: p.Broken,
		Width: width, Height: height, Zoom: zoom,
		Layers: height > 0 && !p.Snapshot, Sticky: height > 0 && p.StickyLayers && !p.Snapshot,
		Record:         record != recordNone,
		ImageBoxes:     p.ImageBoxes,
		NoScrollbars:   p.NoScrollbars,
		ContainersOnly: containersOnly,
		ProbeStyles:    p.probe,
		GeometryOnly:   geometryOnly,
		Hits:           !geometryOnly && (p.Points() || checkboxes) || record == recordScript && p.Hits != nil,
		Scripted:       p.Page.Scripted,
		Hidden:         func(n *html.Node) bool { return ads[n] || menus.closed(n) },
		Controls:       p.Controls,
		Scroll:         scroll,
		Link:           p.resolveLinks(record == recordNone && p.Motion != nil),
		Frame: func(n *html.Node, size image.Point, by float64) (*paint.List, bool) {
			child := p.Frames[n]
			if child == nil {
				return nil, false
			}
			if by != 1 {
				copied := *child
				copied.enlarged = by
				child = &copied
			}
			page, err := child.LayoutViewport(size.X, size.Y, zoom)
			if err != nil {
				return nil, false
			}
			page.ScrollTop, page.ScrollLeft = child.frameTop(n, page, size), child.frameLeft()
			_, sandbox := state.Attr(n, "sandbox")
			return page, !sandbox && !domframe.HasDataURL(n) && (child.Page.URL == p.Page.URL || weburl.SameOrigin(p.Page.URL, child.Page.URL))
		},
	}
	if p.SkipDistant && height > 0 {
		return p.skipDistant(page, computed), computed, nil
	}
	if old := p.before; old != nil && record == recordNone {
		p.before = nil
		// The new viewport is valid. The old page is no longer needed for
		// rollback, and the boxes carry their own copies of the styles.
		old.page.Styles = nil
		defer old.laid.Close()
		laid := old.laid.Relayout(page, old.from)
		if RelayoutCheck != nil {
			fresh := box.Layout(page)
			RelayoutCheck(reflect.DeepEqual(laid.Paint(p.Backgrounds), fresh.Paint(p.Backgrounds)), laid.Stats.Layouts, fresh.Stats.Layouts)
			fresh.Close()
		}
		return laid, computed, nil
	}
	if record == recordNone && p.render != nil {
		page.ProbeStyles = p.render.spare.Swap(nil)
	}
	return box.Layout(page), computed, nil
}

// selected reports whether a script selected anything.
func selected(root *html.Node) bool {
	for n := range root.Descendants() {
		if _, ok := state.Attr(n, state.HighlightMark); ok {
			return true
		}
		if _, ok := state.Attr(n, state.SelectionMark); ok {
			return true
		}
	}
	return false
}

// RelayoutCheck is for tests. It is told whether a layout that kept boxes of
// the one before paints as a fresh layout does, and how many boxes each laid out.
var RelayoutCheck func(same bool, laid, fresh int)

// followed is the layout of the page that a page was, with the node of that
// page that each of its own nodes was.
type followed struct {
	page *Prepared
	laid *box.Result
	from map[*html.Node]*html.Node
}

// Follow says that a page is what another became when its scripts changed
// it. From has the node of the old page for each node that this one still
// has. The next layout keeps what it can of the old page's, which is given up.
func (p *Prepared) Follow(old *Prepared, from map[*html.Node]*html.Node) {
	if old.Scripted && old.kept != nil {
		p.commands = old.commands
		p.before, old.kept = &followed{old, old.kept.laid, from}, nil
	}
}

// Forget lets go of the layout that is kept for the scripts' next change.
func (p *Prepared) Forget() {
	p.Rest()
	if p.before != nil {
		p.before.laid.Close()
		p.before = nil
	}
}

// Reuse measures with the boxes and styles that the last measurement was made
// of, which nothing it returned refers to. Only one can run at a time.
func (p *Prepared) Reuse(buffer *box.StyleBuffer) { p.probe = buffer }

// skipDistant lays out a page whose content-visibility: auto elements skip
// their contents unless they are near the viewport, hold the focus or have
// something in the top layer. All of them start skipped, and those that turn
// out to be near are laid out again in full, which can only push others away.
func (p *Prepared) skipDistant(page box.Page, computed styles.Map) *box.Result {
	idle := map[*html.Node]bool{}
	var revealed []*html.Node
	for n, c := range computed {
		if c.Skippable && !p.Shown[n] && !relevant(n) {
			if _, ok := state.Attr(n, state.RevealMark); ok {
				revealed = append(revealed, n)
			} else {
				idle[n] = true
			}
		}
	}
	if len(idle) == 0 && len(revealed) == 0 {
		return box.Layout(page)
	}
	// Chrome looks one and a half viewports beyond each edge.
	view := image.Rect(0, 0, page.Width, page.Height).Add(p.rootScroll())
	view = view.Inset(-page.Height * 3 / 2)
	page.Idle, p.idle = idle, idle
	nearby := func(n *html.Node, g map[*html.Node]box.Geometry) bool {
		// A box with nothing in it may have no height.
		at, ok := g[n]
		return ok && at.Bounds.Min.X <= view.Max.X && at.Bounds.Max.X >= view.Min.X && at.Bounds.Min.Y <= view.Max.Y && at.Bounds.Max.Y >= view.Min.Y
	}
	for range 4 {
		laid := box.Layout(page)
		g := laid.Geometry()
		near := false
		// A scroll into an auto subtree can put the viewport beyond
		// its placeholder. Check the expanded box once before skipping it.
		for _, n := range revealed {
			if !nearby(n, g) {
				idle[n] = true
				near = true
			}
		}
		revealed = nil
		for n := range idle {
			if nearby(n, g) {
				delete(idle, n)
				near = true
			}
		}
		if !near {
			return laid
		}
		laid.Close()
	}
	return box.Layout(page)
}

// relevant reports whether an element holds the focus or something in the top
// layer, which keeps its contents from being skipped.
func relevant(n *html.Node) bool {
	if _, ok := state.Attr(n, state.SelectionEdge); ok {
		return true
	}
	if _, ok := state.Attr(n, state.FocusWithinMark); ok {
		return true
	}
	for k := range n.Descendants() {
		if _, ok := state.Attr(k, state.SelectionMark); ok {
			return true
		}
		if _, ok := state.Attr(k, state.SelectionEdge); ok {
			return true
		}
		if k.Type == html.ElementNode && (state.Flagged(k, "modal") || state.Flagged(k, "popover-open") || state.Flagged(k, "view-transition-participant")) {
			return true
		}
	}
	return false
}

// rootScroll returns how far the page itself is scrolled.
func (p *Prepared) rootScroll() image.Point {
	id := 0
	for n := range p.root().Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		id++
		offset, moved := p.Scrolled[id]
		if !moved {
			offset, _ = state.Scrolled(n, 1)
		}
		return offset
	}
	return image.Point{}
}

// illustrate adds the picture behind the page, if it has one.
func (p *Prepared) illustrate(list *paint.List, computed styles.Map) {
	width := list.Bounds.Dx()
	if b := computed[p.BackgroundNode].Illustration; b != nil && p.Background != nil && b.Src == p.BackgroundSource {
		size := p.Background.Bounds().Size()
		w := size.X
		if b.Width.Set && !b.Width.Auto {
			w = b.Width.Pixels(width)
		}
		h := w * size.Y / size.X
		x, y := 0, 0
		if b.Right.Set {
			x = width - w - b.Right.Pixels(width)
		}
		if b.Bottom.Set {
			y = list.Bounds.Dy() - h - b.Bottom.Pixels(list.Bounds.Dy())
		}
		if w > 0 && h > 0 {
			list.Commands = slices.Insert(list.Commands, 1, paint.Command{Bounds: image.Rect(x, y, x+w, y+h), Image: p.Background})
		}
	}
}

// ComputeStyles measures query containers once before resolving conditional
// rules. Use a copy with the initial styles so the probe cannot recurse.
func (p *Prepared) ComputeStyles(width int) (styles.Map, []styles.FontRule) {
	return p.computeStyles(width, new(styles.RenderCache))
}

// Share parsing only while measuring containers. The retained viewport
// needs the compiled rules, not the entire source of every sheet.
func (p *Prepared) computeStyles(width int, cache *styles.RenderCache) (styles.Map, []styles.FontRule) {
	root := p.root()
	compute := func(metrics map[*html.Node]styles.ContainerMetrics) (styles.Map, []styles.FontRule) {
		if p.render != nil {
			return p.render.compute(cache, root, p.Sheets, width, p.ViewportHeight, metrics, p.Fonts)
		}
		return styles.ComputeViewport(root, p.Sheets, width, p.ViewportHeight, metrics, p.Fonts)
	}
	base, rules := compute(nil)
	defer cache.EndProbe()
	// A container probe returns only numbers. Its working styles can be
	// overwritten by the next probe, even if it visits different nodes.
	probe := *p
	probe.probe = new(box.StyleBuffer)
	measured := false
	for metrics := range probe.ContainerProbes(width, &base) {
		measured = true
		if changed, ok := cache.RestyleContainers(base, metrics); !ok {
			base, rules = compute(metrics)
		} else if !changed {
			break
		}
	}
	if cache.Initial && p.render != nil && measured {
		p.render.spare.Store(probe.probe)
	}
	if p.render != nil && p.render.motion != nil {
		p.render.motion.Commit()
	}
	return base, rules
}

// ContainerProbes yields changed measurements until nested queries settle.
// The caller may replace the style map between passes or stop when unchanged.
func (p *Prepared) ContainerProbes(width int, base *styles.Map) iter.Seq[map[*html.Node]styles.ContainerMetrics] {
	return func(yield func(map[*html.Node]styles.ContainerMetrics) bool) {
		// Each cascade can propagate a change down one more level. Large
		// documents keep a three-pass budget.
		limit := max(3, min(64, 100_000/max(1, len(*base))))
		var last map[*html.Node]styles.ContainerMetrics
		for range limit {
			metrics := p.ContainerMetrics(width, *base)
			if len(metrics) == 0 || maps.Equal(metrics, last) {
				return
			}
			last = metrics
			if !yield(metrics) || !needsContainerPass(*base, metrics) {
				return
			}
		}
	}
}

// NestedContainers reports whether any container is inside another.
func NestedContainers(metrics map[*html.Node]styles.ContainerMetrics) bool {
	for n := range metrics {
		for above := range n.Ancestors() {
			if _, ok := metrics[above]; ok {
				return true
			}
		}
	}
	return false
}

// needsContainerPass reports whether another layout can change nested queries.
func needsContainerPass(base styles.Map, metrics map[*html.Node]styles.ContainerMetrics) bool {
	return NestedContainers(metrics) || revealedContainer(base, metrics)
}

// A query may have made a nested container visible for the first time.
// It won't appear in the previous layout's measurements yet.
func revealedContainer(base styles.Map, metrics map[*html.Node]styles.ContainerMetrics) bool {
	for n := range base {
		if !base[n].SizeContainer && !base[n].AnchorContainer && !base[n].StateContainer && !base[n].SelfScrollTimeline {
			continue
		}
		if _, measured := metrics[n]; measured || base[n].Display == styles.None {
			continue
		}
		for up := range n.Ancestors() {
			if _, measured := metrics[up]; measured {
				return true
			}
		}
	}
	return false
}

// ContainerMetrics measures query containers using the first cascade. The
// supplied styles must match the viewport and may be updated by font binding.
func (p *Prepared) ContainerMetrics(width int, base styles.Map) map[*html.Node]styles.ContainerMetrics {
	for _, c := range base {
		if !c.SizeContainer && !c.SelfScrollTimeline && !c.AnchorContainer && !c.StateContainer {
			continue
		}
		// Measure the containers with the styles found so far.
		p := *p
		p.Width, p.Styles = width, base
		p.Styles.BindFonts(p.Fonts)
		list, err := p.layoutViewport(width, p.ViewportHeight, 1, recordContainers)
		if err != nil {
			return nil
		}
		metrics := map[*html.Node]styles.ContainerMetrics{}
		var bases map[*html.Node]float64
		var geometry map[*html.Node]Geometry
		for _, layer := range []*paint.List{list, list.Fixed} {
			if layer == nil {
				continue
			}
			for _, b := range layer.Boxes {
				box := base[b.Node]
				if b.Content {
					continue
				}
				if b.PaddingBasis > 0 {
					if bases == nil {
						bases = map[*html.Node]float64{}
					}
					bases[b.Node] = b.PaddingBasis
				}
				if box.AnchorContainer || box.SizeContainer || box.SelfScrollTimeline || box.StateContainer {
					sized := box.SizeContainer && box.Display != styles.Inline && !box.Table && box.TablePart == "" && !box.TableCell &&
						(b.Node.Namespace != "svg" || b.Node.Data == "svg")
					if !sized && !box.SelfScrollTimeline && !box.AnchorContainer && !box.StateContainer {
						continue
					}
					// Queries and their units are of the size without any zoom.
					by := base.Magnified(b.Node)
					m := styles.ContainerMetrics{FloatBands: b.FloatBands, Inline: sized, Block: sized && box.BlockContainer, Vertical: box.Sideways}
					if v := b.AnchorValues; box.AnchorContainer && v != nil {
						m.Fallback, m.AnchorAxes = v.Fallback, v.AnchorAxes
					}
					if m.Block || sized && !m.Vertical {
						m.Width = b.Holds[0] / by
					}
					if m.Block || sized && m.Vertical {
						m.Height = b.Holds[1] / by
					}
					if (box.SelfScrollTimeline || box.StateContainer) && (box.ClipX || box.ClipY) {
						if geometry == nil {
							geometry = p.geometry(list, width, 0)
						}
						g := geometry[b.Node]
						m.ScrollableX = box.ClipX && g.Scroll.X > g.Client.Dx()
						m.ScrollableY = box.ClipY && g.Scroll.Y > g.Client.Dy()
					}
					metrics[b.Node] = m
				}
			}
		}
		// Only keep intrinsic bases of ancestors whose contents can
		// change as a result of a size query.
		if len(bases) > 0 {
			for n := range metrics {
				for up := range n.Ancestors() {
					basis := bases[up]
					if basis < 0 {
						break
					} // already visited this chain
					bases[up] = -1
					if basis > 0 {
						m := metrics[up]
						m.PaddingBasis = basis
						metrics[up] = m
					}
				}
			}
		}
		return metrics
	}
	return nil
}

// DisplaySnapshot binds a flat layout to this renderer's own document.
func (p *Prepared) DisplaySnapshot() paint.Snapshot {
	if p.HiddenNotice != nil || len(p.Frames) != 0 || p.Motion != nil && !math.IsInf(p.Motion.Wake(), 1) || len(p.Scrolled) != 0 {
		return paint.Snapshot{}
	}
	bg := make(map[string]image.Image, len(p.Backgrounds))
	for key, img := range p.Backgrounds {
		if key.Src == "" || bg[key.Src] != nil {
			return paint.Snapshot{}
		}
		bg[key.Src] = img
	}
	// The empty source is reserved for the built-in resize handle.
	bg[""] = decoration.ResizeGrip(nil, image.Rectangle{}).Image
	return paint.Snapshot{Root: p.Page.DOM, Backgrounds: bg, Font: func(n *html.Node) typography.Style {
		if n.Type == html.TextNode {
			n = n.Parent
		}
		return p.Styles[n].Style
	}, Images: p.Images, Link: p.resolveLinks(true)}
}
