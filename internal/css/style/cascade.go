package style

import (
	"net/url"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	counters "github.com/elsebrowser/else/internal/css/style/counter"
	"github.com/elsebrowser/else/internal/css/style/variable"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/memo"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
)

// resolver walks the document, matches rules and computes styles for each element.
type resolver struct {
	peers                  *StylePeers
	siblingIndex           map[*html.Node]int
	xmlDocument, quirks    bool
	constants              memo.Cache[[2]string, string]
	selectors              selector.Shared
	cache                  *parser.SheetCache // what style blocks and linked sheets keep between compiles
	fontValues             map[[2]string]specifiedFont
	counterContent         map[string]bool       // whether content that has a counter is written rightly
	ordered, expanded      []cascade.Declaration // scratch space for one element at a time
	matched, before, after []cascade.Rule
	path                   []*cascade.Bucket   // matching keys on the current ancestor chain
	host                   *Computed           // the parent's parent, a shadow root's host
	shapes                 map[*html.Node]bool // that others can refer to, and what they are in

	sheetState parser.SheetState
	namespaces map[*html.Node]map[string]string
	sheetURLs  map[*html.Node]*url.URL
	dark       bool                              // the scheme that the page prefers
	normal     bool                              // whether its scheme is dark where none is set
	registered map[string]*variable.Registration // checked @property rules
	metrics    map[*html.Node]ContainerMetrics
	probe      *containerProbe
	trace      *ruleTrace
	fonts      []FontRule
	palettes   map[paletteKey]paletteRule // @font-palette-values rules
	width      int
	height     int
	rules      []cascade.Rule
	index      map[string]*cascade.Bucket
	byAttr     bool
	excluded   bool
	counted    bool            // some value depends on how many siblings there are
	starts     bool            // some rule is from @starting-style
	missing    map[string]bool // keys of rules left out because no element has them
	edits      map[string]editReach
	givens     map[givenKey]string             // what values of typed custom properties compute to
	shorthands map[string][]parser.Declaration // the parts of values of animation
	candidates []int
	scopes     map[*html.Node]*html.Node
	trees      map[*html.Node]*selector.Tree
	parsed     map[string]parsedSheet // sheets that many shadow roots share
	tryTrees   map[*html.Node]map[string]parser.PositionTry
	framed     map[*html.Node]map[string]parser.Frames // keyframes by the root of their tree, if there are shadow trees
	matches    selector.Cache
	scopeRules []*selector.Scope
	counters   []counter

	counterTrees map[*html.Node]map[string]*counters.Style

	boxless   map[*html.Node]bool // elements with display: contents
	initials  map[reversal]int
	settled   bool                  // initials are known
	whole     bool                  // scripts read the styles, so those without boxes are kept
	late      map[*html.Node]func() // ::after content that follows the children
	quoted    int                   // depth of quote marks
	fence     int                   // how many counters are outside the nearest style containment
	none      int                   // depth inside display: none
	budget    int
	bytes     int
	element   *html.Node // whose declarations are being applied
	queryFor  *Computed  // receives font dependencies of a container condition
	root      *Computed
	faces     typography.Faces // for units that depend on a font
	bound     Fonts
	useSystem bool                // use local UI fonts while preparing the initial render
	highlight *highlight          // to compute as well, when a script asks
	record    bool                // keep the declarations that scripts read back
	motion    *Motion             // nil for a page at rest
	part      string              // of the element: the pseudo-element being styled
	alone     bool                // style one element without what is in it
	reading   *pseudoRead         // a style read for a pseudo-element with no box
	only      map[*html.Node]bool // the elements to style, if not all of them
	handed    map[string]bool     // the properties that some rule inherits
	collector cascade.Collector
}

func (a *resolver) elementKeys(n *html.Node, add func(string)) {
	add(syntax.ASCIILower(n.Data))
	if id := state.ElementID(n); id != "" {
		add("#" + id)
	}
	classes, _ := state.Attr(n, "class")
	for name := range strings.FieldsSeq(classes) {
		add("." + name)
	}
}

// tree returns the scope for the rules of a stylesheet node.
func (a *resolver) tree(n *html.Node) *selector.Tree {
	if a.scopes == nil {
		return nil
	}
	root := a.scopes[n]
	if a.trees[root] == nil {
		a.trees[root] = selector.NewTree(root, a.scopes, a.depth(n))
	}
	return a.trees[root]
}

// depth counts the shadow trees around a node.
func (a *resolver) depth(n *html.Node) int {
	depth := 0
	for root := a.scopes[n]; root != nil && root.Parent != nil; root = a.scopes[root.Parent] {
		depth++
	}
	return depth
}

// A page has room for this many rules, or for more when each of its shadow
// roots brings its own copy of a sheet.
const maxRules, maxShadowRules = 16_384, 1 << 17

// resetMatches starts a new pass after the DOM or its state may have changed.
func (a *resolver) resetMatches() {
	a.matches.Reset()
	clear(a.siblingIndex)
	for _, s := range a.scopeRules {
		s.Reset()
	}
}
