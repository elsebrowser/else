package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"time"

	"github.com/elsebrowser/else/internal/dom/shadow"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/render/typography/webfont"
	"github.com/elsebrowser/else/internal/script/protocol"

	"github.com/hajimehoshi/ekuma"
	"golang.org/x/net/html"
)

// Session is a page whose scripts have started. The page is still theirs, so
// it is shown from copies.
type Session struct {
	cookieAttempted bool
	frameDue        bool

	vm         ekuma.VM
	parentLink *frameLink
	popups     map[*ekuma.Realm]*realm
	dom        *dom
	timers     timers
	fetches    fetchQueue
	modules    *moduleMap
	workers    workers
	report     func(error)
	console    func(protocol.Note)
	paused     bool // whether a trace has said that the timers stopped
	fetch      protocol.Fetch
	top        int        // how far down the reader last had the page
	pressed    bool       // whether the pointer was, when the page last heard
	holder     *frameLink // the foreign frame that it was pressed in, if any
}

// What an event sets off can go on for this long, and no page runs scripts
// for longer than that with nothing done to it.
const eventLife = 3 * time.Second

// What a page set off as it loaded can be a lot of work, much of it to fade in,
// and some pages wait a good while before they go on.
const loadLife = 60 * time.Second

// The page is shown, and hears of the reader, between turns. Work that takes
// longer than this is spread over several.
const turnSlice = 100 * time.Millisecond

// A turn that is behind runs for longer, as showing the page each time would
// only put it further behind. What the reader sets off waits its turn after
// what is already due.
const lateSlice = 500 * time.Millisecond

// Time that scripts spend behind doesn't count towards how long they can go on
// after an event, up to this long. Otherwise what a click sets off on a slow
// page could be left half done.
const lateLife = 30 * time.Second

// call runs one of the functions that dom.js and the others leave for the
// host. What the page throws is reported.
func (s *Session) call(ctx context.Context, name, src string) error {
	err := s.workers.page.tell(ctx, name, src)
	if err == nil || !scriptException(err) {
		return err
	}
	s.report(err)
	return nil
}

// animate ends the animations that are due to end soon. What follows one can
// start another, though not for ever.
func (s *Session) animate(ctx context.Context) error {
	d := s.dom
	before := d.motion.Now
	for i := range maxAnimations {
		// A live page can continue a chain of animation events on the next
		// frame. Don't spend a full event budget rediscovering them.
		if d.window.Live && !s.timers.slice.IsZero() && time.Now().After(s.timers.slice) {
			if i == 0 || d.told || before != d.motion.Now {
				d.frames = true
			}
			return nil
		}
		before, d.told = d.motion.Now, false
		if err := s.call(ctx, "animate.js", "host.findAnimations()"); err != nil {
			return err
		}
		if err := s.call(ctx, "animate.js", "host.deliverAnimations()"); err != nil {
			return err
		}
		if err := s.timers.run(ctx, &s.fetches, s.fetch, s.report, s.workerThrew); err != nil {
			return err
		}
	}
	return nil
}

// settle writes what only the scripts know of into the document.
func (s *Session) settle(ctx context.Context) error {
	if err := s.workers.page.tell(ctx, "animate.js", "host.deliverAnimations.finish()"); err != nil {
		return err
	}
	if err := s.workers.page.tell(ctx, "range.js", "host.keepSelection()"); err != nil {
		return err
	}
	return s.workers.page.tell(ctx, "frames.js", "host.keepFrames()")
}

// FramePending reports whether the renderer should keep the last snapshot
// until the next turn finishes this frame.
func (s *Session) FramePending() bool { return s.frameDue }

// Page is a copy of the document as it is to be laid out, with the scripts'
// node for each of its own.
func (s *Session) Page(ctx context.Context) (*html.Node, map[*html.Node]*html.Node, error) {
	if err := s.settle(ctx); err != nil {
		return nil, nil, err
	}
	root, from := s.dom.snapshot()
	return root, from, s.workers.page.tell(ctx, "animate.js", "host.resumeAnimations()")
}

// Turn tells the page of an event and runs what comes of it. The target is a
// node of the scripts' document, or nil.
// Used has a node of the scripts' document for each control that the event
// says was used, or nil.
func (s *Session) Turn(ctx context.Context, event protocol.Event, target *html.Node, used ...*html.Node) (protocol.Turn, error) {
	var turn protocol.Turn
	d := s.dom
	// The first turn is for what the page set off as it loaded.
	if s.timers.until.IsZero() {
		s.timers.extend(loadLife)
	} else if until := s.timers.until; !event.Tick {
		s.timers.extend(eventLife)
		if until.After(s.timers.until) {
			s.timers.until = until
		}
	}
	started := time.Now()
	s.timers.slice = started.Add(turnSlice)
	input := event.Clicked || event.Pressed || len(event.Keys) != 0 || len(event.Uses) != 0
	if event.CookieCheck && !input {
		if err := s.checkConsent(ctx, &turn); err != nil {
			return turn, err
		}
	}
	if len(event.Images) > 0 || len(event.Fonts) > 0 || len(event.Shapes) > 0 {
		d.loaded(event.Images, event.Fonts)
		for src := range event.Images {
			delete(d.window.CanvasSources, src)
			if doc := event.CanvasSources[src]; doc != nil {
				if d.window.CanvasSources == nil {
					d.window.CanvasSources = make(protocol.CanvasSources)
				}
				d.window.CanvasSources[src] = doc
			}
		}
		for address, shape := range event.Shapes {
			if d.window.Shapes == nil {
				d.window.Shapes = map[string]*protocol.Shape{}
			}
			if len(d.window.Shapes) < protocol.MaxImages {
				d.window.Shapes[address] = shape
			}
		}
	}
	if len(event.Images) > 0 {
		if err := s.call(ctx, "event.js", "host.settleImages()"); err != nil {
			return turn, err
		}
	}
	if s.timers.late(lateSlice) {
		s.timers.slice = started.Add(lateSlice)
		s.timers.prolong(eventLife, lateLife)
	}
	if !event.Tick {
		if err := s.call(ctx, "animate.js", "host.allowAnimations()"); err != nil {
			return turn, err
		}
	}
	if event.Top != s.top {
		s.top = event.Top
		if err := s.call(ctx, "event.js", fmt.Sprintf("host.deliverScroll(%d)", event.Top)); err != nil {
			return turn, err
		}
	}
	if !event.Tick {
		id := 0
		if target != nil && d.root(target) == d.nodes[1] {
			id = d.id(target)
		}
		began := !s.pressed
		pointer, over, err := s.aimPointer(event, target)
		if err != nil {
			return turn, err
		}
		inFrame := over != nil && began && (event.Pressed || event.Clicked)
		source := fmt.Sprintf("host.deliverPointer(%d, %d, %d, %t, %t, %t, %t)", id, pointer.X, pointer.Y, pointer.Pressed, pointer.Clicked, over != nil, inFrame)
		if pointer.Clicked && id != 0 {
			d.click = &turn
		}
		prevented, err := s.workers.page.ask(ctx, "event.js", source)
		d.click = nil
		if err != nil {
			if !scriptException(err) {
				return turn, err
			}
			s.report(err)
		} else {
			turn.Prevented = prevented.Type() == ekuma.TypeBoolean && prevented.Bool()
		}
		// What is clicked in a frame is no click on the page around it.
		turn.Prevented = turn.Prevented || event.Clicked && !pointer.Clicked
	}
	for i, u := range event.Uses[:min(len(event.Uses), len(used), protocol.MaxUses)] {
		n := used[i]
		if n == nil || d.root(n) != d.nodes[1] || u.Value != nil && len(*u.Value) > protocol.MaxValue {
			continue
		}
		value := []byte("null")
		if u.Value != nil {
			var err error
			if value, err = json.Marshal(*u.Value); err != nil {
				continue
			}
		}
		selected := []byte("null")
		if u.Selected != nil {
			var err error
			if selected, err = json.Marshal(*u.Selected); err != nil {
				continue
			}
		}
		source := fmt.Sprintf("host.deliverUse(%d, %s, %t, %s)", d.id(n), value, u.Clicked, selected)
		prevented, err := s.workers.page.ask(ctx, "event.js", source)
		if err != nil {
			if !scriptException(err) {
				return turn, err
			}
			s.report(err)
		} else if prevented.Type() == ekuma.TypeBoolean && prevented.Bool() {
			turn.Prevented = true
		}
	}
	for _, k := range event.Keys[:min(len(event.Keys), protocol.MaxKeys)] {
		if k.Key == "" || len(k.Key) > protocol.MaxKey {
			continue
		}
		name, err := json.Marshal(k.Key)
		if err != nil {
			continue
		}
		if err := s.call(ctx, "event.js", fmt.Sprintf("host.deliverKey(%s, %t, %t, %t, %t)", name, k.Shift, k.Control, k.Alt, k.Meta)); err != nil {
			return turn, err
		}
	}
	if !s.frameDue {
		if err := s.timers.run(ctx, &s.fetches, s.fetch, s.report, s.workerThrew); err != nil {
			return turn, err
		}
	}
	framesWake, err := s.runFrames(ctx, event, &turn)
	if err != nil {
		return turn, err
	}
	// An automatic turn can spend its slice on loaded images or a single
	// timer. Leave the viewport callbacks and their snapshot together for
	// the next turn, ahead of any other overdue timers.
	if !s.frameDue && d.window.Live && s.parentLink == nil && !input &&
		(event.Tick || len(event.Images) > 0) && time.Now().After(s.timers.slice) {
		if wake := s.timers.wake(true); wake > 0 {
			s.frameDue = true
			turn.Wake = wake.Seconds()
			return turn, nil
		}
	}
	d.frames = false
	for _, call := range []string{"host.deliverSlots()", "host.prepareFrame()", "host.deliverFrame()", "host.deliverResize()", "host.deliverIntersections()"} {
		if err := s.call(ctx, "viewport.js", call); err != nil {
			return turn, err
		}
	}
	if err := s.modules.inserted(ctx, d, s.report, false); err != nil {
		return turn, err
	}
	if s.frameDue {
		// Animation processing also drains timers. Give it a fresh turn.
		s.frameDue = false
		d.frames = true
	} else if err := s.animate(ctx); err != nil {
		return turn, err
	}
	turn.Wake = s.timers.wake(d.frames).Seconds()
	if framesWake > 0 && (turn.Wake == 0 || framesWake < turn.Wake) {
		turn.Wake = framesWake
	}
	if turn.Wake == 0 && d.window.TraceAPIs && s.console != nil && !s.paused && (d.frames || len(s.timers.pending) > 0) {
		s.paused = true
		s.console(protocol.Note{Level: "debug", Text: "[Else] The page's timers and frames are paused until its next event."})
	}
	// The reader's page follows where the scripts have scrolled theirs.
	if s.scrolled() != s.top {
		if err := s.call(ctx, "event.js", "host.deliverScrolled()"); err != nil {
			return turn, err
		}
		top := s.scrolled()
		s.top = top
		turn.Scroll = &top
	}
	return turn, nil
}

// loaded takes in pictures and fonts that have come since the page was last
// measured, so that it is measured with them from now on.
func (d *dom) loaded(images map[string]image.Point, fonts map[string]*content.Document) {
	for src, size := range images {
		if d.window.Images == nil {
			d.window.Images = map[string]image.Point{}
		}
		if len(d.window.Images) < resource.MaxResourceRequests {
			d.window.Images[src] = size
		}
	}
	for address, doc := range fonts {
		if d.window.Fonts == nil {
			d.window.Fonts = map[string]*content.Document{}
		}
		if doc != nil && len(d.window.Fonts) < webfont.MaxPageFaces {
			d.window.Fonts[address] = doc
			delete(d.decoded, address)
		}
	}
	d.unplace()
	d.styles, d.highlights, d.glances = nil, nil, 0
}

// scrolled is how far down the scripts have the page.
func (s *Session) scrolled() int {
	for n := range s.dom.nodes[1].ChildNodes() {
		if n.Type == html.ElementNode {
			return max(scrolled(n).Y, 0)
		}
	}
	return 0
}

// Hovered is the scripts' node that the pointer is over.
func (s *Session) Hovered() *html.Node { return s.dom.hovered }

// Node is an element of the scripts' document for a node that Page gave. A
// shadow root stands for its host.
func (s *Session) Node(n *html.Node) *html.Node {
	if host := s.dom.hosts[n]; host != nil {
		return host
	}
	return n
}

func (d *dom) snapshotAttribute(n *html.Node, key string) bool {
	return key != state.HoverMark && key != state.ActiveMark && (key != state.ScrollMark || n.Parent != d.nodes[1])
}

// Advance settles handlers before checking for changes. Plain documents can
// compare directly against the last reply without copying or reindexing them.
func (s *Session) Advance(ctx context.Context, baseline *protocol.Baseline, nodes []*html.Node) ([]*html.Node, protocol.Tree, error) {
	if err := s.settle(ctx); err != nil {
		return nil, nil, err
	}
	d := s.dom
	root := d.nodes[1]
	var changes protocol.Tree
	if len(nodes) > 0 && !d.encodedIDs && len(d.templates) == 0 && len(d.shadows) == 0 &&
		len(d.edited) == 0 && len(d.blobImages) == 0 && len(d.canvases) == 0 && len(d.challenges) == 0 &&
		d.adoptedSheets[root] == "" && d.animations[root] == "" && d.registered == "" &&
		baseline.Matches(root, nodes, d.snapshotAttribute) {
		changes = protocol.Tree{{Count: len(nodes)}}
	} else {
		copy, from := d.snapshot()
		changes, nodes = baseline.Advance(copy, from)
	}
	return nodes, changes, s.workers.page.tell(ctx, "animate.js", "host.resumeAnimations()")
}

// snapshot copies the document as compose, restoreTemplates and decodeIDs
// would leave it.
func (d *dom) snapshot() (*html.Node, map[*html.Node]*html.Node) {
	from := make(map[*html.Node]*html.Node)
	templates := make(map[*html.Node]*html.Node)
	var copyOf func(src *html.Node) *html.Node
	copyOf = func(src *html.Node) *html.Node {
		dst := &html.Node{Type: src.Type, Data: src.Data, DataAtom: src.DataAtom, Namespace: src.Namespace}
		for _, a := range src.Attr {
			// The pointer is the renderer's to show.
			// So is how far the page is scrolled, though not its boxes.
			if d.snapshotAttribute(src, a.Key) {
				dst.Attr = append(dst.Attr, a)
			}
		}
		if data := d.blobImages[src]; data != "" {
			mark(dst, "src", data, true)
		}
		if bitmap := d.canvases[src]; bitmap != nil {
			mark(dst, state.CanvasMark, bitmap.encode(), true)
		}
		if link := d.challenges[src]; link != nil && link.current() {
			mark(dst, state.FrameMark, link.markup, link.markup != "")
		}
		from[dst] = src
		if f := d.templates[src]; f != nil {
			templates[dst] = f
		}
		if f := d.shadows[src]; f != nil {
			t := shadowTemplate()
			from[t] = f
			for c := range f.ChildNodes() {
				t.AppendChild(copyOf(c))
			}
			appendSheet(t, d.adoptedSheets[f])
			appendSheet(t, d.animations[f])
			dst.AppendChild(t)
		}
		for c := range src.ChildNodes() {
			dst.AppendChild(copyOf(c))
		}
		return dst
	}
	root := copyOf(d.nodes[1])
	d.inlineEdited(root)
	d.adoptDocument(root, d.adoptedSheets[d.nodes[1]])
	d.adoptDocument(root, d.animations[d.nodes[1]])
	if len(d.shadows) > 0 {
		shadow.Compose(root)
	}
	// A template in a template is found while the outer one is filled.
	for len(templates) > 0 {
		for dst, f := range templates {
			delete(templates, dst)
			for c := range f.ChildNodes() {
				dst.AppendChild(copyOf(c))
			}
		}
	}
	d.decodeIDs(root)
	return root, from
}
