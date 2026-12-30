package style

import (
	"image/color"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/style/font"
	"github.com/elsebrowser/else/internal/dom/shadow"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func composed(t *testing.T, source string) (*html.Node, Map) {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	shadow.Compose(doc)
	return doc, Compute(doc)
}

// Cases from WPT css/selectors/featureless-006.html and featureless-007.html.
func TestShadowHostIsFeatureless(t *testing.T) {
	foreign := "@namespace url(http://example.org/ns);"
	own := "@namespace url(http://www.w3.org/1999/xhtml);"
	prefixed := "@namespace ns url(http://example.org/ns);"
	for _, tt := range []struct {
		prelude, selector string
		want              bool
	}{
		{"", "*", false},
		{"", "div", false},
		{"", ".host", false},
		{"", ":nth-of-type(1)", false},
		{"", ":host", true},
		{"", ":host(.host)", true},
		{"", ":host(.nope)", false},
		{"", ":not(:host)", false},
		{"", ":not(:not(:host))", true},
		{"", ":not(:not(:not(:host)))", false},
		{"", ":not(:is(:host, div))", false},
		{"", ":is(:not(:not(:host)))", true},
		{"", ":where(:host)", true},
		{"", ":not(div)", false},
		{"", ":not(span)", false},
		{"", ":not(.foo)", false},
		{"", ":not(:nth-of-type(99))", false},
		{"", ":not(:hover)", false},
		{"", ":not(:host.host)", false},
		{"", ":not(.foo:host)", false},
		{"", ":not(:host > .foo)", false},
		{"", ":not(:host(.nope))", true},
		{"", ":not(:host(.host))", false},
		{"", ":is(:not(:host(.nope)))", true},
		{"", ":has(.inner)", false},
		{"", ":host:has(.inner)", true},
		{"", ":host:has(> .inner)", true},
		{"", ":host:has(.light)", false},
		{"", ":not(:has(.inner))", false},
		{"", ":not(:host:has(.inner))", false},
		{"", ":not(:host:has(.nope))", true},
		{"", ":not(:has(.inner):host)", false},
		{"", ":not(:has(.nope):host)", true},
		{"", "[a]:host", false},
		{"", ":nth-child(1):host", false},
		{"", ":host:nth-child(1 of :host)", false},
		{"", "[a^='']:host", false},
		{"", ":nth-child(0):host", false},
		{"", ":nth-child(0 of :host)", false},
		{"", ":is(:not(body) > :host)", false},
		{"", "body > :host", false},
		{foreign, ":host", true},
		{own, ":host:host", true},
		{prefixed, ":host", true},
		{foreign, ":is(:host)", false},
		{own, ":where(:host)", false},
		{prefixed, ":not(:not(:host))", true},
		{foreign, ":host(.host)", false},
		{own, ":host(.host)", true},
		{prefixed, ":host(.host)", true},
	} {
		doc, styles := composed(t, `<!doctype html><body><div class=host><template shadowrootmode=open><style>`+tt.prelude+tt.selector+`{color:green}</style><div class=inner></div><slot></slot></template><p class=light></p></div>`)
		host := selector.QueryAll(doc, ".host")[0]
		if got := styles[host].Colour == (color.RGBA{0, 128, 0, 255}); got != tt.want {
			t.Errorf("%s%s matched the host: %v, want %v", tt.prelude, tt.selector, got, tt.want)
		}
	}
}

func TestShadowTreeScopesRules(t *testing.T) {
	green := color.RGBA{0, 128, 0, 255}
	doc, styles := composed(t, `<!doctype html><style>
		.inner, section > .named { color: red }
		.host > .light { color: green }
		.host > .light + .forwarded { background-color: green }
		.host > .named + .light { background-color: green }
		.host { color: green }
		.host:has(> .light) > .named { background-color: green }
	</style><body><div class=host><template shadowrootmode=open><style>
		:host { color: red; background-color: green }
		.light, body .inner, div > .inner { color: red }
		:host > .inner { background-color: green }
		section > slot { color: green }
		.fallback:first-child { color: green }
	</style><div class=inner></div><section><slot name=a><b class="fallback unused"></b></slot><slot name=a></slot></section><slot></slot><slot name=none><i class=fallback></i></slot>
	<span class=host><template shadowrootmode=closed><style>:host { color: green } .light { color: red }</style><slot></slot></template><slot></slot></span>
	<template><div class=host><template shadowrootmode=open>x</template></div></template>
	</template><p class=named slot=a></p><p class=light></p><p class=dropped slot=missing></p><p class="light forwarded"></p></div><div class=host><template shadowrootmode=open></template>
	<template shadowrootmode=open><i class=second></i></template></div>`)
	one := func(query string) *html.Node {
		t.Helper()
		found := selector.QueryAll(doc, query)
		if len(found) != 1 {
			t.Fatalf("%s found %d nodes", query, len(found))
		}
		return found[0]
	}
	for _, tt := range []struct {
		query      string
		colour, bg color.RGBA
	}{
		{"div.host:has(.inner)", green, green},
		{".inner", green, green},
		{".named", green, green},
		{"p.light:not(.forwarded)", green, color.RGBA{}},
		{".forwarded", green, green},
		{"span.host", green, color.RGBA{}},
		{"i.fallback", green, color.RGBA{}},
	} {
		c := styles[one(tt.query)]
		if c.Colour != tt.colour || c.Background != tt.bg {
			t.Errorf("%s has colour %v on %v, want %v on %v", tt.query, c.Colour, c.Background, tt.colour, tt.bg)
		}
	}
	if n := len(selector.QueryAll(doc, ".unused")); n != 0 {
		t.Errorf("%d unused fallback nodes remain", n)
	}
	// A child that no slot takes is still the host's, but is not rendered.
	if aside := one(".dropped").Parent; aside.DataAtom != atom.Template || styles[aside].Display != None {
		t.Errorf("an unassigned node is rendered in %s", aside.Data)
	}
	// Only the first template is a shadow root, and none inside a template.
	if one(".second").Parent.DataAtom != atom.Template || len(selector.QueryAll(doc, "template[shadowrootmode]")) != 2 {
		t.Error("an inert template was composed")
	}
}

// The shadow root between a host and what is in it has no style of its own.
func TestInheritFromHost(t *testing.T) {
	doc, styles := composed(t, `<!doctype html><style>.host { display: flex; padding-left: 7px }</style><body><div class=host><template shadowrootmode=open><style>.inner { display: inherit; padding-left: inherit }</style><div class=inner></div></template></div>`)
	for n := range doc.Descendants() {
		if class, _ := state.Attr(n, "class"); class == "inner" {
			if c := styles[n]; c.Contents || c.Display != Flex || c.Padding[3].Value != 7 {
				t.Errorf("display %v, contents %v, padding %v", c.Display, c.Contents, c.Padding)
			}
			return
		}
	}
	t.Fatal("no element")
}

// A sheet among the children of a host that no slot takes still applies.
func TestUnslottedSheet(t *testing.T) {
	doc, styles := composed(t, `<!doctype html><div><template shadowrootmode=open><i part=a></i></template><style>div::part(a) { color: green }</style></div>`)
	for n := range doc.Descendants() {
		if n.DataAtom == atom.I && styles[n].Colour.G != 128 {
			t.Errorf("the part has colour %v", styles[n].Colour)
		}
	}
}

func TestDefaultItalicIsSlanted(t *testing.T) {
	doc, styles := composed(t, `<!doctype html><em>x</em>`)
	for n := range doc.Descendants() {
		if n.DataAtom == atom.Em && (!styles[n].Italic || styles[n].slope != font.ItalicAngle) {
			t.Errorf("italic %v at %v degrees", styles[n].Italic, styles[n].slope)
		}
	}
}

func TestSharedShadowSelectorsAcrossRestyles(t *testing.T) {
	const component = `<x-card><template shadowrootmode=open><style>
 :host([data-on]) > section { width: 37px }
 :host([data-on]) ::slotted(b) { height: 19px }
 @scope (section) { @scope (:scope > div) to ([data-stop]) { i { color: green } } }
 </style><section><div><span><i></i></span></div><slot></slot></section>
 </template><b></b></x-card>`
	doc, _ := composed(t, "<!doctype html>"+component+component)
	hosts := selector.QueryAll(doc, "x-card")
	page := CompileViewport(doc, nil, 800, 600)
	styles, _ := page.All()
	for _, i := range []int{0, 1, 0, 1} {
		host := hosts[i]
		stop := selector.QueryAll(host, "span")[0]
		on := len(host.Attr) == 0
		if on {
			host.Attr = []html.Attribute{{Key: "data-on"}}
			stop.Attr = []html.Attribute{{Key: "data-stop"}}
		} else {
			host.Attr = nil
			stop.Attr = nil
		}
		if !page.Again(styles, nil, []*html.Node{host}) {
			t.Fatal("expected subtree restyle")
		}
		want, _ := CompileViewport(doc, nil, 800, 600).All()
		for _, n := range selector.QueryAll(doc, "section, b, i") {
			got, full := styles[n], want[n]
			if got.Width != full.Width || got.Height != full.Height || got.Colour != full.Colour {
				t.Fatalf("restyling host %d (on=%t) disagreed with full styles for %s", i, on, n.Data)
			}
		}
		section := styles[selector.QueryAll(host, "section")[0]]
		light := styles[selector.QueryAll(host, "b")[0]]
		inner := styles[selector.QueryAll(host, "i")[0]]
		if (section.Width.Pixels(800) == 37) != on || (light.Height.Pixels(600) == 19) != on || (inner.Colour.G == 128) == on {
			t.Fatalf("host %d (on=%t) got width %v, slotted height %v and scoped colour %v", i, on, section.Width, light.Height, inner.Colour)
		}
	}
}

func TestShadowContainerRestyle(t *testing.T) {
	doc, _ := composed(t, `<style>article {font-size: 10px}</style>
	<div><template shadowrootmode="open"><style>
		main {container-type: inline-size}
		@container (width > 200px) {article {font-size: 24px}}
		@container (width > 400px) {section {display: none}}
	</style><main><article><b></b></article><section><slot></slot></section></main>
	</template><span>assigned</span></div>`)
	cache := RenderCache{Initial: true}
	run, _ := cache.Compile(doc, nil, 800, 600, nil, nil, false)
	m, _ := run(nil)
	var main, bold *html.Node
	for n := range m {
		switch n.DataAtom {
		case atom.Main:
			main = n
		case atom.B:
			bold = n
		}
	}
	metrics := map[*html.Node]ContainerMetrics{main: {Width: 300, Inline: true}}
	if changed, ok := cache.RestyleContainers(m, metrics); !ok || !changed || m[bold].Size != 24 {
		t.Fatal("expected incremental inheritance inside the shadow tree")
	}
	metrics = map[*html.Node]ContainerMetrics{main: {Width: 500, Inline: true}}
	if _, ok := cache.RestyleContainers(m, metrics); ok {
		t.Fatal("expected full cascade across the slot")
	}
}
