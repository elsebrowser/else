package style

import (
	"image/color"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/memo"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func TestCascadeSources(t *testing.T) {
	for name, tc := range map[string]struct{ page, want string }{
		"layer named in a scope":     {`<style>@scope (p) { @layer a, b; @layer b { :scope {color:green} } } @layer a { p {color:red} }</style><p id=x>`, "rgb(0, 128, 0)"},
		"all inherits":               {`<style>div {color:green} p {color:red; all:inherit}</style><div><p id=x></div>`, "rgb(0, 128, 0)"},
		"visited link gets a colour": {`<style>a:visited {color:green}</style><a href="" id=x>`, "rgb(0, 128, 0)"},
		"visited link in a scope":    {`<style>@scope (:visited) { :scope {color:green} } @scope (:link) { :scope {color:red} }</style><a href="" id=x>`, "rgb(0, 128, 0)"},
		"host outside a shadow tree": {`<style>p {color:green} :host p {color:red}</style><p id=x>`, "rgb(0, 128, 0)"},
	} {
		c := styled(t, tc.page)
		if got := colour.LegacyText(color.NRGBA(c.Colour)); got != tc.want {
			t.Errorf("%s: got %s, want %s", name, got, tc.want)
		}
	}
	// Only colours can show that a link was visited.
	if c := styled(t, `<style>a:visited {width:50px; display:block; all:unset}</style><a href="" id=x>`); c.Width.Set || c.Display != Inline || !c.Underline {
		t.Errorf("a visited link got width %v, display %v, underline %v", c.Width, c.Display, c.Underline)
	}
}

func TestReloadExclusions(t *testing.T) {
	var hints memo.Hints
	const rules = `
 @media (min-width:600px){.missing{width:1px}}
 @media (prefers-reduced-motion:reduce){p{width:2px}}
 @layer base { .outside p, .absent {width:3px} }
 .other { color:red }
 p, .unused {width:40px}
 .absent {width:80px}
 `
	check := func(src, class string, width, want int, hit bool) {
		t.Helper()
		root, err := nethtml.Parse(strings.NewReader(`<!doctype html><style>` + src + strings.Repeat(" ", 512) + `</style><p class="` + class + `">test</p>`))
		if err != nil {
			t.Fatal(err)
		}
		cache := RenderCache{Initial: true, Hints: &hints}
		run, _ := cache.Compile(root, nil, width, 600, nil, nil, false)
		defer cache.EndProbe()
		m, _ := run(nil)
		if got := cache.probe.page.a.excluded; got != hit {
			t.Fatalf("cache hit = %t, want %t", got, hit)
		}
		for n, c := range m {
			if n.Data == "p" {
				if got := c.Width.Pixels(width); got != want {
					t.Fatalf("width %d, want %d", got, want)
				}
				if hit && cache.probe.page.a.restyleRoot(n, "class", class, "absent") != nil {
					t.Fatal("class edit reused a filtered cascade")
				}
				return
			}
		}
		t.Fatal("missing paragraph")
	}
	check(rules, "visible", 800, 40, false)
	check(rules, "visible", 800, 40, true)
	check(rules, "absent", 800, 80, false)
	check(rules, "visible", 400, 40, false)
	check(strings.Replace(rules, "40px", "70px", 1), "visible", 800, 70, false)
	old := media.ReducedMotion()
	defer media.ReduceMotion(old)
	media.ReduceMotion(!old)
	check(rules, "visible", 800, 40, false)
}

func TestOnlyConstantNumbersAreCached(t *testing.T) {
	var a resolver
	c := Computed{Inherited: Initial()}
	c.Size = 10
	eval := func(value, want string) {
		t.Helper()
		if got, ok := a.numbers(&c, &c, 16, "width", value); !ok || got != want {
			t.Fatalf("%s = %q, want %s", value, got, want)
		}
	}
	eval("calc(2px + 3px)", "5px")
	eval("calc(1em + 1px)", "11px")
	c.Size = 20
	eval("calc(1em + 1px)", "21px")
	if len(a.constants) != 1 {
		t.Fatal(a.constants)
	}
}

// inherit takes the parent's value even after another value for the property.
func TestInheritAfterAnotherValue(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
		div {letter-spacing: 3px; word-spacing: 4px; text-transform: uppercase; white-space: pre; text-align: right; visibility: hidden; border-spacing: 7px;
			border: 5px dotted red; background-size: 9px}
		p {letter-spacing: 0; word-spacing: 0; text-transform: none; white-space: normal; text-align: left; visibility: visible; border-spacing: 0; border: 1px solid blue; background-size: 1px}
		p {letter-spacing: inherit; word-spacing: inherit; text-transform: inherit; white-space: inherit; text-align: unset; visibility: inherit; border-spacing: inherit;
			border-left-width: inherit; border-top-style: inherit; border-color: inherit; background-size: inherit}
	</style><div><p>x</p></div>`))
	if err != nil {
		t.Fatal(err)
	}
	var div, p Computed
	for n, c := range Compute(page.DOM) {
		switch n.DataAtom {
		case atom.Div:
			div = c
		case atom.P:
			p = c
		}
	}
	if p.LetterSpacing != 3 || p.WordSpacing != 4 || p.TextTransform != "uppercase" || p.Space != Pre || p.Align != "right" || !p.Invisible || p.BorderSpacing != div.BorderSpacing {
		t.Errorf("text: %+v", p.Inherited)
	}
	b := p.Borders
	if b[3].SpecifiedWidth != 5 || b[1].SpecifiedWidth != 1 || b[0].Style != "dotted" || b[3].Style != "solid" || b[2].Colour != div.Borders[2].Colour {
		t.Errorf("borders: %+v", b)
	}
	if len(p.Backgrounds.Sizes) != 1 || p.Backgrounds.Sizes[0] != div.Backgrounds.Sizes[0] {
		t.Errorf("background: %+v", p.Backgrounds)
	}
}
