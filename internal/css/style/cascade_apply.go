package style

import (
	"slices"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/style/grid"
	"github.com/elsebrowser/else/internal/css/style/variable"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/formstate"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func (a *resolver) applyRules(c, parent *Computed, root float64, groups []cascade.Rule, scrollable bool) string {
	ordered, ua, autoSizes := a.browserRules(c, parent)
	var local *variable.Scope
	var sizing, leading bool // while font-size or line-height is computed
	scope := func() *variable.Scope {
		if local == nil {
			local = &variable.Scope{Parent: c.vars, Registered: a.registered, Element: a.element, XMLDocument: a.xmlDocument, Width: a.width, Height: a.height, Prefers: a.dark}
			local.Numbers = func(value string) (string, bool) { return a.numbers(c, parent, root, "", value) }
			local.Circular = func(value string) bool {
				return sizing && fontRelative(value, a.root == nil) || leading && relativeMetric(value, a.root == nil, true)
			}
			c.vars = local
		}
		return local
	}
	if a.registered != nil {
		scope()
	}
	defer func() {
		if local != nil {
			local.Numbers, local.Circular = nil, nil // which hold the cascade
		}
	}()
	all := groups
	if a.starts && slices.ContainsFunc(groups, func(r cascade.Rule) bool { return r.Starting }) {
		groups = slices.DeleteFunc(slices.Clone(groups), func(r cascade.Rule) bool { return r.Starting })
	}

	ordered, origins, protected := a.collector.Collect(cascade.Context{
		Element: a.element, Part: a.part, Scopes: a.scopes,
		SheetURLs: a.sheetURLs, Registered: a.registered,
	}, groups, ordered, scope)
	values := appliedValues{c: c, parent: parent, root: root}
	ordered = a.prepareAxes(c, parent, &values.browser, root, ordered, ua)

	var before, moved []cascade.Declaration
	var waiting []string // custom properties whose transitions need the font's size
	if a.watched() {
		if len(all) > len(groups) && a.appears(c, ordered) {
			before = cascade.Starting(all)
		}
		after := a.afterPositionTry(c, root, ordered)
		moved = a.transitions(c, parent, root, after, before)
		if local != nil {
			waiting = a.customTransitions(c, parent, local, ordered, before, nil)
		}
	}

	frames := append(a.animated(c, parent, ordered, scrollable, scope, protected), a.drawn()...)
	ordered, moving := a.insertFrames(c, ordered, frames, scope)
	ordered = append(ordered, moved...)
	ordered = a.importantDefaults(ordered, autoSizes)
	ordered = a.expandFonts(c, ordered)
	a.prepareValues(c, parent, ordered)

	var late []cascade.Declaration
	if local != nil {
		local.Dark = c.Dark
	}
	// Follow stage order through font size, face, line metrics, colour,
	// ordinary properties and finally deferred currentcolor expressions.
	for step := range 6 {
		sizing = step == 0
		if step == 2 {
			c.settleFontSize(parent)
			if a.watched() {
				if next := a.motion.next[part{a.motion.node(a.element), a.part}]; next != nil && next.values != nil {
					next.size = c.Size
				}
			}
		}
		if step == 3 && len(waiting) > 0 {
			a.customTransitions(c, parent, local, ordered, before, waiting)
		}
		if step == 3 && local != nil {
			local.Settle(func() string { return a.current(c, parent, "accent-color", ordered) })
		}
		list := ordered
		if step == 5 {
			list = late
		}
		for at, d := range list {
			if step < 5 && cascade.Stage(d.Name) != step {
				continue
			}
			leading = d.Name == "line-height"
			raw := colour.LightDark(strings.TrimSpace(c.vars.ExpandFrom(d.Value, d.Name, false, origins[d.Rule], a.namespaces[d.Sheet])), c.Dark)
			leading = false
			if step == 4 && cascade.UsesCurrent(d.Name, raw) && !slices.ContainsFunc(ordered[at+1:], func(after cascade.Declaration) bool { return d.Name == after.Name || clash(d.Name, after.Name) }) {
				late = append(late, d)
				continue
			}
			if step == 5 && (!filterList(d.Name) || strings.Contains(raw, "color-mix(")) {
				raw = cascade.WithCurrent(raw, c.current().Text())
			}
			if c.Dark && coloured(d.Name) {
				raw = colour.Schemed(raw, true)
			}
			a.applyValue(&values, d, raw, sizing)
		}
	}
	a.finishAnchors(c, ordered, moving, moved)
	a.finishStyle(&values, ordered)
	return values.content
}

// browserRules keeps the browser defaults available for revert, separately
// from presentation attributes that author rules can override.
func (a *resolver) browserRules(c, parent *Computed) (ordered, ua []cascade.Declaration, autoSizes bool) {
	ordered = cascade.DrawingStyle(a.element, a.ordered[:0], properties)
	if a.part == "::marker" {
		c.TextTransform, c.TextIndent = "", Offset{}
		if !parent.ListInside && parent.Display != Inline {
			c.Space, c.NoWrap = Pre, false
		} else if !c.NoWrap && c.Space != Pre {
			c.Space = PreWrap // one inside wraps with the item's text
		}
		c.Bidi = "isolate"
		ordered = append(ordered, cascade.Declaration{Declaration: parser.Declaration{Name: "font-variant-numeric", Value: "tabular-nums"}})
	}
	if strings.HasPrefix(a.part, "::view-transition") {
		add := func(name, value string) {
			if value == "" {
				return
			}
			d := cascade.Declaration{Declaration: parser.Declaration{Name: name, Value: value}}
			ordered = append(ordered, d)
			ua = append(ua, d)
		}
		var image TransitionImage
		if a.reading != nil {
			image = a.reading.image
		}
		transitionDefaults(a.part, image, add)
	}
	if n := a.element; a.part == "" && n != nil && n.Namespace == "" {
		add := func(name, value string) {
			ordered = append(ordered, cascade.Declaration{Declaration: parser.Declaration{Name: name, Value: value}})
		}
		usual := func(name, value string) {
			add(name, value)
			ua = append(ua, ordered[len(ordered)-1])
		}
		if n.Parent != nil && n.Parent.Type == html.DocumentNode {
			usual("view-transition-name", "root")
		} else if state.Flagged(n, "active-view-transition") {
			usual("view-transition-name", "root")
			usual("view-transition-group", "contain")
		}
		if n.DataAtom == atom.Fieldset {
			usual("min-inline-size", "min-content")
		}
		// Size attributes supply a fallback ratio until the resource loads.
		// Picture selection has already replaced the image dimensions.
		if n.DataAtom == atom.Img || n.DataAtom == atom.Video || n.DataAtom == atom.Canvas || n.DataAtom == atom.Input {
			w, h := c.Width, c.Height
			if n.DataAtom == atom.Canvas {
				w, h = cascade.PixelHint(n, "width"), cascade.PixelHint(n, "height")
			}
			if w.Set && h.Set && !w.Percent && !h.Percent {
				add("aspect-ratio", "auto "+value.FormatNumber(w.Value)+" / "+value.FormatNumber(h.Value))
			}
		}
		switch n.DataAtom {
		case atom.Img, atom.Video, atom.Canvas, atom.Iframe, atom.Embed:
			usual("overflow", "clip")
			usual("overflow-clip-margin", "content-box")
		}
		switch n.DataAtom {
		case atom.Frameset:
			usual("display", "grid")
			usual("width", "100vw")
			usual("height", "100vh")
			usual("grid-template-columns", grid.FrameTracks(n, "cols", a.width))
			usual("grid-template-rows", grid.FrameTracks(n, "rows", a.height))
		case atom.Frame:
			usual("display", "block")
			usual("width", "100%")
			usual("height", "100%")
			usual("min-width", "0")
			usual("min-height", "0")
		case atom.Table, atom.Thead, atom.Tbody, atom.Tfoot, atom.Tr, atom.Td, atom.Th, atom.Body:
			if src, ok := state.Attr(n, "background"); ok && strings.TrimSpace(src) != "" {
				add("background-image", "url("+syntax.StringText(strings.TrimSpace(src))+")")
			}
		case atom.Legend:
			align, _ := state.Attr(n, "align")
			if side := syntax.ASCIILower(align); side == "center" || side == "left" || side == "right" {
				add("justify-self", side)
			}
		case atom.Hr, atom.Marquee:
			usual("overflow", "hidden")
		case atom.Input:
			kind, _ := state.Attr(n, "type")
			kind = syntax.ASCIILower(kind)
			if c.usualLook && kind != "button" && kind != "submit" && kind != "reset" {
				add("padding-inline", "2px")
				add("padding-block", "1px")
			}
			if kind != "file" && kind != "image" && kind != "hidden" {
				usual("appearance", "auto")
			}
			switch kind {
			case "checkbox", "radio", "range":
			case "image":
				usual("overflow-clip-margin", "content-box")
				fallthrough
			default:
				usual("overflow", "clip")
			}
		case atom.Option:
			menu := n.Parent
			if menu != nil && menu.DataAtom == atom.Optgroup {
				menu = menu.Parent
			}
			if menu != nil && formstate.ListBox(menu) {
				usual("padding-block", "1px")
			}
		case atom.Select:
			if formstate.ListBox(n) {
				usual("overflow", "auto")
			}
			fallthrough
		case atom.Textarea, atom.Button, atom.Meter, atom.Progress:
			usual("appearance", "auto")
		case atom.Img:
			sizes, _ := state.Attr(n, "sizes")
			if first, _, _ := strings.Cut(sizes, ","); strings.EqualFold(first, "auto") {
				usual("contain-intrinsic-size", "300px 150px")
				autoSizes = true
			}
		}
	}
	return ordered, ua, autoSizes
}

func (a *resolver) prepareAxes(c, parent, browser *Computed, root float64, ordered, ua []cascade.Declaration) []cascade.Declaration {
	c.chooseDirection(ordered, parent)
	if parent != nil {
		c.blockRTL = parent.RTL
		if parent.Display == Inline {
			c.blockRTL = parent.blockRTL
		}
	}
	*browser = *c // the browser's own style, for revert

	ordered = c.applyAll(ordered, ua, parent)
	if len(ua) > 0 {
		for i, d := range ordered {
			if at := slices.IndexFunc(ua, func(o cascade.Declaration) bool { return o.Name == d.Name || covers(o.Name, d.Name) }); at >= 0 && strings.EqualFold(strings.TrimSpace(d.Value), "revert") {
				ordered[i].Value = ua[at].Value
			}
		}
	}
	// Logical viewport units in font-size and logical animation tracks
	// need both axes before the font and animation passes.
	for _, d := range ordered {
		if d.Name == "writing-mode" {
			v := strings.TrimSpace(c.vars.Expand(d.Value))
			if !c.wide(d.Name, v, parent, browser) {
				typographyProperty(c, d.Name, v, root)
			}
		}
	}
	return ordered
}

func (a *resolver) afterPositionTry(c *Computed, root float64, ordered []cascade.Declaration) []cascade.Declaration {
	// The last successful position try supplies the after-change sizes
	// beneath important declarations while layout checks it again.
	script := a.motion.Script
	if script == nil || script.PositionChoice == nil || a.part != "" {
		return ordered
	}
	for _, d := range slices.Backward(ordered) {
		if d.Name != "position-try" && d.Name != "position-try-fallbacks" {
			continue
		}
		probe := *c
		probe.positionTry(d.Name, d.Value, root, a, a.anchorTree(d.Sheet))
		choice := script.PositionChoice(a.motion.node(a.element), probe.Anchor.TryList)
		if choice <= 0 || choice > len(probe.Anchor.Tries) {
			break
		}
		i := len(ordered)
		for i > 0 && ordered[i-1].Important {
			i--
		}
		after := slices.Clip(ordered[:i])
		for _, decl := range probe.Anchor.Tries[choice-1].declarations {
			if !decl.Important && tryProperty(decl.Name) {
				after = append(after, cascade.Declaration{Declaration: decl})
			}
		}
		return append(after, ordered[i:]...)
	}
	return ordered
}

func (a *resolver) insertFrames(c *Computed, ordered, frames []cascade.Declaration, scope func() *variable.Scope) ([]cascade.Declaration, []cascade.Declaration) {
	if frames == nil {
		return ordered, nil
	}
	var moving []cascade.Declaration
	native := c.usualLook && !c.setsLook(ordered) && own("appearance", ordered) != "none"
	normal := len(ordered)
	if i := slices.IndexFunc(ordered, func(d cascade.Declaration) bool { return d.Important }); i >= 0 {
		normal = i
	}
	// An animation wins over all but what is important.
	for _, d := range frames {
		if d.Name == "overlay" {
			c.Overlay = d.Value == "auto"
		}
		if native && d.Name == "background-color" {
			continue
		}
		if d.Name == "contain" || !cascade.PseudoProperty(a.part, d.Name) {
			continue
		}
		if parser.Substitutes(d.Value) {
			scope()
		}
		moving = append(moving, d)
	}
	return slices.Insert(ordered, normal, moving...), moving
}

func (a *resolver) importantDefaults(ordered []cascade.Declaration, autoSizes bool) []cascade.Declaration {
	if n := a.element; n != nil && n.DataAtom == atom.Input && a.part == "" {
		kind, _ := state.Attr(n, "type")
		switch syntax.ASCIILower(kind) {
		case "button", "submit", "reset", "color", "image":
			margin := "0px"
			if strings.EqualFold(kind, "image") {
				margin = "content-box"
			}
			for _, prop := range []parser.Declaration{{Name: "overflow", Value: "clip", Important: true}, {Name: "overflow-clip-margin", Value: margin, Important: true}} {
				ordered = append(ordered, cascade.Declaration{Declaration: prop})
			}
		}
	}
	if autoSizes {
		ordered = append(ordered, cascade.Declaration{Declaration: parser.Declaration{Name: "contain", Value: "size", Important: true}})
	}
	return ordered
}

func (a *resolver) expandFonts(c *Computed, ordered []cascade.Declaration) []cascade.Declaration {
	for i, d := range ordered {
		if d.Name == "font-stretch" {
			ordered[i].Name = "font-width"
		}
	}
	// Expand before resolving font sizes so em dimensions use the winning size.
	a.ordered = ordered
	if slices.ContainsFunc(ordered, func(d cascade.Declaration) bool { return fontShorthand(d.Name) }) {
		expanded := a.expanded[:0]
		for _, prop := range ordered {
			if !fontShorthand(prop.Name) {
				expanded = append(expanded, prop)
				continue
			}
			for _, d := range fontLonghands(prop.Name, c.vars.Expand(prop.Value)) {
				d.Important = prop.Important
				expanded = append(expanded, prop.With(d))
			}
		}
		a.expanded = expanded
		clear(ordered)
		ordered = expanded
	}
	return ordered
}

func (a *resolver) prepareValues(c, parent *Computed, ordered []cascade.Declaration) {
	c.usualLook = c.usualLook && !c.setsLook(ordered)
	// light-dark() anywhere in the rule depends on the element's scheme.
	for _, d := range ordered {
		if d.Name == "color-scheme" {
			switch scheme := syntax.ASCIILower(strings.TrimSpace(c.vars.Expand(d.Value))); scheme {
			case "", "unset", "inherit", "revert", "revert-layer":
			case "normal", "initial":
				c.Dark, c.FrameDark = a.normal, a.dark
			default:
				c.Dark = state.DarkScheme(scheme, a.dark)
				c.FrameDark = c.Dark
			}
		}
	}
	if c.Dark {
		c.darkDefaults(a.element, a.element != nil && a.element.Parent != nil && a.element.Parent.Type == html.DocumentNode)
	}
	if a.record {
		n := a.element
		svg := n != nil && (n.Namespace == "svg" || n.Parent != nil && n.Parent.Namespace == "svg" && n.Parent.Data != "foreignObject")
		c.declared = &declared{parent: parent.declared, svg: svg}
		// The list counter operations performed by changes also appear in
		// computed style, unless the author supplies the property.
		if a.part == "" && n != nil && n.Namespace == "" {
			switch n.DataAtom {
			case atom.Ol, atom.Menu, atom.Ul:
				reset := "list-item 0"
				if n.DataAtom == atom.Ol {
					start, given := cascade.CountAttr(n, "start")
					if _, rev := state.Attr(n, "reversed"); rev {
						reset = "reversed(list-item)"
						if given {
							reset += " " + strconv.Itoa(start+1)
						}
					} else if given {
						reset = "list-item " + strconv.Itoa(start-1)
					}
				}
				c.declared.add("counter-reset", reset)
			case atom.Li:
				if x, ok := cascade.CountAttr(n, "value"); ok {
					c.declared.add("counter-set", "list-item "+strconv.Itoa(x))
				}
			}
		}
	}
	// What the browser's own style resized is no longer the size of a keyword.
	if parent != nil && c.Size != parent.Size {
		c.sizeKeyword = 0
	}
}

func (a *resolver) finishAnchors(c *Computed, ordered, moving, moved []cascade.Declaration) {
	// In-flow boxes cannot use anchor geometry, but the fallback
	// argument is still a valid value for their insets and sizes.
	if c.Anchor != nil && len(c.Anchor.queries) > 0 && !c.Detached() {
		c.ResolveAnchors(func(string, string, string, bool, *html.Node) (float64, bool) { return 0, false })
	}
	if c.Anchor != nil && len(c.Anchor.Tries) > 0 {
		// Position tries sit above ordinary declarations and below
		// animations, important declarations and transitions.
		keep := func(d cascade.Declaration) {
			if tryProperty(d.Name) {
				c.Anchor.overrides = append(c.Anchor.overrides, d.Declaration)
			}
		}
		for _, d := range moving {
			keep(d)
		}
		for _, d := range ordered {
			if d.Important {
				keep(d)
			}
		}
		for _, d := range moved {
			keep(d)
		}
	}
}

func (a *resolver) finishStyle(values *appliedValues, ordered []cascade.Declaration) {
	c, parent := values.c, values.parent
	// Author backgrounds and borders disable the native gauge even if
	// the declared values happen to match the UA defaults.
	if n := a.element; n != nil && (n.DataAtom == atom.Meter || n.DataAtom == atom.Progress) && c.setsLook(ordered) {
		c.NoAppearance = true
	}
	clear(ordered)
	// Inherited percentages follow the receiving element's font size.
	if off := c.relativeLetterSpacing; off != nil {
		c.LetterSpacing = off.Resolve(c.Size)
	}
	if off := c.relativeWordSpacing; off != nil {
		c.WordSpacing = off.Resolve(c.Size)
	}
	c.zoomed(parent)
	c.chooseGlyphs(a, parent)
	c.choosePalette(a)
	c.decorated(parent)
	c.orientPictures()
	// The page scrolls for these two.
	if n := a.element; n == nil || n.DataAtom != atom.Html && n.DataAtom != atom.Body {
		c.pairOverflow()
	}
	// A table hides what is outside it but never scrolls.
	if table := c.Table || !c.DisplaySet && a.element != nil && a.element.DataAtom == atom.Table; table && (c.ScrollX || c.ScrollY) {
		c.ClipX, c.ClipY, c.ScrollX, c.ScrollY = c.ClipX && !c.ScrollX, c.ClipY && !c.ScrollY, false, false
	}
	c.resolveGradientColours()
	if c.currentBackground != "" {
		c.spacedBackground, c.Background, c.writtenBackground, _ = c.readColour(c.currentBackground)
	}
	// The individual transforms precede the list, whatever their cascade order.
	c.list = c.Transform
	if c.Route != nil {
		if c.Route.shape == nil && c.Route.ray == "" {
			c.Route = nil
		} else if c.Transform == nil {
			c.Transform = &Transform{}
		}
	}
	for _, t := range slices.Backward(values.individual[:]) {
		if t != nil {
			if c.Transform != nil {
				t.Append(c.Transform)
			}
			c.Transform = t
		}
	}
	if c.Contents {
		c.Fade = 0
	}
	if c.OneSided && parent != nil && parent.Preserve3D {
		c.promised |= promisesDeep
	}
	// Only copy an inherited filter list if its shadow changes colour.
	copied := false
	for i, f := range c.Filters {
		if f.Current && f.Shadow != nil && f.Shadow.Colour != c.Colour {
			if !copied {
				copied = true
				c.Filters = slices.Clone(c.Filters)
			}
			shadow := *f.Shadow
			shadow.Colour = c.Colour
			c.Filters[i].Shadow = &shadow
		}
	}
	c.Isolate = c.Isolate || c.Backdrop != nil
}
