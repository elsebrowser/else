package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/dom/formstate"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/render/graphics"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/script/protocol"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// live is a page whose scripts are still running in their own process. Only
// the tree that they last sent says which element is which.
type live struct {
	tree    protocol.Tree
	nodes   []*xhtml.Node
	places  map[*xhtml.Node]int
	over    *xhtml.Node // what they know the pointer to be on
	pressed bool
	at      image.Point // where they know it to be in a frame
	top     int         // how far down they know the page to be
	wake    float64     // when a timer is due in the reader's time, or 0
	openTab string
	scroll  *int // where they have scrolled the page to, until the reader is told
	// What they have been told has loaded: the sizes of pictures by the address
	// their elements give, and fonts by address. Seen and requests say when
	// there may be more to tell.
	images      map[string]image.Point
	canvasBytes int
	fonts       map[string]bool
	shapes      map[string]bool
	seen        *layout.Prepared
	requests    int
}

// loaded adds to an event the pictures and fonts that have loaded since the
// scripts were last told, so that they measure the page as it is shown. It
// returns whether there is more than one event holds.
func (e *engine) loaded(s *live, event *protocol.Event) (more bool) {
	if s.seen == e.prepared && s.requests == e.scripts.requests {
		return false
	}
	s.seen, s.requests = e.prepared, e.scripts.requests
	size := 0
	for n, img := range e.prepared.Images {
		src, _ := state.Attr(n, "src")
		if embedded := html.Embedded(n); embedded != "" {
			src = embedded
		}
		if src == "" || img == nil || s.images[src] == img.Bounds().Size() {
			continue
		}
		if size += len(src); len(event.Images) == protocol.MaxImages || size > 64<<10 {
			more = true
			break
		}
		if s.images == nil {
			s.images, event.Images = map[string]image.Point{}, map[string]image.Point{}
		} else if event.Images == nil {
			event.Images = map[string]image.Point{}
		}
		s.images[src], event.Images[src] = img.Bounds().Size(), img.Bounds().Size()
		if u := e.prepared.ImageURLs[n]; u != nil && n.DataAtom == atom.Img {
			remaining := protocol.MaxCanvasBytes - s.canvasBytes
			event.CanvasSources.Add(e.prepared.Page.URL, u, e.scripts.cache[resourceKey{resource.Image, u.String()}], src, &remaining)
			s.canvasBytes = protocol.MaxCanvasBytes - remaining
		}
	}
	for key, doc := range e.scripts.cache {
		if key.kind != resource.Font || doc == nil || s.fonts[key.url] || len(doc.Body) > protocol.MaxFont {
			continue
		}
		if event.Fonts != nil {
			more = true
			break
		}
		if s.fonts == nil {
			s.fonts = map[string]bool{}
		}
		s.fonts[key.url] = true
		event.Fonts = map[string]*content.Document{key.url: {MediaType: doc.MediaType, Body: doc.Body}}
	}
	for source, img := range e.prepared.Shapes {
		if img == nil || !e.prepared.Shaped(source) {
			continue
		}
		u := graphics.SourceURL(source, e.prepared.Sheets, e.prepared.Page.BaseURL, e.prepared.Page.Upgrade)
		if u == nil || s.shapes[u.String()] || len(u.String()) > 64<<10 {
			continue
		}
		if event.Shapes != nil {
			more = true
			break
		}
		if s.shapes == nil {
			s.shapes = map[string]bool{}
		}
		s.shapes[u.String()] = true
		event.Shapes = map[string]*protocol.Shape{u.String(): protocol.NewShape(img)}
	}
	if more {
		s.seen = nil
	}
	return more
}

func follow(tree protocol.Tree, root *xhtml.Node) *live {
	s := &live{tree: tree, nodes: make([]*xhtml.Node, 0, len(tree)), places: make(map[*xhtml.Node]int, len(tree))}
	for n := range root.Descendants() {
		// The tree keeps what the page had, and the renderer marks elements.
		n.Attr = slices.Clone(n.Attr)
		s.places[n] = len(s.nodes)
		s.nodes = append(s.nodes, n)
	}
	return s
}

// known is the nearest element that the scripts have too.
func (s *live) known(n *xhtml.Node) *xhtml.Node {
	for ; n != nil; n = n.Parent {
		if _, ok := s.places[n]; ok && n.Type == xhtml.ElementNode {
			break
		}
	}
	return n
}

// tell lets the page's scripts know what the pointer did, or that a timer is
// due, and shows what they change. It returns whether they dealt with a click,
// what to log of it, and the elements that the next frame has to style again.
func (e *engine) tell(r request, at layout.Pointer) (prevented bool, told string, edited []style.Restyle) {
	s := e.live
	event := protocol.Event{Target: -1, Pressed: at.Pressed, Clicked: r.Pointer != nil && r.Pointer.Clicked, Top: r.Top}
	for _, k := range r.Keys[:min(len(r.Keys), protocol.MaxKeys)] {
		if k.Key != "" && len(k.Key) <= protocol.MaxKey {
			event.Keys = append(event.Keys, protocol.Key{Key: k.Key, Shift: k.Shift, Control: k.Control, Alt: k.Alt, Meta: k.Meta})
		}
	}
	target := s.known(layout.Over(e.list, at))
	if r.Pointer != nil {
		event.X, event.Y = at.Page.X, at.Page.Y-r.Top
	}
	if target != nil {
		event.Target = s.places[target]
	}
	if d := e.prepared.Controls; d != nil && len(r.Uses) > 0 {
		controls := make(map[int]*xhtml.Node, len(d.Index))
		for n, id := range d.Index {
			controls[id] = n
		}
		for _, u := range r.Uses[:min(len(r.Uses), protocol.MaxUses)] {
			place, ok := s.places[controls[u.ID]]
			if !ok || u.Value != nil && len(*u.Value) > protocol.MaxValue || u.Selected != nil && len(*u.Selected) > forms.MaxOptions {
				continue
			}
			event.Uses = append(event.Uses, protocol.Use{Target: place, Value: u.Value, Clicked: u.Clicked, Selected: u.Selected})
		}
	}
	// Only the page in a frame knows what is under the pointer there.
	inside := image.Point{}
	if at.Pressed || s.pressed || target != nil && target.DataAtom == atom.Iframe {
		inside = image.Pt(event.X, event.Y)
	}
	more := e.loaded(s, &event)
	event.CookieCheck = e.checkConsent(r, event)
	if target == s.over && inside == s.at && at.Pressed == s.pressed && !event.Clicked && r.Top == s.top && len(event.Keys) == 0 && len(event.Uses) == 0 &&
		event.Images == nil && event.Fonts == nil && event.Shapes == nil {
		if !event.CookieCheck && (s.wake == 0 || r.Time < s.wake) {
			return false, "", nil
		}
		event.Tick = true
	}
	start, what := time.Now(), happened(s, event, target)
	turn, tree, from, err := e.scripts.turn(event, s.tree)
	if event.CookieCheck && (turn.CookieOutcome == "attempted" || turn.CookieOutcome == "rejected") {
		e.consent.outcome = turn.CookieOutcome
	}
	if tree != nil && !e.consent.stopped && e.consent.next == 0 && r.Time < e.consent.deadline && e.consent.tries < maxConsentChecks {
		e.consent.next = r.Time + 0.04
	}
	ran, change := time.Since(start), "nothing changed"
	if err == nil && tree != nil {
		e.scripts.clean = false
		change = "moved in place"
		var ok bool
		if edited, ok = s.edit(e.prepared, tree); ok {
			tree = nil
		} else if ok, err = e.change(r, tree, from); ok {
			change, tree = "changed in place", nil
		}
	}
	if err == nil && tree != nil {
		change = "page replaced"
		var root *xhtml.Node
		if root, err = tree.Document(); err == nil {
			was := s
			s = follow(tree, root)
			s.images, s.fonts, s.shapes, s.seen, s.requests = was.images, was.fonts, was.shapes, was.seen, was.requests
			// What is as it was keeps its layout.
			same := make(map[*xhtml.Node]*xhtml.Node, len(from))
			for i, place := range from {
				if place >= 0 && place < len(was.nodes) && i < len(s.nodes) && slices.Equal(tree[i].Attr, was.tree[place].Attr) {
					same[s.nodes[i]] = was.nodes[place]
				}
			}
			err = e.replace(r, root, same, s.node(turn.Over), at.Pressed)
		}
	}
	if err != nil {
		// The page stays as it was, without its scripts.
		e.scripts.lost(err)
		e.live = nil
		e.prepared.Scripted = false
		return false, what + ": the scripts have ended", nil
	}
	if total := time.Since(start); !event.Tick || total > slowEvent {
		if turn.Prevented {
			what += ", which the scripts dealt with"
		}
		told = fmt.Sprintf("%s: scripts took %d ms, %s in %d ms", what, ran.Milliseconds(), change, (total - ran).Milliseconds())
	}
	s.openTab, s.at = turn.OpenTab, inside
	s.over, s.pressed, s.top, s.wake, s.scroll = s.node(turn.Over), at.Pressed, r.Top, 0, turn.Scroll
	if turn.Scroll != nil {
		s.top = *turn.Scroll
	}
	if turn.Wake > 0 {
		s.wake = r.Time + turn.Wake
	}
	if more {
		// The rest of what has loaded goes with the next frame.
		s.wake = r.Time
	}
	e.live = s
	return turn.Prevented, told, edited
}

// slowEvent is how long a timer can take before it is logged.
const slowEvent = 250 * time.Millisecond

// happened describes an event for the log, without what was typed or chosen.
func happened(s *live, event protocol.Event, target *xhtml.Node) string {
	if event.Clicked {
		return "click on " + named(target)
	}
	if len(event.Uses) > 0 {
		use := event.Uses[0]
		if use.Clicked {
			return "click on control " + named(s.nodes[use.Target])
		}
		if use.Selected != nil {
			return "choice in " + named(s.nodes[use.Target])
		}
		return "typing in " + named(s.nodes[use.Target])
	}
	switch {
	case event.Tick:
		return "timer"
	case len(event.Keys) > 0:
		return "keys"
	case event.Images != nil || event.Fonts != nil || event.Shapes != nil:
		return "pictures or fonts loaded"
	case event.Top != s.top:
		return "scrolling"
	}
	return "pointer on " + named(target)
}

// named describes an element for the log.
func named(n *xhtml.Node) string {
	if n == nil {
		return "nothing"
	}
	name := n.Data
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == "id" && a.Val != "" {
			name += "#" + a.Val
		}
	}
	return strings.ToValidUTF8(name[:min(len(name), 80)], "")
}

// edit changes the page in place when scripts move or fade elements, or
// move focus without changing how the page looks.
func (s *live) edit(p *layout.Prepared, tree protocol.Tree) (out []style.Restyle, ok bool) {
	if len(tree) != len(s.tree) {
		return nil, false
	}
	type change struct {
		n     *xhtml.Node
		style string
	}
	var changes []change
	var focus []int
	for i, now := range tree {
		was := s.tree[i]
		if now.Depth != was.Depth || now.Type != was.Type || now.Data != was.Data || now.Namespace != was.Namespace {
			return nil, false
		}
		if slices.Equal(now.Attr, was.Attr) {
			continue
		}
		old, from := unstyled(was.Attr)
		rest, to := unstyled(now.Attr)
		n := s.nodes[i]
		if !slices.Equal(old, rest) {
			// A press can focus a link before the click that edits the
			// page. Avoid rebuilding it twice when focus has no effect.
			if !slices.Equal(withoutFocus(was.Attr), withoutFocus(now.Attr)) {
				return nil, false
			}
			if !focusOnly(n) {
				return nil, false
			}
			focus = append(focus, i)
			continue
		}
		names, light := moves(n, from, to)
		if !light {
			return nil, false
		}
		again, inside := p.Restyled(n, from, to, names)
		if !inside {
			return nil, false
		}
		changes, out = append(changes, change{n, to}), append(out, again)
	}
	if len(focus) > 0 && p.UsesFocus() {
		return nil, false
	}
	for _, i := range focus {
		refocus(s.nodes[i], tree[i].Attr)
	}
	for _, c := range changes {
		c.n.Attr, _ = unstyled(c.n.Attr)
		if c.style != "" {
			c.n.Attr = append(c.n.Attr, xhtml.Attribute{Key: "style", Val: c.style})
		}
	}
	s.tree = tree
	return out, true
}

// focusOnly reports whether focus leaves an element as it is but for its marks.
// Editable text can lose its ellipsis.
func focusOnly(n *xhtml.Node) bool {
	_, editable := state.Attr(n, "contenteditable")
	return !editable && !formstate.TextField(n)
}

// refocus gives an element new marks for focus, and keeps the renderer's own for
// the pointer.
func refocus(n *xhtml.Node, attrs []xhtml.Attribute) {
	n.Attr = withoutFocus(n.Attr)
	for _, a := range attrs {
		if plainFocus(a) {
			n.Attr = append(n.Attr, a)
		}
	}
}

// A visible focus ring affects paint even without any rules.
func plainFocus(a xhtml.Attribute) bool {
	return a.Namespace == "" && a.Val == "" && (a.Key == state.FocusMark || a.Key == state.FocusWithinMark)
}

func focusMarks(attrs []xhtml.Attribute) []xhtml.Attribute {
	return slices.DeleteFunc(slices.Clone(attrs), func(a xhtml.Attribute) bool { return !plainFocus(a) })
}

func withoutFocus(attrs []xhtml.Attribute) []xhtml.Attribute {
	return slices.DeleteFunc(slices.Clone(attrs), plainFocus)
}

// unstyled returns attributes without the style, and that.
func unstyled(attr []xhtml.Attribute) (rest []xhtml.Attribute, text string) {
	i := slices.IndexFunc(attr, func(a xhtml.Attribute) bool { return a.Namespace == "" && a.Key == "style" })
	if i < 0 {
		return attr, ""
	}
	return slices.Concat(attr[:i], attr[i+1:]), attr[i].Val
}

// moves returns the properties that place or fade an element with either of two
// styles. It is false if the styles differ in others, which can need another
// image, or if they can change how an SVG inside is drawn.
func moves(n *xhtml.Node, from, to string) (names []string, ok bool) {
	if n.Type != xhtml.ElementNode || n.Namespace != "" {
		return nil, false
	}
	unseen := false
	others := func(text string) []parser.Declaration {
		return slices.DeleteFunc(parser.Declarations(text), func(d parser.Declaration) bool {
			switch d.Name {
			case "transform", "rotate":
				// It can show the back of the element.
				unseen = unseen || strings.Contains(d.Value, "rotate") || strings.Contains(d.Value, "matrix3d") || d.Name == "rotate"
			case "opacity":
				v, err := strconv.ParseFloat(strings.TrimSpace(d.Value), 64)
				unseen = unseen || err != nil || v <= 0
			case "translate", "scale", "transform-origin", "will-change", "top", "right", "bottom", "left", "width", "height":
			default:
				return false
			}
			names = append(names, d.Name)
			return true
		})
	}
	if !slices.Equal(others(from), others(to)) {
		return nil, false
	}
	// An SVG that can't be seen is drawn as an empty one.
	if unseen {
		for k := range n.Descendants() {
			if k.DataAtom == atom.Svg {
				return nil, false
			}
		}
	}
	return names, true
}

func (s *live) node(place int) *xhtml.Node {
	if place < 0 || place >= len(s.nodes) {
		return nil
	}
	return s.nodes[place]
}

// errNoScripts is for scripts that the supervisor has ended. It knows why.
var errNoScripts = errors.New("no scripts are running")

// lost keeps the reason that a page goes on without its scripts.
func (l *remoteLoader) lost(err error) {
	if text := err.Error(); !errors.Is(err, errNoScripts) {
		l.say("The page is shown without its scripts: " + text[:min(len(text), 500)])
	}
}

// skipped keeps the reason that one of the page's scripts isn't run.
func (l *remoteLoader) skipped(text string) {
	l.say("Script " + text[:min(len(text), 200)])
}

func (l *remoteLoader) say(line string) {
	if l.note != "" {
		line = "\n" + line
	}
	if line = strings.ToValidUTF8(line, ""); len(l.note)+len(line) <= protocol.MaxNote {
		l.note += line
	}
}

// turn sends an event to the scripts by way of the supervisor.
func (l *remoteLoader) turn(event protocol.Event, tree protocol.Tree) (protocol.Turn, protocol.Tree, []int, error) {
	data, err := json.Marshal(event)
	if err != nil {
		return protocol.Turn{}, nil, nil, err
	}
	if l.err = l.pipe.Send(rendererpipe.Message{Type: "event", Serial: l.serial}, data); l.err != nil {
		return protocol.Turn{}, nil, nil, l.err
	}
	reply, data, err := l.pipe.Receive(1024, protocol.MaxReply)
	if err != nil || reply.Type != "snapshot" || reply.Serial != l.serial {
		l.err = errors.New("invalid script reply")
		return protocol.Turn{}, nil, nil, l.err
	}
	if len(data) == 0 {
		return protocol.Turn{}, nil, nil, errNoScripts
	}
	return protocol.ExpandTurn(data, tree)
}

// replace shows the page with the document that its scripts have made of it.
// Same has the node of the old page for each node that is as it was. The old
// page is still there if there is an error.
func (e *engine) replace(r request, root *xhtml.Node, same map[*xhtml.Node]*xhtml.Node, over *xhtml.Node, pressed bool) error {
	if err := html.CheckTree(root); err != nil {
		return err
	}
	for _, n := range slices.Collect(root.Descendants()) {
		if n.Namespace == "" && n.DataAtom == atom.Noscript && n.Parent != nil {
			n.Parent.RemoveChild(n)
		}
	}
	old, shown := e.prepared, e.shown
	page, err := html.FromTree(root, old.Page.URL, true)
	if err != nil {
		return err
	}
	page.Source, page.MediaType, page.BodyBytes = old.Page.Source, old.Page.MediaType, old.Page.BodyBytes
	page.FormActions, page.FromForm = old.Page.FormActions, old.Page.FromForm
	page.UserCSS = old.Page.UserCSS
	page.MetaPolicies = old.Page.MetaPolicies
	page.SetResponsePolicies(old.Page.ResponsePolicies)
	shown.Top, shown.Initial = r.Top, false
	var active *xhtml.Node
	if pressed {
		active = over
	}
	layout.MarkPointer(over, active)
	var filter graphics.MediaFilter
	if !shown.DisableDomainBlocking {
		filter = e.scripts.check
	}
	prepared, resources, err := e.renderSession.PrepareRemote(context.Background(), e.scripts, &page, pageDisplay(shown), filter)
	if err != nil {
		return err
	}
	if shown.Native {
		if prepared.Controls, err = forms.Parse(&page); err != nil {
			return err
		}
	}
	prepared.Scripted = true
	prepared.PointerAt(over, active)
	prepared.Follow(old, same)
	list, was := e.list, e.pageResources
	e.prepared, e.pageResources, e.list, e.nodes = prepared, resources, nil, nil
	if err := e.prepareLayout(shown); err != nil {
		prepared.Forget()
		e.prepared, e.pageResources, e.list = old, was, list
		return err
	}
	old.Forget()
	// Its animations go on from where they were.
	e.clock.page = prepared
	return nil
}
