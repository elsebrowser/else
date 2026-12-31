package style

import (
	"cmp"
	"net/url"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/css/style/anchor"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/style/font"
	"github.com/elsebrowser/else/internal/css/style/variable"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/dom/shadow"
	"github.com/elsebrowser/else/internal/dom/srcset"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func Compute(root *html.Node) Map { return ComputeWithSheets(root, nil) }

func ComputeWithSheets(root *html.Node, sheets sheet.Sheets) Map {
	return ComputeWidth(root, sheets, 800)
}

func ComputeWidth(root *html.Node, sheets sheet.Sheets, width int) Map {
	m, _ := ComputePage(root, sheets, width)
	return m
}

type FontRule = font.Rule

func ComputePage(root *html.Node, sheets sheet.Sheets, width int) (Map, []FontRule) {
	return computePage(root, sheets, width, 0, nil, nil)
}

// ContainerMetrics contains layout-dependent inputs for the second cascade.
type ContainerMetrics struct {
	Fallback     int // 1-based index of the selected position try, zero for the base position
	AnchorAxes   anchor.Axes
	PaddingBasis float64
	FloatBands   int
	Width        float64 // of the content box, with its fractions of a pixel
	Height       float64
	Inline       bool // a query container for its inline size
	Block        bool // and for its block size
	Vertical     bool // height is the inline size
	ScrollableX  bool
	ScrollableY  bool
}

func ComputeViewport(root *html.Node, sheets sheet.Sheets, width, height int, metrics map[*html.Node]ContainerMetrics, fonts Fonts) (Map, []FontRule) {
	if root == nil {
		return Map{}, nil
	}
	return compilePage(root, sheets, width, height, nil, metrics, nil, cascadeOptions{record: metrics != nil})(fonts)
}

type cascadeOptions struct {
	index      *documentIndex
	cache      *parser.SheetCache
	probe      *containerProbe
	record     bool
	renderOnly bool
	motion     *Motion
}

// CompileRenderViewport builds a selector index for sequential renders of
// an unchanged document and sheets. Each render uses the current fonts.
// Only the cascade skips descendants of display:none, so selectors such
// as :has() still see the full tree.
func CompileRenderViewport(root *html.Node, sheets sheet.Sheets, width, height int, metrics map[*html.Node]ContainerMetrics) func(Fonts) (Map, []FontRule) {
	return compilePage(root, sheets, width, height, nil, metrics, nil, cascadeOptions{record: metrics != nil, renderOnly: true})
}

func computePage(root *html.Node, sheets sheet.Sheets, width, height int, trace *ruleTrace, metrics map[*html.Node]ContainerMetrics) (Map, []FontRule) {
	if root == nil {
		return Map{}, nil
	}
	return compilePage(root, sheets, width, height, trace, metrics, nil, cascadeOptions{})(nil)
}

// CompileViewport reuses the parsed rules and selector index for sequential
// measurements. Recompile after tree and stylesheet edits, and after class and
// id edits that it doesn't cover.
// Other attribute changes are rematched on each call.
func CompileViewport(root *html.Node, sheets sheet.Sheets, width, height int) *Compiled {
	// Include measured selectors so a script's first pass can record which
	// branches depend on them. Never crowd out unconditional rules.
	probe := new(containerProbe)
	run, page := compileMoving(root, sheets, width, height, nil, nil, nil, cascadeOptions{record: true, probe: probe})
	if probe.limited {
		return CompileWithContainers(root, sheets, width, height, nil)
	}
	probe.page = page
	return &Compiled{a: page.a, run: run, some: page}
}

// CompileWithContainers includes size-dependent rules when reading pseudo-elements.
func CompileWithContainers(root *html.Node, sheets sheet.Sheets, width, height int, metrics map[*html.Node]ContainerMetrics) *Compiled {
	run, page := compileMoving(root, sheets, width, height, nil, metrics, nil, cascadeOptions{record: true})
	return &Compiled{a: page.a, run: run, some: page}
}

// Compiled is a page's rules, ready to style it.
type Compiled struct {
	a           *resolver
	run         func(Fonts) (Map, []FontRule)
	some        *Moving
	usesDefined *bool
	childKeys   map[string]bool // computed on the first structural edit
}

// UsesFirstLetter reports whether replacing a text node could change
// generated content, including a first letter styled by an ancestor.
func (c *Compiled) UsesFirstLetter() bool {
	return c.a.probe == nil || slices.ContainsFunc(c.a.rules, func(r cascade.Rule) bool {
		return r.Pseudo == "first-letter" || r.Pseudo == "details-content::first-letter"
	})
}

// UsesDefined reports whether upgrading custom elements can affect styles.
// A scope boundary or a conditional rule omitted from the index may also
// depend on :defined.
func (c *Compiled) UsesDefined() bool {
	if c.a.probe == nil {
		return true
	}
	if c.usesDefined == nil {
		used := slices.ContainsFunc(c.a.rules, func(r cascade.Rule) bool { return r.Scoped() || r.UsesDefined() })
		c.usesDefined = &used
	}
	return *c.usesDefined
}

// DeferUnboxed skips styles for ::before and ::after without boxes.
// The caller must use ReadSnapshot for these instead of Map.Pseudo.
func (c *Compiled) DeferUnboxed() { c.a.whole = false }

// All styles the whole page.
func (c *Compiled) All() (Map, []FontRule) {
	if p := c.a.probe; p != nil {
		// The last measurement may have seen different attributes.
		clear(p.nodes)
	}
	return c.run(nil)
}

// RestyleContainers applies measurements to the latest result of All.
// As for RenderCache, a false ok requires a full measured cascade.
func (c *Compiled) RestyleContainers(styles Map, metrics map[*html.Node]ContainerMetrics) (changed, ok bool) {
	cache := RenderCache{probe: c.a.probe}
	return cache.RestyleContainers(styles, metrics)
}

// Bound styles the whole page again, with lengths in the units of its fonts.
func (c *Compiled) Bound(fonts Fonts) Map {
	styles, _ := c.run(fonts)
	return styles
}

// Holding styles only an element and what holds it, which is all that says
// whether the element is hidden. Counters can be wrong in those.
func (c *Compiled) Holding(n *html.Node) (Map, []FontRule) {
	return c.holding(n, nil)
}
func (c *Compiled) holding(n *html.Node, fonts Fonts) (Map, []FontRule) {
	c.a.only = map[*html.Node]bool{n: true}
	for up := range n.Ancestors() {
		c.a.only[up] = true
	}
	styles, rules := c.run(fonts)
	c.a.only = nil
	if c.a.motion != nil {
		c.a.motion.commit(false)
	}
	return styles, rules
}

// Covers is whether the rules still hold after an element's class or id has
// changed. They don't if some that need the new one were left out.
func (c *Compiled) Covers(n *html.Node) bool {
	covered := true
	c.a.elementKeys(n, func(key string) { covered = covered && !c.a.missing[key] })
	return covered
}

// CompileMeasuredViewport builds the selector index for a measured cascade
// separately so a memory-constrained caller can release parsing temporaries.
func CompileMeasuredViewport(root *html.Node, sheets sheet.Sheets, width, height int, metrics map[*html.Node]ContainerMetrics, motion *Motion) func() (Map, []FontRule) {
	run := compilePage(root, sheets, width, height, nil, metrics, nil, cascadeOptions{record: true, motion: motion})
	return func() (Map, []FontRule) { return run(nil) }
}

func compilePage(root *html.Node, sheets sheet.Sheets, width, height int, trace *ruleTrace, metrics map[*html.Node]ContainerMetrics, asked *highlight, options cascadeOptions) func(Fonts) (Map, []FontRule) {
	run, _ := compileMoving(root, sheets, width, height, trace, metrics, asked, options)
	return run
}

// documentIndex is consumed by one cascade, which adds rules to its buckets.
type documentIndex struct {
	count   int
	root    *html.Node
	buckets map[string]*cascade.Bucket
	scopes  map[*html.Node]*html.Node
}

func indexDocument(root *html.Node) *documentIndex {
	a := resolver{index: map[string]*cascade.Bucket{"": {}}}
	count := 0
	indexElement := func(n *html.Node) {
		if n.Type == html.ElementNode {
			count++
			a.elementKeys(n, func(key string) {
				if a.index[key] == nil {
					a.index[key] = &cascade.Bucket{}
				}
				a.index[key].Occurrences++
			})
		}
	}
	indexElement(root)
	for n := range root.Descendants() {
		indexElement(n)
	}
	return &documentIndex{count, root, a.index, shadow.Index(root)}
}

// compileMoving also returns a function that styles some elements again.
func compileMoving(root *html.Node, sheets sheet.Sheets, width, height int, trace *ruleTrace, metrics map[*html.Node]ContainerMetrics, asked *highlight, options cascadeOptions) (func(Fonts) (Map, []FontRule), *Moving) {
	a := &resolver{whole: !options.renderOnly, motion: options.motion, highlight: asked, record: options.record, height: height, metrics: metrics, trace: trace, width: width, budget: 4_000_000, bytes: parser.MaxBytes}

	if root != nil && root.FirstChild != nil && root.FirstChild.Type == html.DoctypeNode {
		_, a.xmlDocument = state.Attr(root.FirstChild, state.XMLDocument)
		_, a.quirks = state.Attr(root.FirstChild, state.ImplicitDoctype)
	}
	a.missing = map[string]bool{}
	a.probe = options.probe
	renderOnly := options.renderOnly
	a.cache = options.cache
	if a.cache == nil {
		a.cache = &parser.SheetCache{}
	}
	for _, sheet := range sheets {
		if sheet.Cache != nil {
			a.cache = sheet.Cache // the same one for each sheet of a page
			break
		}
	}
	a.sheetState.Height = height
	a.dark = state.PrefersDark(root)
	a.normal = state.DarkScheme(state.Meta(root, "color-scheme"), a.dark)
	a.sheetState.Dark = a.dark
	index := options.index
	if index == nil || index.root != root {
		index = indexDocument(root)
	}
	a.index, a.scopes = index.buckets, index.scopes
	if a.scopes != nil {
		a.trees = map[*html.Node]*selector.Tree{}
	}
	a.collectSheets(root, sheets)
	a.indexRules()
	// Legacy documents without a doctype use border-box text inputs
	// and reserve a trailing em beneath forms.
	inlineBudget := a.bytes
	run := func(styles Map, again []Restyle) (Map, []FontRule) {
		// Each measurement reads the current inline styles from scratch.
		a.bytes = inlineBudget
		a.budget = 4_000_000
		if a.probe != nil {
			a.probe.budget = a.budget
		}
		a.resetMatches()
		a.counters, a.late, a.none, a.quoted, a.fence = nil, nil, 0, 0, 0
		for _, bucket := range a.index {
			bucket.Last = nil
			bucket.Depth = 0
		}
		rootSize := Initial().Size
		a.root = nil
		defer func() {
			a.faces.Close()
			a.faces = nil
		}()
		// The map owns a value copy. During traversal only the current
		// ancestor chain needs live working styles, so siblings can reuse them.
		peers := a.beginPeers(a.peers, index.count)
		a.peers = nil
		var stack []*Computed
		var walk func(*html.Node, *Computed, int, int)
		walk = func(n *html.Node, parent *Computed, depth, parentID int) {
			var letter []cascade.Rule
			start, fence, quoted, scoped := len(a.path), a.fence, a.quoted, false
			if n.Type == html.ElementNode {
				if depth == len(stack) {
					stack = append(stack, new(Computed))
				}
				c := stack[depth]
				c.reset(n, parent.Inherited)
				if a.quirks && n.DataAtom == atom.Li {
					c.ListInside = true
					for up := n.Parent; up != nil; up = up.Parent {
						if up.DataAtom == atom.Ul || up.DataAtom == atom.Ol || up.DataAtom == atom.Menu || up.DataAtom == atom.Dir {
							c.ListInside = parent.ListInside
							break
						}
					}
				}
				c.attributeDirection(n, &a.budget)
				c.viewport = width
				c.viewportHeight = height
				if from := srcset.Sized(n, width, height); from != n {
					c.Sized = from
					c.Width, c.Height = cascade.HTMLDimension(from, "width"), cascade.HTMLDimension(from, "height")
				}
				if a.motion != nil {
					a.motion.seen = append(a.motion.seen, n)
				}
				if again != nil {
					styles.forget(n)
				}
				a.host = nil
				if depth > 1 {
					a.host = stack[depth-2]
				} else if depth == 0 && again != nil && n.Parent.Data == state.ShadowRoot {
					host := styles[n.Parent.Parent]
					a.host = &host
				}
				if peers != nil {
					peers.parent = parentID
				}
				letter = a.resolve(n, c, parent, rootSize, styles, peers)
				if peers != nil {
					parentID = peers.current
				}
				c.defaultMargins(n)
				if a.quirks && n.DataAtom == atom.Form {
					end := 2
					if c.Sideways {
						end = 1
						if c.VerticalRL {
							end = 3
						}
					}
					if !c.Margin[end].Set {
						c.Margin[end] = Length{Set: true, Value: c.Size}
					}
				}
				scoped = c.Within&ContainStyle != 0
				if n.DataAtom == atom.Html {
					rootSize = c.Size
					a.root = c
					stack[depth] = new(Computed) // Keep the root for rem and font metrics.
				}
				if n.DataAtom == atom.Template {
					c.Display = None // what it holds is no part of the page
				}
				c.Medium = c.Weight >= 500 && c.Weight < 600
				// Approximate tighter optical spacing in system display faces.
				// Keep body text and loaded web fonts at their native spacing.
				c.FallbackTracking = 0
				first, _, _ := strings.Cut(syntax.ASCIILower(c.Families), ",")
				switch strings.TrimSpace(first) {
				case "-apple-system", "blinkmacsystemfont", "system-ui":
					c.FallbackTracking = -min(0.04, max(0, c.Size-16)/600)
				}
				if a.motion != nil && (a.none > 0 || c.Display == None) {
					// It starts afresh when it is shown.
					for _, pseudo := range movingParts {
						at := part{a.motion.node(n), pseudo}
						if own := a.motion.next[at]; own != nil && own.shows && pseudo == "" && a.none == 0 {
							continue
						}
						delete(a.motion.next, at)
					}
				}
				if trace == nil {
					styles[n] = *c
				}
				parent = c
				depth++
				for _, bucket := range a.path[start:] {
					bucket.Depth++
				}
			} else if again != nil {
				delete(styles, n) // the first letter of its text
			}
			hidden := n.Type == html.ElementNode && parent.Display == None
			if hidden {
				a.none++
			}
			// SVG definitions can be referenced from outside a hidden group, or
			// from outside a hidden part of the page that they are in.
			if a.alone {
				letter = nil
			} else if renderOnly && n.Namespace != "svg" && (hidden || a.none > 0 && a.holdsShapes(n)) {
				for child := range n.ChildNodes() {
					if a.holdsShapes(child) {
						walk(child, parent, depth, parentID)
					}
				}
			} else {
				// Match the box tree: a closed disclosure only lays out its
				// first summary. Keep the DOM intact for sibling tests and :has().
				var only *html.Node
				var summary *html.Node
				var content *Computed
				if n.DataAtom == atom.Select {
					slot := *parent
					slot.setDisplay("contents")
					content = &slot
				}
				if n.DataAtom == atom.Details && parent.DetailsContent != nil {
					summary, _ = state.Details(n)
					slot := styles[parent.DetailsContent]
					content = &slot
					if renderOnly && (slot.Visibility == "hidden" || slot.Display == None) {
						only = summary
					}
				}
				for child := range n.ChildNodes() {
					if only != nil && child != only || a.only != nil && !a.only[child] {
						continue
					}
					if trace != nil && trace.done {
						break
					}
					if content != nil && child != summary {
						walk(child, content, depth, parentID)
					} else {
						walk(child, parent, depth, parentID)
					}
				}
			}
			if hidden {
				a.none--
			}
			if n.Type == html.ElementNode {
				if after := a.late[n]; after != nil {
					delete(a.late, n)
					after()
				}
				if !styles[n].Contents {
					a.leave(n)
				}
				if a.fence = fence; scoped {
					a.quoted = quoted
				}
				if len(letter) > 0 && trace == nil {
					a.firstLetter(n, letter, rootSize, styles)
				}
				for _, bucket := range a.path[start:] {
					bucket.Depth--
				}
				a.path = a.path[:start]
			}
		}
		if again == nil {
			initial := Initial()
			initial.Dark, initial.FrameDark = a.normal, a.dark
			walk(root, &Computed{Inherited: initial}, 0, 0)
			return styles, a.fonts
		}
		for _, r := range again {
			a.under(r.Node, styles, func(parent *Computed) {
				rootSize = a.root.Size
				a.alone = r.Alone
				walk(r.Node, parent, 0, 0)
				a.alone = false
			})
		}
		return styles, a.fonts
	}
	return func(bound Fonts) (Map, []FontRule) {
		if a.motion != nil {
			a.motion.next, a.motion.seen = nil, nil
		}
		a.metrics = metrics
		a.bound = bound
		clear(a.boxless)
		a.initials, a.settled = nil, false
		capacity := 0
		if a.peers != nil {
			capacity = index.count
		}
		styles, fonts := run(make(Map, capacity), nil)
		if a.initials != nil && a.trace == nil {
			a.settled = true
			styles, fonts = run(Map{}, nil)
		}
		a.bound = nil
		return styles, fonts
	}, &Moving{a: a, run: run}
}

// TransitionImage describes the snapshots belonging to one named group.
type TransitionImage struct {
	Classes                                    string
	Old, New, ClipX, ClipY                     bool
	MixBlendMode, TextOrientation, ColorScheme string
}

type pseudoRead struct {
	parent         *Computed
	onlyChild      bool
	image          TransitionImage
	node           *html.Node
	name, wildcard string
	style          *Computed
}

// ReadPseudo resolves a pseudo-element without a generated box. Only collect
// its rules on request, since e.g. ::placeholder can match every element.
func (c *Compiled) ReadPseudo(n *html.Node, name string, fonts Fonts) (Computed, bool) {
	return c.ReadSnapshot(n, name, fonts, nil)
}

// ReadSnapshot also resolves selectors against the active pseudo-element tree.
func (c *Compiled) ReadSnapshot(n *html.Node, name string, fonts Fonts, images map[string]TransitionImage) (Computed, bool) {
	read := &pseudoRead{node: n, name: name}
	if fn, arg, ok := strings.Cut(name, "("); ok {
		read.wildcard = fn + "(*)"
		var parent string
		switch fn {
		case "view-transition-group":
			parent = "view-transition"
		case "view-transition-image-pair", "view-transition-group-children":
			parent = "view-transition-group(" + arg
		case "view-transition-old", "view-transition-new":
			parent = "view-transition-image-pair(" + arg
		}
		if parent != "" {
			if inherited, ok := c.ReadSnapshot(n, parent, fonts, images); ok {
				read.parent = &inherited
			}
		}
		if image, exists := images[strings.TrimSuffix(arg, ")")]; exists {
			read.image = image
			switch fn {
			case "view-transition-group":
				read.onlyChild = len(images) == 1
			case "view-transition-image-pair":
				read.onlyChild = true
			case "view-transition-old":
				read.onlyChild = image.Old && !image.New
			case "view-transition-new":
				read.onlyChild = image.New && !image.Old
			}
		}
	}
	c.a.reading = read
	c.holding(n, fonts)
	c.a.reading = nil
	if read.style == nil {
		return Computed{}, false
	}
	return *read.style, true
}

func (a *resolver) collectSheets(root *html.Node, sheets sheet.Sheets) {
	// Parse each scope independently so an unfinished rule cannot swallow
	// the next stylesheet. The document node identifies the user origin.
	if user := sheets[root]; user != nil {
		for _, css := range user.UserCSS {
			a.sheet(root, root, css, a.tree(root), nil)
		}
	}
	selection := sheet.Selection{Dark: a.dark}
	var adopted []*html.Node
	for n := range root.Descendants() {
		if n.DataAtom != atom.Link && n.DataAtom != atom.Style {
			continue
		}
		query, _ := state.Attr(n, "media")
		if !media.MatchScheme(query, a.width, a.height, a.dark) {
			continue
		}
		if doc := sheets[n]; doc != nil && len(doc.Body) <= a.bytes {
			if len(doc.Imports) > 0 {
				a.sheetState.OpenLayers(doc.Cache.Text(doc.Body))
			}
			for _, key := range doc.Imports {
				source := sheets[key]
				if len(source.Body) <= a.bytes {
					a.sheet(key, n, source.Cache.Text(source.Body), a.tree(n), source.Cache)
				}
			}
			a.sheet(n, n, doc.Cache.Text(doc.Body), a.tree(n), doc.Cache)
		} else if n.DataAtom == atom.Style && n.FirstChild != nil && selection.Eligible(n) {
			if state.Flagged(n, state.AdoptedState) {
				adopted = append(adopted, n)
				continue
			}
			a.sheet(n, n, sheet.Text(n), a.tree(n), nil)
		}
	}
	// Constructed sheets follow every tree stylesheet, even a style
	// inserted into the body after the document adopted its sheets.
	for _, n := range adopted {
		a.sheet(n, n, sheet.Text(n), a.tree(n), nil)
	}
	// These tables are only needed while compiling the sheets.
	a.cache, a.parsed, a.selectors = nil, nil, selector.Shared{}
	a.registered = variable.Register(a.width, a.height, a.sheetState.Registered)
	if len(a.registered) > 0 && len(sheets) > 0 {
		a.sheetURLs = make(map[*html.Node]*url.URL)
		for n, sheet := range sheets {
			if sheet != nil && sheet.Document != nil {
				a.sheetURLs[n] = sheet.URL
			}
		}
	}
}
func (a *resolver) indexRules() {
	if ranks := a.sheetState.LayerRanks(); ranks != nil {
		for i := range a.rules {
			a.rules[i].Layer = ranks[a.rules[i].Layer]
		}
		// The last of several fonts with a name is used.
		slices.SortStableFunc(a.fonts, func(x, y FontRule) int { return a.sheetState.CompareLayers(x.Layer, y.Layer) })
	}
	// Rules are large, so sort their positions and move each one once.
	order := make([]int, len(a.rules))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(x, y int) int { return cmp.Compare(a.rules[x].Specificity(), a.rules[y].Specificity()) })
	sorted := make([]cascade.Rule, len(order))
	for i, from := range order {
		sorted[i] = a.rules[from]
	}
	a.rules = sorted
	// Pick one required key from the rightmost compound. Rules without
	// a key remain candidates for every element.
	for i, r := range a.rules {
		key := r.SubjectKey()
		if key == "" {
			var attr bool
			key, attr = r.FilterKey()
			a.byAttr = a.byAttr || attr
			if a.index[key] == nil {
				a.index[key] = new(cascade.Bucket)
			}
		}
		bucket := a.index[key]
		if root := r.ShadowRoot(); root != nil {
			if bucket.Shadow == nil {
				bucket.Shadow = map[*html.Node][]int{}
			}
			bucket.Shadow[root] = append(bucket.Shadow[root], i)
			continue
		}
		bucket.Indices = append(bucket.Indices, i)
	}
}

// ViewTransition returns the document's winning navigation descriptors.
func (c *Compiled) ViewTransition() []parser.Declaration {
	if rule := c.a.sheetState.ViewTransition; rule != nil {
		return rule.Declarations
	}
	return nil
}
