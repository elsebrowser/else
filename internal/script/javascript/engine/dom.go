package engine

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/fontface"
	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/formstate"
	"github.com/elsebrowser/else/internal/dom/shadow"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/render/box"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/typography"
	"github.com/elsebrowser/else/internal/script/protocol"

	"github.com/hajimehoshi/ekuma"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Handles remain stable when nodes move or detach. Only this worker owns
// the copied tree. Scripts never receive a Go pointer.
type dom struct {
	upgrade                                       weburl.Upgrade
	click                                         *protocol.Turn
	console                                       func(protocol.Note)
	warned                                        map[string]bool
	traced                                        int // lines of a trace
	framesTraced                                  map[*html.Node]string
	pendingImages                                 map[*html.Node]string
	videoSizes                                    map[*html.Node]image.Point
	blobImages                                    map[*html.Node]string
	imageKeys                                     map[string]string // of window.Images, by whole address
	imagesKeyed                                   int
	canvases                                      map[*html.Node]*canvasBitmap
	hiddenFrame                                   bool // the embedding element has no box
	scrollPositions, lastPositions, nextPositions map[*html.Node]positionChoice

	pendingPositionFrame bool // a rendered frame still needs its first layout
	viewportOffsetValid  bool // the renderer supplied the page offset and geometry is still valid
	scrolling            bool
	topLayerOrder        int

	hits             *layout.Hits // where the pointer is on what, once a script has asked
	encodedIDs       bool
	prefixes         map[named]string
	qualify          bool       // whether copies have their names written out with prefixes
	script           *html.Node // the classic script being run
	hasDefinitions   bool
	resumed          []*html.Node // roots restored by the parser after a blocking script
	hovered          *html.Node   // what the input driver's pointer is over
	opaqueFrame      bool
	challenges       map[*html.Node]*frameLink
	cookies          protocol.Fetch
	nonces           map[*html.Node]string
	createdScripts   map[*html.Node]bool
	trustedText      map[*html.Node]string
	insertedScripts  []*html.Node
	writtenScripts   []*html.Node
	shadows          map[*html.Node]*html.Node
	adoptedSheets    map[*html.Node]string
	scratch          *box.StyleBuffer       // what the last layout was made of, for the next
	framed           map[*html.Node]*framed // the documents in frames, by root
	outer            *dom                   // the page, for a document in a frame
	animations       map[*html.Node]string  // rules for scripts' animations, only for the document sent
	registered       string                 // rules for the properties that scripts registered
	linkedBytes      int
	edited           map[string]string // the text of fetched sheets that scripts changed, by address
	templates, hosts map[*html.Node]*html.Node
	window           protocol.Window
	styles           style.Map
	pseudoStyles     *style.Compiled
	transitionImages map[*html.Node]map[string]style.TransitionImage
	containerSizes   map[*html.Node]style.ContainerMetrics
	highlights       map[string]style.Map // by pseudo-element, once asked for
	sheetCache       parser.SheetCache
	decoded          map[string]*typography.WebFont // by address, nil for one that failed
	fontDataSize     int                            // bytes of the fonts that scripts made
	fontBytes        int                            // left for decoding more
	cascade          *style.Compiled
	motion           *style.Motion
	sized            map[*html.Node]layout.Geometry // boxes whose sizes are still right, if d.boxes is nil
	treeEdited       bool                           // rebuild the selector index after child edits
	restyled         []*html.Node                   // subtrees to restyle after pending edits
	unasked          bool                           // nothing asked about a container when the page was last styled whole
	faces            style.Fonts                    // the web fonts in styles
	contained        bool                           // styles depend on the sizes of containers
	pendingStyle     bool                           // first mutation after load needs a transition baseline
	settled          bool                           // the page has loaded, with its pictures
	glances          int                            // how often an element was styled alone since the page changed
	boxes            map[*html.Node]layout.Geometry
	// kept are the elements that content-visibility: auto wasn't skipping at
	// the last frame, which stay so until the next. reported is what each
	// has been told it is doing, in an event.
	kept, reported map[*html.Node]bool
	remembered     map[*html.Node]image.Point // logical content sizes, -1 for an untracked axis
	lockedScroll   map[*html.Node]image.Point // last scroll extent while contents are hidden
	anchorHolders  map[*html.Node]bool        // ancestors of anchors used from outside their subtree
	near           map[*html.Node]bool        // those that had reason to be shown at the last frame
	highlighted    []*html.Node
	selected       []*html.Node          // what is marked as selected
	marked         bool                  // a node has a mark for a scroll offset or a size
	clonable       map[*html.Node]string // host to shadow mode for clonable roots
	declared       []any                 // host, root and mode of each shadow root in the HTML
	tree           *html.Node
	copies         map[*html.Node]*html.Node // from a script's node to the view's
	originals      map[*html.Node]*html.Node
	nodes          []*html.Node
	ids            map[*html.Node]int
	documentIDs    map[string]*html.Node // nil when it and documentFrames are out of date
	documentFrames []*html.Node
	heard          []*html.Node // what listens for the events of animations
	base           *url.URL
	focus          *html.Node
	rests          map[*html.Node]rest
	frames         bool // A script is waiting for an animation frame.
	keeping        bool // A node is being moved without starting afresh.
	told           bool // whether the page has been sent an event of an animation or a transition
}

func newDOM(root *html.Node, w protocol.Window) *dom {
	if root == nil {
		root = &html.Node{Type: html.DocumentNode}
	}
	base, _ := url.Parse(w.Base)
	d := &dom{upgrade: csp.Parse(w.Policies).Upgrade(), window: w, nodes: []*html.Node{nil}, ids: map[*html.Node]int{}, base: base}
	d.nonces = make(map[*html.Node]string)
	if len(w.Policies) > 0 {
		for n := range root.Descendants() {
			if n.Type == html.ElementNode {
				d.hideNonce(n)
			}
		}
	}
	d.createdScripts = make(map[*html.Node]bool)
	if csp.Parse(w.Policies).RequiresTrustedTypes() {
		d.trustedText = make(map[*html.Node]string)
	}
	d.templates = make(map[*html.Node]*html.Node)
	d.hosts = make(map[*html.Node]*html.Node)
	d.shadows = make(map[*html.Node]*html.Node)
	d.adoptedSheets = make(map[*html.Node]string)
	d.animations = make(map[*html.Node]string)
	d.edited = make(map[string]string)
	d.motion = &style.Motion{Script: &style.Script{PositionChoice: d.previousChoice, Of: d.original, Played: map[*html.Node][]style.Played{}}}
	d.separateTemplates(root)
	d.id(root)
	d.attachDeclared(root)
	return d
}

// Keep the nonce available to scripts without exposing it to CSS selectors
// or markup serialization. The IDL property is independent of the attribute.
func (d *dom) hideNonce(n *html.Node) {
	for i, a := range n.Attr {
		if a.Namespace == "" && a.Key == "nonce" && a.Val != "" {
			if _, set := d.nonces[n]; !set {
				d.nonces[n] = a.Val
			}
			n.Attr[i].Val = ""
		}
	}
}

func (d *dom) nonce(n *html.Node) string {
	if value, ok := d.nonces[n]; ok {
		return value
	}
	value, _ := state.Attr(n, "nonce")
	return value
}

// maxRestyled is how many edited elements are styled again before it's likely
// to be quicker to style the whole page.
const maxRestyled = 256

func (d *dom) call(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
	if len(args) != 4 {
		return nil, errors.New("invalid DOM call")
	}
	n := d.node(args[1])
	if n == nil {
		return nil, errors.New("invalid node")
	}
	op, key := args[0].String(), args[2].String()
	if op == "pointer" && args[3].String() == "clear" {
		n = nil
	}
	if d.pendingStyle {
		if op == "pointer" && key == "hover" && d.unchangedHover(n) {
			return nil, nil
		}
		switch op {
		case "set", "removeAttr", "setText", "setHTML", "remove", "insert", "editSheet", "sheets", "shadow", "attachDeclared", "focus", "flag", "value", "pointer":
			d.pendingStyle = false
			if d.styles == nil {
				if _, _, err := d.computed(d.nodes[1], ""); err != nil {
					return nil, err
				}
			}
		}
	}
	switch op {
	case "openTab":
		switch {
		case !weburl.AllowedTab(key):
			d.warn("window.open() blocked. The destination is outside the cross-origin tab allowlist.")
		case d.click == nil:
			d.warn("window.open() blocked. A cross-origin tab requires a user click.")
		case d.click.OpenTab != "":
			d.warn("window.open() blocked. This click already opened a tab.")
		default:
			d.click.OpenTab = key
		}
		return nil, nil
	case "unsupportedTarget":
		d.warn("window.open() blocked. The requested browsing context is unsupported.")
		return nil, nil
	case "unsupportedContext":
		switch key {
		case "webgl", "experimental-webgl", "webgl2", "webgpu":
			d.warn("canvas.getContext() returned null. Else does not support " + key + ".")
		default:
			d.warn("canvas.getContext() returned null for an unsupported context type.")
		}
		return nil, nil
	case "blobImage":
		origin, err := url.Parse(d.window.URL)
		u, bad := url.Parse(key)
		if n.DataAtom != atom.Img || len(args[3].String()) > 4*content.MaxImagePixels || err != nil || bad != nil || u.Scheme != "blob" || !csp.Parse(d.window.Policies).Load(origin, u, "img-src", "default-src") {
			return false, nil
		}
		if d.blobImages == nil {
			d.blobImages = make(map[*html.Node]string)
		}
		d.blobImages[n] = sniffed(args[3].String())
		d.unplace()
		return true, nil
	case "decodeCanvas":
		if n.DataAtom == atom.Canvas {
			return d.decodeCanvas(n, args[2].Int(), args[3]), nil
		}
		return nil, nil
	case "canvasTainted":
		b := d.canvases[n]
		return b != nil && b.tainted, nil
	case "readCanvas":
		return n.DataAtom == atom.Canvas && d.readCanvas(n, key, args[3]), nil
	case "canvas":
		if n.DataAtom == atom.Canvas {
			return d.canvas(n, key, args[3].String()), nil
		}
		return nil, nil
	case "set", "removeAttr", "setText", "setHTML", "remove", "insert":
		// The JS bridge still delivers mutation records for identical writes.
		// Only the rendering caches can ignore them.
		attribute := op == "set" || op == "removeAttr"
		if attribute && !strings.HasPrefix(key, "{") {
			if n.Namespace == "" {
				key = syntax.ASCIILower(key)
			}
			if n.DataAtom == atom.Video && key == "src" {
				delete(d.videoSizes, n)
			}
			if n.DataAtom == atom.Img && (key == "src" || key == "srcset") {
				delete(d.blobImages, n)
			}
			if n.DataAtom == atom.Canvas && (key == "width" || key == "height") {
				delete(d.canvases, n)
			}
			input := n.DataAtom == atom.Input && (key == "type" || key == "value" || key == "checked")
			if (op == "removeAttr" && !strings.Contains(key, ":")) || key == "style" || input {
				i := slices.IndexFunc(n.Attr, func(a html.Attribute) bool { return a.Namespace == "" && a.Key == key })
				if op == "removeAttr" && i < 0 && len(d.prefixes) == 0 || op == "set" && i >= 0 && n.Attr[i].Val == args[3].String() {
					return nil, nil
				}
			}
		}
		// What leaves the document leaves the top layer.
		if op == "remove" {
			for c := range n.Descendants() {
				if c.Type == html.ElementNode && len(c.Attr) > 0 && topLayer(c) {
					mark(c, state.StateMark, "", false)
				}
			}
			if state.Flagged(n, "modal") || state.Flagged(n, "popover-open") {
				mark(n, state.StateMark, "", false)
			}
		}
		// An element loses focus when it is moved or leaves the document.
		if d.focus != nil && op != "set" && op != "removeAttr" {
			moved := d.node(args[2])
			for c := d.focus; c != nil && op == "insert"; c = c.Parent {
				if c == moved {
					if d.keeping {
						ring, _ := state.Attr(d.focus, state.FocusMark)
						defer d.setFocus(d.focus, ring)
						break
					}
					d.setFocus(nil, "")
					break
				}
			}
			defer func() {
				if d.focus != nil && d.focused() == nil {
					d.setFocus(nil, "")
				}
			}()
		}
		// Nothing under the pointer is left once it has gone.
		if d.hovered != nil && op != "set" && op != "removeAttr" {
			defer func() {
				if d.chain(d.hovered) == nil {
					d.setChain(nil, state.HoverMark)
					d.setChain(nil, state.ActiveMark)
					d.hovered = nil
				}
			}()
		}
		// Moving to another slot changes what the focus is within.
		if d.focus != nil && len(d.shadows) > 0 && (op == "set" || op == "removeAttr") && (key == "slot" || key == "name") {
			defer func() {
				ring, _ := state.Attr(d.focus, state.FocusMark)
				d.setFocus(d.focus, ring)
			}()
		}
		// Edits outside the document cannot change its geometry.
		root := d.root(n)
		source := root
		if op == "insert" {
			source = d.root(d.node(args[2]))
		}
		if f := d.framed[root]; f != nil {
			f.changed()
		}
		if f := d.framed[source]; source != root && f != nil {
			f.changed()
		}
		if (root != d.nodes[1] && source != d.nodes[1]) || key == "data-else-animation" {
			break // The rules for these are only in the document sent.
		}
		renames := strings.EqualFold(key, "id") || strings.HasPrefix(key, "{")
		if !attribute {
			// Scripts often look elements up between edits that move no IDs or frames.
			moved := n
			if op == "insert" {
				moved = d.node(args[2])
			}
			renames = op == "setHTML" || holdsNamed(moved)
		}
		if renames {
			d.documentIDs = nil
		}
		// A meta element can change the scheme that every media query sees.
		if d.tree == nil || n.DataAtom == atom.Meta {
			d.changed()
			break
		}
		if d.copies != nil {
			// Recompose for slot assignment and synthetic slot/template attributes.
			// Ordinary attributes can be mirrored after the edit lands.
			shown := d.copies[n]
			if !attribute || shown == nil || key == "slot" || strings.HasPrefix(key, "{") || n.DataAtom == atom.Slot || n.DataAtom == atom.Template {
				d.changed()
				break
			}
			defer func() { shown.Attr = slices.Clone(n.Attr) }()
		}
		if op == "setText" && d.localText(n, key) {
			d.unplace()
			d.highlights = nil
			break
		}
		if op == "insert" || op == "remove" {
			var from, to, child *html.Node
			if op == "remove" {
				from, child = n.Parent, n
			} else {
				child = d.node(args[2])
				if root == d.nodes[1] {
					to = n
				}
				if source == d.nodes[1] && child != nil {
					from = child.Parent
				}
			}
			if d.localChange(from, to, child) {
				if to == nil {
					defer func() {
						if child.Parent != from && d.styles != nil && !d.styles.Detach(child) {
							d.styles = nil
						}
					}()
				}
				break
			}
		}
		if !attribute || n.DataAtom == atom.Link || n.DataAtom == atom.Style {
			d.cascade = nil
		}
		switch strings.ToLower(key) {
		case "class", "id":
			defer func() {
				if d.cascade != nil && !d.cascade.Covers(n) {
					d.cascade = nil
				}
			}()
		}
		if attribute && d.styles != nil && d.cascade != nil && len(d.restyled) < maxRestyled && !strings.HasPrefix(key, "{") {
			from, _ := state.Attr(n, key)
			to := args[3].String()
			if op == "removeAttr" {
				to = ""
			}
			if n := d.cascade.RestyleRoot(d.shown(n), key, from, to); n != nil {
				if !slices.Contains(d.restyled, n) {
					d.restyled = append(d.restyled, n)
				}
				sizes := d.sized
				if d.boxes != nil {
					sizes = d.boxes
				}
				d.unplace()
				if key == "style" && sizes != nil && d.shifts(n, from, to) {
					d.sized = sizes
				}
				d.highlights = nil
				break
			}
		}
		d.unplace()
		d.styles, d.highlights, d.glances = nil, nil, 0
	case "focus":
		if key == "blur" {
			n = nil
		}
		// Focus and scrolling change relevance synchronously.
		d.kept, d.near = nil, nil
		d.setFocus(n, args[3].String())
		return d.focus != nil, nil
	case "highlights":
		return nil, d.paintHighlights(key)
	case "selection":
		return nil, d.selection(n, key, args[3].String())
	case "viewportOffsetValid":
		return d.viewportOffsetValid, nil
	case "scroll", "viewportScroll":
		from := slices.Clone(n.Attr)
		mark(n, state.ScrollMark, key+" "+args[3].String(), true)
		if f := d.framed[d.root(n)]; f != nil {
			d = f.dom
		}
		// The renderer already constrained the vertical offset. Only trust
		// it until an edit invalidates geometry or a script scrolls again.
		defer func() { d.viewportOffsetValid = op == "viewportScroll" && key == "0" }()
		d.marked = true
		if shown := d.shown(n); shown != nil && shown != n {
			mark(shown, state.ScrollMark, key+" "+args[3].String(), true)
		}
		if len(d.kept) > 0 {
			// Remeasure immediately, but retain proximity for ordered
			// visibility notifications at the next rendering step.
			d.kept = nil
		} else if d.scrollBoxes(n, &html.Node{Attr: from}) {
			return nil, nil
		}
		// Scrolling alone keeps the previous position as long as it fits.
		prior := d.scrollPositions
		if !d.scrolling {
			prior = d.nextPositions
		}
		d.unplace()
		d.scrollPositions = prior
		d.scrolling = true
		// A fixed anchor target can switch fallbacks on scroll. Its
		// descendants may then match a different anchored() condition.
		for node := range d.containerSizes {
			if d.styles[node].AnchorContainer {
				d.styles = nil
				break
			}
		}
		return nil, nil
	case "snap":
		var target *html.Node
		points, id, _ := strings.Cut(args[3].String(), ",")
		if i, err := strconv.Atoi(id); err == nil && i > 0 && i < len(d.nodes) {
			target = d.nodes[i]
		}
		return d.within(n).snap(n, key, points, target)
	case "resnap":
		return d.within(n).resnap(d.node(args[2]), d.node(args[3]))
	case "pointer":
		// The input driver's pointer is over an element, or presses it.
		if key == "active" {
			d.point(n, state.ActiveMark)
		} else {
			d.hovered = n
			d.point(n, state.HoverMark)
		}
		return nil, nil
	case "flag", "value":
		// State the tree does not hold, which selectors match.
		if op == "value" {
			mark(n, state.ValueMark, key, true)
		} else {
			// Remembering the default before setting a control's live
			// value need not change which elements match :default.
			check := key == "default-checked" || key == "dirty-checked"
			before := check && formstate.DefaultChecked(n)
			flags := strings.Fields(func() string { v, _ := state.Attr(n, state.StateMark); return v }())
			flags = slices.DeleteFunc(flags, func(f string) bool { return f == key })
			if args[3].String() != "" {
				flags = append(flags, key)
			}
			mark(n, state.StateMark, strings.Join(flags, " "), len(flags) > 0)
			if check && before == formstate.DefaultChecked(n) && d.copies == nil && d.root(n) == d.nodes[1] {
				return nil, nil
			}
			if (topLayerFlag(key) || key == "open" && n.Data == "select") && args[3].String() != "" {
				d.topLayerOrder++
				mark(n, state.TopLayerMark, strconv.Itoa(d.topLayerOrder), true)
			}
			if key == "popover-open" {
				source := d.node(args[3])
				id := ""
				if source != nil && source.Type == html.ElementNode {
					id = strconv.Itoa(d.id(source))
					mark(source, state.InvokerMark, id, true)
				}
				mark(n, state.PopoverSourceMark, id, id != "")
			}
			// Entering or leaving the top layer changes what focus is within.
			if d.focus != nil && topLayerFlag(key) {
				ring, _ := state.Attr(d.focus, state.FocusMark)
				d.setFocus(d.focus, ring)
			}
			if d.hovered != nil && topLayerFlag(key) {
				d.setChain(d.hovered, state.HoverMark)
			}
		}
		// Form state changes affect selector matches, not the stylesheet
		// index. Detached controls cannot change the page at all.
		if f := d.framed[d.root(n)]; f != nil {
			f.changed()
		} else if d.root(n) == d.nodes[1] {
			// Upgrading a custom element only changes :defined. Any edits
			// made by its constructor invalidate styles in their own right.
			if op == "flag" && key == "defined" && d.copies == nil && d.cascade != nil && !d.cascade.UsesDefined() {
				return nil, nil
			}
			// Sheet state changes which rules belong to the cascade.
			if d.copies != nil || op == "flag" && strings.HasPrefix(key, "sheet-") {
				d.changed()
			} else {
				d.unplace()
				d.styles, d.highlights, d.glances = nil, nil, 0
			}
		}
		return nil, nil
	case "flagged":
		return state.Flagged(n, key), nil
	case "validity":
		budget := 100_000
		problems, candidate := formstate.Validity(n, &budget)
		result := []any{candidate}
		for _, p := range problems {
			result = append(result, p)
		}
		return result, nil
	case "trustedTypes":
		return d.trustedText != nil, nil
	case "trustedPolicy":
		return csp.Parse(d.window.Policies).TrustedPolicy(key, args[3].Bool()), nil
	case "handlers":
		return !d.window.ScriptRestrictions.InlineHandlers && csp.Parse(d.window.Policies).Handlers(), nil
	case "driver":
		return d.window.Driver, nil
	case "hit":
		return d.within(n).hit(key)
	case "computed":
		return d.within(n).computedRows(n, key)
	case "unlaid":
		c, _, err := d.within(n).own(n, args[3].String())
		if err == nil && c.Detached() && c.Anchor != nil && (c.Anchor.QueriesProperty(key) || len(c.Anchor.Tries) > 0) {
			for i, prop := range [...]string{"top", "right", "bottom", "left", "width", "height"} {
				if key == prop {
					doc := d.within(n)
					boxes, err := doc.sizes(n, false)
					if err != nil {
						return nil, err
					}
					if v := boxes[doc.shown(n)].AnchorValues; v != nil {
						return v.Computed[i], nil
					}
					break
				}
			}
		}
		return c.Unlaid(key), err
	case "resolved":
		return d.within(n).resolved(n, key, args[3].String())
	case "variables":
		c, _, err := d.within(n).computed(n, key)
		return list(c.VariableNames()), err
	case "containerQuery":
		_, query := containerConditions(key)
		return query, nil
	case "matchContainer":
		return d.within(n).matchContainer(n, key)
	case "variableItems":
		c, _, err := d.within(n).own(n, "")
		return list(c.VariableItems(key, args[3].String())), err
	case "variable":
		return d.within(n).variable(n, key, args[3].String())
	case "used":
		return d.within(n).usedFor(n, key, args[3].String())
	case "selectionRun":
		doc := d.within(n)
		shown := doc.shown(n)
		if shown == nil || shown.Parent == nil {
			return key, nil
		}
		styles, err := doc.holdingStyles(n.Parent)
		if err != nil {
			return "", err
		}
		c := styles[shown.Parent]
		if c.TextTransform == "math-auto" && key != n.Data {
			return key, nil
		}
		inside := false
		if start := int(args[3].Int()); start > 0 {
			inside = style.EndsWordRun(n.Data[:byteOffset(n.Data, start)])
		} else if prev := n.PrevSibling; prev != nil && prev.Type == html.TextNode {
			inside = style.EndsWordRun(prev.Data)
		}
		text, _ := c.TransformRun(key, inside)
		return text, nil
	case "svgLength":
		doc := d.within(n)
		if doc.styles == nil || len(doc.restyled) > 0 {
			sheets, err := doc.sheets()
			if err != nil {
				return nil, err
			}
			doc.restyle(sheets)
		}
		shown := doc.shown(n)
		return style.SVGLength(shown, doc.styles[shown], doc.window.Width, doc.window.Height, doc.containerSizes, key, float64(args[3].Int())), nil
	case "svgGeometry":
		return d.within(n).svgGeometry(n, key, args[3].String())
	case "measure":
		return d.within(n).measure(n, key)
	}
	switch op {
	case "document":
		// Detached documents never enter the loader or the worker reply.
		if kind := args[3].String(); kind == "empty" {
			return d.id(&html.Node{Type: html.DocumentNode}), nil
		} else if kind == "xml" {
			root, err := d.parseXML(key)
			if err != nil {
				root = &html.Node{Type: html.DocumentNode}
				problem := d.newElement("http://www.mozilla.org/newlayout/xml/parsererror.xml", "parsererror")
				problem.AppendChild(&html.Node{Type: html.TextNode, Data: err.Error()})
				root.AppendChild(problem)
			}
			return d.id(root), nil
		}
		// Detached parser APIs treat noscript contents as ordinary markup.
		root, err := html.ParseWithOptions(strings.NewReader(key), html.ParseOptionEnableScripting(args[3].String() != "inert"))
		if err != nil {
			return nil, err
		}
		d.separateTemplates(root)
		return d.id(root), nil
	case "shadow":
		if d.shadows[n] != nil || !shadow.CanHost(n) {
			return nil, errors.New("invalid shadow host")
		}
		f := &html.Node{Type: fragmentNode}
		d.shadows[n], d.hosts[f] = f, n
		if key != "" {
			d.markClonable(n, key)
		}
		d.changed()
		return d.id(f), nil
	case "cookie", "setCookie":
		if d.cookies == nil || n != d.nodes[1] {
			if op == "setCookie" {
				d.warn("document.cookie write ignored. Cookies are disabled for this document.")
			}
			return "", nil
		}
		request := protocol.FetchRequest{Cookie: "get", Method: "GET"}
		if op == "setCookie" {
			if len(key) > 4096 {
				return "", nil
			}
			request.Cookie, request.Method, request.Body = "set", "POST", []byte(key)
		}
		if reply := d.cookies(request); reply != nil {
			return string(reply.Body), nil
		}
		return "", nil
	case "nonce":
		return d.nonce(n), nil
	case "setNonce":
		d.nonces[n] = key
		return nil, nil
	case "written":
		if d.script != nil && n.DataAtom == atom.Script && n.Namespace == "" && d.root(n) == d.nodes[1] {
			d.writtenScripts = append(d.writtenScripts, n)
		} else if n.DataAtom == atom.Script && n.Namespace == "" && d.frameOf(n) != nil {
			d.insertedScripts = append(d.insertedScripts, n)
		}
		return nil, nil
	case "script":
		if d.script == nil {
			return nil, nil
		}
		return d.id(d.script), nil
	case "declared":
		return d.declared, nil
	case "resumed":
		ids := []any{}
		for _, node := range d.resumed {
			ids = append(ids, d.id(node))
		}
		d.resumed = nil
		return ids, nil
	case "custom": // Shadow-including preorder, with a host's shadow tree before its light children.
		if key != "" {
			d.hasDefinitions = true
		}
		out := []any{}
		var walk func(*html.Node)
		walk = func(parent *html.Node) {
			if root := d.shadows[parent]; root != nil {
				walk(root)
			}
			for c := range parent.ChildNodes() {
				if c.Type != html.ElementNode {
					continue
				}
				if key == "" && strings.Contains(c.Data, "-") || key != "" && c.Data == key {
					out = append(out, d.id(c))
				}
				walk(c)
			}
		}
		walk(n)
		return out, nil
	case "attachDeclared": // those in HTML that a script gave an element
		d.declared = nil
		d.attachDeclared(n)
		d.tree = nil
		return d.declared, nil
	case "sheets":
		for _, text := range d.adoptedSheets {
			if text == key {
				key = text // Many shadow trees can share long sheets.
				break
			}
		}
		d.adoptedSheets[n] = key
		if f := d.framed[d.root(n)]; f != nil {
			f.changed()
		} else {
			d.changed()
		}
		return nil, nil
	case "clock":
		return d.tick(args[2].Float()), nil
	case "told":
		d.told = true
		return nil, nil
	case "keep":
		d.keeping = key != ""
		return nil, nil
	case "rendered":
		return d.within(n).rendered(n, key)
	case "played":
		return nil, d.within(n).play(n, key)
	case "turn":
		return nil, d.within(n).turn(n, key)
	case "timelineVisible":
		target := d.shown(d.node(args[3]))
		return d.styles[d.shown(n)].TimelineVisible(key, d.styles[target]), nil
	case "transitionImages":
		page := d.within(n)
		if key == "" {
			delete(page.transitionImages, n)
			return nil, nil
		}
		var images map[string]style.TransitionImage
		if err := json.Unmarshal([]byte(key), &images); err != nil {
			return nil, err
		}
		if page.transitionImages == nil {
			page.transitionImages = make(map[*html.Node]map[string]style.TransitionImage)
		}
		page.transitionImages[n] = images
		return nil, nil
	case "transitionTargets":
		page := d.within(n)
		if page.styles == nil || len(page.restyled) > 0 {
			sheets, err := page.sheets()
			if err != nil {
				return nil, err
			}
			page.restyle(sheets)
		}
		out := []any{}
		root := page.shown(n)
		if n.Type == html.DocumentNode {
			root = page.view()
		}
		// A nested scope owns its whole subtree, including the scope box.
		// Walk the flattened tree so display:contents still establishes a boundary.
		var visit func(*html.Node)
		visit = func(el *html.Node) {
			if el.Type == html.ElementNode {
				c := page.styles[el]
				if el != root && el.Parent.Type != html.DocumentNode &&
					(c.Declared("view-transition-scope") == "all" || state.Flagged(el, "active-view-transition")) {
					return
				}
				if name := c.Declared("view-transition-name"); name != "" && name != "none" {
					if original := page.original(el); original != nil {
						out = append(out, []any{d.id(original), name})
					}
				}
			}
			for child := range el.ChildNodes() {
				visit(child)
			}
		}
		if root != nil {
			visit(root)
		}
		return out, nil
	case "timelineTargets":
		return d.timelineTargets()
	case "transitionParts":
		out := []any{}
		if d.motion != nil {
			if len(d.restyled) > 0 {
				if _, _, err := d.computed(n, ""); err != nil {
					return nil, err
				}
			}
			d.motion.VisitTransitions(func(node *html.Node, pseudo string) { out = append(out, []any{d.id(node), pseudo}) })
		}
		return out, nil
	case "animated":
		return d.within(n).animated(n, key)
	case "hear":
		if !slices.Contains(d.heard, n) {
			d.heard = append(d.heard, n)
		}
		return nil, nil
	case "heard":
		out := []any{}
		for _, n := range d.heard {
			if d.root(n).Type == html.DocumentNode {
				parts, err := d.within(n).animated(n, key)
				if err != nil {
					return nil, err
				}
				out = append(out, parts...)
			}
		}
		return out, nil
	case "animationRows":
		return d.within(n).animationRows(n, key)
	case "turning":
		return d.within(n).turning(n, key)
	case "animations":
		d.animations[n] = key
		return nil, nil
	case "fragment":
		return d.id(&html.Node{Type: fragmentNode}), nil
	case "template":
		return d.id(d.templates[n]), nil
	case "comment":
		return d.id(&html.Node{Type: html.CommentNode, Data: key}), nil
	case "instruction":
		return d.id(&html.Node{Type: html.CommentNode, Namespace: instructionMark + args[3].String(), Data: key}), nil
	case "cdata":
		return d.id(&html.Node{Type: html.TextNode, Namespace: cdataMark, Data: key}), nil
	case "newDoctype":
		public, system, _ := strings.Cut(args[3].String(), "\x00")
		return d.id(&html.Node{Type: html.DoctypeNode, Data: key, Attr: []html.Attribute{{Key: "public", Val: public}, {Key: "system", Val: system}}}), nil
	case "target":
		return strings.TrimPrefix(n.Namespace, instructionMark), nil
	case "rootElement":
		return d.id(element(n)), nil
	case "xmlDoctype":
		_, xml := state.Attr(n, state.XMLDocument)
		return xml, nil
	case "implicitDoctype":
		_, implicit := state.Attr(n, state.ImplicitDoctype)
		return implicit, nil
	case "doctypeParts":
		public, _ := state.Attr(n, "public")
		system, _ := state.Attr(n, "system")
		return []any{n.Data, public, system}, nil
	case "element":
		el := d.newElement(args[3].String(), key)
		if el.DataAtom == atom.Script && el.Namespace == "" {
			d.createdScripts[el] = true
		}
		return d.id(el), nil
	case "prefix":
		if key != "" {
			d.setPrefix(named{n: n}, key)
		}
		return d.prefixes[named{n: n}], nil
	case "local":
		return n.Data, nil
	case "name":
		return d.tagged(n), nil
	case "xml":
		var b strings.Builder
		d.writeXML(&b, n, map[string]string{})
		return b.String(), nil
	case "replaceable":
		return d.refuse(n, d.node(args[2]), d.node(args[3]), true), nil
	case "register":
		return d.register(key, args[3].String())
	case "simplify":
		m, _, ok := value.ParseMath(key, true)
		if !ok {
			return "", nil
		}
		return m.Simplify(nil).Text(), nil
	case "transform":
		m, flat, ok := style.ReadTransform(key)
		if !ok {
			return nil, nil
		}
		out := make([]any, 0, 17)
		for i := range m {
			out = append(out, m[i%4*4+i/4]) // a column at a time
		}
		if flat {
			return append(out, 0), nil
		}
		return append(out, 1), nil
	case "insertable":
		return d.refuse(n, d.node(args[2]), d.node(args[3]), false), nil
	case "index":
		i := 0
		for c := n.PrevSibling; c != nil; c = c.PrevSibling {
			i++
		}
		return i, nil
	case "length":
		if n.Type == html.TextNode || n.Type == html.CommentNode {
			return utf16Length(n.Data), nil
		}
		i := 0
		for range n.ChildNodes() {
			i++
		}
		return i, nil
	case "top":
		return d.id(d.top(n)), nil
	case "order":
		return d.order(n, d.node(args[2]), args[3].String()), nil
	case "text":
		return d.id(&html.Node{Type: html.TextNode, Data: key}), nil
	case "elementClass":
		if n.Namespace == "" && n.DataAtom == 0 && !strings.Contains(n.Data, "-") {
			return "unknown", nil
		}
		return state.NamespaceURI(n.Namespace), nil
	case "deferredElements":
		var result []any
		var visit func(*html.Node, bool)
		visit = func(parent *html.Node, deferred bool) {
			for child := range parent.ChildNodes() {
				if child.Type != html.ElementNode {
					continue
				}
				_, own := state.Attr(child, "customelementregistry")
				if deferred || own {
					result = append(result, d.id(child))
				}
				visit(child, deferred || own)
			}
		}
		visit(n, false)
		return result, nil
	case "tag":
		if n.Type == html.ElementNode {
			if n.Namespace != "" {
				return d.tagged(n), nil
			}
			return strings.Map(func(r rune) rune {
				if r >= 'a' && r <= 'z' {
					return r - 'a' + 'A'
				}
				return r
			}, d.tagged(n)), nil
		}
		return "", nil
	case "namespace":
		return state.NamespaceURI(n.Namespace), nil
	case "clone":
		d.declared = nil
		copy := d.clone(n, key == "true")
		d.separateTemplates(copy)
		return []any{d.id(copy), d.declared}, nil
	case "type":
		switch n.Type {
		case fragmentNode:
			return 11, nil
		case html.DocumentNode:
			return 9, nil
		case html.TextNode:
			if n.Namespace == cdataMark {
				return 4, nil
			}
			return 3, nil
		case html.CommentNode:
			if strings.HasPrefix(n.Namespace, instructionMark) {
				return 7, nil
			}
			return 8, nil
		case html.DoctypeNode:
			return 10, nil
		}
		return 1, nil
	case "attributes":
		attrs := make([]any, 0, len(n.Attr))
		for _, a := range visible(n.Attr) {
			var space any
			if a.Namespace != "" {
				space = state.NamespaceURI(a.Namespace)
			}
			attrs = append(attrs, []any{d.attrName(n, a), a.Key, space, d.attrPrefix(n, a), a.Val})
		}
		return attrs, nil
	case "firstChild":
		return d.id(n.FirstChild), nil
	case "lastChild":
		return d.id(n.LastChild), nil
	case "firstElement":
		child := n.FirstChild
		for child != nil && child.Type != html.ElementNode {
			child = child.NextSibling
		}
		return d.id(child), nil
	case "lastElement":
		child := n.LastChild
		for child != nil && child.Type != html.ElementNode {
			child = child.PrevSibling
		}
		return d.id(child), nil
	case "elementCount":
		count := 0
		for child := range n.ChildNodes() {
			if child.Type == html.ElementNode {
				count++
			}
		}
		return count, nil
	case "next":
		return d.id(n.NextSibling), nil
	case "previous":
		return d.id(n.PrevSibling), nil
	case "root":
		for n.Parent != nil {
			n = n.Parent
		}
		return d.id(n), nil
	case "connected":
		return d.root(n).Type == html.DocumentNode, nil
	case "composedRoot":
		return d.id(d.root(n)), nil
	case "equal":
		return d.equalNodes(n, d.node(args[2])), nil
	case "contains":
		for c := d.node(args[2]); c != nil; c = c.Parent {
			if c == n {
				return true, nil
			}
		}
		return false, nil
	case "byTag", "byTagNS", "byClass":
		return d.collection(n, op, key), nil
	case "parent":
		return d.id(n.Parent), nil
	case "query", "first", "matches", "closest":
		candidates := n.Descendants()
		if op == "matches" || op == "closest" {
			candidates = func(yield func(*html.Node) bool) {
				for current := n; current != nil; current = current.Parent {
					if !yield(current) || op == "matches" {
						break
					}
				}
			}
		}
		root := n
		if len(d.hosts) > 0 && strings.Contains(key, ":host") {
			for root.Parent != nil {
				root = root.Parent
			}
		}
		nodes, ok := selector.QueryInTree(n, root, d.hosts[root], key, candidates, op != "query")
		if !ok {
			return nil, nil
		}
		result := make([]any, 0, len(nodes))
		for _, c := range nodes {
			result = append(result, d.id(c))
		}
		return result, nil
	case "children", "nodes":
		result := []any{}
		for child := range n.ChildNodes() {
			if op == "nodes" || child.Type == html.ElementNode {
				result = append(result, d.id(child))
			}
		}
		return result, nil
	case "byID":
		if key == "" {
			return 0, nil
		}
		// Named window access can probe a missing ID on every global
		// lookup. Index the document once, preserving first-in-tree order.
		if n == d.nodes[1] {
			d.indexNames()
			return d.id(d.documentIDs[key]), nil
		}
		for child := range n.Descendants() {
			if id, ok := state.Attr(child, "id"); ok && id == key {
				return d.id(child), nil
			}
		}
		return 0, nil
	case "windowFrames": // the document's iframes, which are also asked for on every such lookup
		d.indexNames()
		result := make([]any, len(d.documentFrames))
		for i, frame := range d.documentFrames {
			result[i] = d.id(frame)
		}
		return result, nil
	case "historyURL":
		origin, err := url.Parse(d.window.URL)
		if err != nil {
			return nil, nil
		}
		current, err := url.Parse(args[3].String())
		if err != nil {
			return nil, nil
		}
		next, err := current.Parse(key)
		if err != nil || !weburl.SameOrigin(origin, next) {
			return nil, nil
		}
		fields := map[string]any{}
		for k, v := range location(next) {
			fields[k] = v
		}
		return fields, nil
	case "pseudoName":
		prefix := ":"
		if strings.HasPrefix(key, "::") {
			prefix = "::"
		}
		if name, rest := syntax.Identifier(key[len(prefix):]); rest == "" {
			return prefix + name, nil
		}
		return key, nil
	case "typedColor":
		text := syntax.ASCIILower(strings.TrimSpace(key))
		if _, system := colour.System(text, false); system || text == "currentcolor" {
			return text, nil
		}
		c, ok := colour.Read(text, colour.Context{})
		if !ok {
			return nil, nil
		}
		channels := []any{c.C[0], c.C[1], c.C[2], c.Alpha}
		for i, missing := range c.Missing {
			if missing {
				channels[i] = nil
			}
		}
		return []any{c.Space, channels}, nil
	case "supports":
		return parser.Supports(style.Closed(key)), nil
	case "supportsValue":
		return parser.Supports("(" + key + ": " + style.Closed(args[3].String()) + ")"), nil
	case "cssText":
		return style.ReadRule(args[3].String(), key).CSSText(), nil
	case "style":
		s := style.StoredRule(args[3].String(), key)
		return map[string]any{"rows": styleRows(s), "text": s.String()}, nil
	case "longhands":
		return list(style.Longhands(key)), nil
	case "computedNames":
		return list(style.ComputedNames()), nil
	case "shorthand":
		return style.ComputedShorthand(key, strings.Split(args[3].String(), "\n")), nil
	case "property":
		rule, name, _ := strings.Cut(args[3].String(), "/")
		value, important := style.ReadRule(rule, key).Get(name)
		return []any{value, important}, nil
	case "declare":
		var change struct {
			Rule, Name, Value string
			Important         bool
		}
		if err := json.Unmarshal([]byte(args[3].String()), &change); err != nil {
			return nil, err
		}
		if s, ok := style.StoredRule(change.Rule, key).Set(change.Rule, change.Name, change.Value, change.Important); ok {
			return s.String(), nil
		}
		return nil, nil
	case "descriptors":
		return list(style.Descriptors(key)), nil
	case "media":
		return list(media.Text(key)), nil
	case "linkSheet":
		if f := d.framed[d.root(n)]; f != nil {
			return f.linked(key, ""), nil
		}
		return d.linked(key, ""), nil
	case "canLoadStyle", "linkedStyle":
		if f := d.framed[d.root(n)]; f != nil {
			if d.holdsItself(f) || !f.allowSheet(key) {
				return false, nil
			}
			return f.linkedStyle(n, key, args[3].String(), op == "linkedStyle"), nil
		}
		return d.linkedStyle(n, key, args[3].String(), op == "linkedStyle"), nil
	case "sheetText":
		if doc := sheet.Inline(key); doc != nil {
			return string(doc.Body), nil
		}
		if text, ok := d.edited[key]; ok {
			return text, nil
		}
		// The page's script checks this too, but the page can change what
		// its script does.
		if doc := d.window.Sheets[key]; doc != nil && d.readable(doc) {
			return string(doc.Body), nil
		}
		return "", nil
	case "fontSources":
		if d.window.TrustedFontsOnly {
			return nil, nil
		}
		return d.fontSources(key, args[3].String()), nil
	case "loadedFonts":
		return len(d.window.Fonts) > 0, nil
	case "holdsFont":
		return d.holdsFont(key), nil
	case "fontData":
		return d.fontData(args[3]), nil
	case "addFont":
		return d.addFont(key, args[3]), nil
	case "fontWeights":
		low, high := fontface.Weights(key)
		return []any{low, high}, nil
	case "fontUsed":
		return d.fontUsed(key)
	case "sheet":
		return d.linked(key, args[3].String()), nil
	case "absolute":
		base, err := url.Parse(args[3].String())
		if err != nil {
			return key, nil
		}
		return absolute(key, base), nil
	case "editSheet":
		if doc := d.window.Sheets[key]; doc != nil && !d.readable(doc) {
			return nil, nil
		}
		d.edited[key] = args[3].String()
		d.changed()
		return nil, nil
	case "navigationRule":
		page := d.within(n)
		if page.cascade == nil {
			sheets, err := page.sheets()
			if err != nil {
				return nil, err
			}
			page.compile(sheets)
		}
		return navigationRule(page.cascade.ViewTransition()), nil
	case "rules":
		return sheetRules(key, args[3].String()), nil
	case "frames":
		d.frames = true
		return nil, nil
	case "relevance":
		if err := d.commitPositions(); err != nil {
			return nil, err
		}
		return d.relevance()
	case "url":
		if u, err := d.base.Parse(key); err == nil {
			return location(u)[args[3].String()], nil
		}
		return "", nil
	case "attr", "set", "removeAttr":
		return d.attribute(n, op, key, args[3])
	case "content":
		if n.Type == html.TextNode || n.Type == html.CommentNode {
			return n.Data, nil
		}
		var b strings.Builder
		for c := range n.Descendants() {
			if c.Type == html.TextNode {
				b.WriteString(c.Data)
			}
		}
		return b.String(), nil
	case "prefersDark":
		return state.PrefersDark(d.within(n).nodes[1]), nil
	case "frameSheet":
		if n.Type == html.DocumentNode {
			d.openFrame(n, d.node(args[3]), key)
		} else if f := d.framed[d.root(n)]; f != nil {
			if _, linked := sheet.LinkedSheet(n); linked {
				f.addSheet(key, args[3].String())
			}
		}
		return nil, nil
	case "mediaSource":
		origin, err := url.Parse(d.window.URL)
		u := d.upgrade.Resolve(d.base, key)
		return err == nil && u != nil && weburl.SameOrigin(origin, u) && csp.Parse(d.window.Policies).Load(origin, u, "media-src"), nil
	case "imageDelay":
		src := d.imageSource(n)
		delay := d.window.ImageDelays[src]
		if delay > 0 {
			if d.pendingImages == nil {
				d.pendingImages = map[*html.Node]string{}
			}
			d.pendingImages[n] = src
		} else {
			delete(d.pendingImages, n)
		}
		return delay, nil
	case "imageReady":
		delete(d.pendingImages, n)
		d.unplace()
		return nil, nil
	case "mediaSize":
		size, err := strconv.Atoi(key)
		if err != nil || size < 8 || size > 1<<20 {
			return nil, nil
		}
		data := make([]byte, size)
		if ekuma.CopyBytesToGo(data, args[3]) != size {
			return nil, nil
		}
		if p := content.MovieSize(data); p.X > 0 && p.Y > 0 {
			if n.DataAtom == atom.Video {
				if d.videoSizes == nil {
					d.videoSizes = map[*html.Node]image.Point{}
				}
				d.videoSizes[n] = p
				d.unplace()
			}
			return []any{p.X, p.Y}, nil
		}
		if string(data[:3]) == "ID3" || data[0] == 255 && data[1]&224 == 224 || len(data) >= 44 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE" {
			return []any{0, 0}, nil
		}
		return nil, nil
	case "frame":
		if key == "all" {
			return d.frameElements(n, []any{}), nil
		}
		if key == "keep" {
			mark(n, state.FrameMark, args[3].String(), true)
			return nil, nil
		}
		source := d.frameSource(n)
		d.traceFrame(n, source)
		return source, nil
	case "html", "outerHTML":
		if len(d.templates) > 0 || d.encodedIDs || d.focus != nil || d.marked || len(d.prefixes) > 0 {
			d.qualify = true
			n = d.clone(n, true)
			d.qualify = false
			d.decodeIDs(n)
		}
		var b strings.Builder
		if op == "outerHTML" {
			if err := html.Render(&b, n); err != nil {
				return nil, err
			}
			return b.String(), nil
		}
		// Rendering a child on its own loses the parent's raw-text context.
		for c := range n.ChildNodes() {
			if c.Type == html.TextNode && n.Namespace == "" {
				switch n.DataAtom {
				case atom.Script, atom.Style, atom.Xmp, atom.Iframe, atom.Noembed, atom.Noframes, atom.Plaintext, atom.Noscript:
					b.WriteString(c.Data)
					continue
				}
			}
			if err := html.Render(&b, c); err != nil {
				return nil, err
			}
		}
		return b.String(), nil
	case "setText", "setHTML":
		if op == "setText" && d.trustedText != nil && n.DataAtom == atom.Script {
			d.trustedText[n] = key
		}
		return d.replaceContent(n, op, key)
	case "remove":
		if n.Parent != nil {
			d.forget(n)
			n.Parent.RemoveChild(n)
		}
	case "insert":
		return d.insertNode(n, d.node(args[2]), d.node(args[3]))
	default:
		return nil, errors.New("unknown DOM call")
	}
	return nil, nil
}

func topLayerFlag(name string) bool {
	return name == "modal" || name == "popover-open" || name == "fullscreen"
}

func topLayer(n *html.Node) bool {
	return state.Flagged(n, "modal") || state.Flagged(n, "popover-open") || state.Flagged(n, "fullscreen")
}

// warn logs each fixed diagnostic once per document. Never include values
// supplied by the page, which can include credentials or URL parameters.
func (d *dom) warn(reason string) {
	if d.console == nil || d.warned[reason] {
		return
	}
	if d.warned == nil {
		d.warned = make(map[string]bool)
	}
	d.warned[reason] = true
	d.console(protocol.Note{Level: "warn", Text: "[Else] " + reason})
}
