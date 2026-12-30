package style

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestContainerQueries(t *testing.T) {
	const page = `<style>
section{container:outer/size;--tone:dark;--size:20px;font-size:20px}
div{container:inner/inline-size scroll-state;--tone:light}
</style><section><div><p></p></div></section>`
	for query, want := range map[string]bool{
		"(width > 90px)":                           true,
		"(inline-size >= 5em)":                     true, // of the container's font
		"(calc(1em + 1px) < width < 101px)":        true,
		"(width > 100px)":                          false,
		"(height: 200px)":                          true, // of the outer one
		"(orientation: landscape)":                 true,
		"inner (height > 0px)":                     false, // it has no height to ask for
		"outer (width: 300px)":                     true,
		"outer":                                    true,
		"other":                                    false,
		"not (width > 100px)":                      true,
		"not (unknown: 1px)":                       false,
		"(unknown) or (width > 1px)":               false,
		"(width > var(--size))":                    true,
		"inner style(--tone: var(--x, light))":     true,
		"outer style(--tone: light !important)":    false,
		"style(--size) and style(--tone: light)":   true,
		"style(--tone: light)":                     true,
		"style(--tone: dark)":                      false,
		"outer style(--tone: dark)":                true,
		"outer style(--tone)":                      true,
		"style(--none)":                            false,
		"not style(--tone: dark)":                  true,
		"style(--size > 10px)":                     true,
		"style(--tone: light) and (width)":         true,
		"style(--tone: light !important)":          true,
		"style(--none: var(--other))":              true, // neither has a value
		"style(--none: ident(\"a\" random(1, 2)))": false,
		"style(--tone: var(--other))":              false,
		"not style(--tone: dark;)":                 false,
		"not style(10px < 1em > 1px)":              false,
		"not style(< 1em)":                         false,
		"not style(10px < 1em !)":                  false,
		"other (width), inner (width)":             true,
		"scroll-state(scrollable: bottom)":         true,
		"scroll-state(scrollable: right)":          false,
		"scroll-state(stuck: top)":                 false,
		"scroll-state(not (stuck: top))":           true,
		"outer (width) { @container (width<9px)":   false,
		"outer (width) { @container (width>9px)":   true,
	} {
		root, err := html.Parse(strings.NewReader(page))
		if err != nil {
			t.Fatal(err)
		}
		var target *html.Node
		metrics := map[*html.Node]ContainerMetrics{}
		for n := range root.Descendants() {
			switch n.Data {
			case "section":
				metrics[n] = ContainerMetrics{Width: 300, Height: 200, Inline: true, Block: true}
			case "div":
				metrics[n] = ContainerMetrics{Width: 100, Inline: true, ScrollableY: true}
			case "p":
				target = n
			case "style":
				n.FirstChild.Data += "@container " + query + "{p{color:red}}" + strings.Repeat("}", strings.Count(query, "{"))
			}
		}
		styles, _ := ComputeViewport(root, nil, 800, 600, metrics, nil)
		if got := styles[target].Colour.R == 255; got != want {
			t.Errorf("%s: %v", query, got)
		}
	}
}

// An element is a container for its own pseudo-elements, and a style query
// needs no layout.
func TestContainerPseudoElement(t *testing.T) {
	root, _ := html.Parse(strings.NewReader(`<style>p{--tone:dark}@container style(--tone:dark){p{color:red}p::before{content:"x"}}</style><p></p>`))
	styles, _ := ComputePage(root, nil, 800)
	for n, c := range styles {
		if n.Data == "p" && (c.Before == nil || c.Colour.R != 0) {
			t.Error("the pseudo-element doesn't match, or the element does")
		}
	}
}

func TestRenderCacheRechecksContainerAndViewport(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<!doctype html><style>
	main{container-type:inline-size}
	@media(min-width:600px){@container(width>300px){.item{color:red}}}
	</style><main><div><p class="item">Text</p></div></main>`))
	if err != nil {
		t.Fatal(err)
	}
	var main, p *html.Node
	for n := range root.Descendants() {
		switch n.Data {
		case "main":
			main = n
		case "p":
			p = n
		}
	}
	var cache RenderCache
	for _, test := range []struct{ width, container int }{{800, 0}, {800, 450}, {800, 200}, {400, 450}, {800, 450}} {
		var metrics map[*html.Node]ContainerMetrics
		if test.container > 0 {
			metrics = map[*html.Node]ContainerMetrics{main: {Width: float64(test.container), Inline: true}}
		}
		run, _ := cache.Compile(root, nil, test.width, 600, metrics, nil, false)
		styles, _ := run(nil)
		if red := styles[p].Colour.R == 255; red != (test.width >= 600 && test.container > 300) {
			t.Fatalf("viewport %d, container %d: red %v", test.width, test.container, red)
		}
	}
}

func TestRestyleContainers(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<!doctype html><style>
		main, section {container-type:inline-size}
		aside::before, b::before {content:"keep"}
		div {width:50cqw}
		@container (width > 300px) {
			article {font-size:24px}
			article::before {content:"wide"}
			span {display:none}
		}
		@container (width > 100px) {b {width:40px}}
	</style><aside></aside><main><article><i>x</i><span><em>y</em></span></article>
	<div></div></main><section><b></b></section>`))
	if err != nil {
		t.Fatal(err)
	}
	nodes := map[string]*html.Node{}
	for n := range root.Descendants() {
		if n.Type == html.ElementNode {
			nodes[n.Data] = n
		}
	}
	cache := RenderCache{Initial: true}
	run, _ := cache.Compile(root, nil, 800, 600, nil, nil, false)
	m, _ := run(nil)
	stable := m[nodes["aside"]].Before
	update := func(width int) {
		t.Helper()
		metrics := map[*html.Node]ContainerMetrics{
			nodes["main"]:    {Width: float64(width), Inline: true},
			nodes["section"]: {Width: 150, Inline: true},
		}
		if _, ok := cache.RestyleContainers(m, metrics); !ok {
			t.Fatal("unexpected full cascade")
		}
		if stable == nil || m[nodes["aside"]].Before != stable {
			t.Fatal("restyled an unrelated branch")
		}
		if got := m[nodes["div"]].Width.Pixels(800); got != width/2 {
			t.Fatalf("50cqw resolved to %dpx", got)
		}
	}
	update(400)
	wide := m[nodes["article"]].Before
	if _, ok := m[nodes["em"]]; ok || wide == nil || m[nodes["i"]].Size != 24 {
		t.Fatal("wide branch did not update its descendants")
	}
	b := m[nodes["b"]]
	if b.Before == nil || b.Width.Pixels(800) != 40 {
		t.Fatal("second container query failed")
	}
	update(200)
	if _, ok := m[wide]; ok || m[nodes["article"]].Before != nil || m[nodes["i"]].Size == 24 {
		t.Fatal("stale pseudo or inherited style")
	}
	if _, ok := m[nodes["em"]]; !ok {
		t.Fatal("hidden descendant was not restored")
	}
	if m[nodes["b"]].Before != b.Before {
		t.Fatal("revisited the unchanged container")
	}
	cache.EndProbe()
	base, _ := run(nil)
	if base[nodes["div"]].Width.Pixels(800) != 400 {
		t.Fatal("retained measurements leaked into base styles")
	}
}

func TestScriptContainerRestyle(t *testing.T) {
	root, _ := html.Parse(strings.NewReader(`<!doctype html><style>
		main {container-type:inline-size}
		aside::before {content:"stable"}
		section {display:none}
		span {width:50cqw}
		@container (width > 300px) {section[data-wide] {font-size:24px}}
	</style><aside></aside><main><section><span>x</span></section></main>`))
	body := root.LastChild.LastChild
	aside, main := body.FirstChild, body.LastChild
	section, span := main.FirstChild, main.FirstChild.FirstChild
	page := CompileViewport(root, nil, 800, 600)
	clock := &Motion{Script: &Script{}}
	page.Watch(clock)
	for _, width := range []float64{400, 200, 350, 400} {
		section.Attr = nil
		if width != 350 {
			section.Attr = []html.Attribute{{Key: "data-wide"}}
		}
		m, _ := page.All()
		stable := m[aside].Before
		metrics := map[*html.Node]ContainerMetrics{main: {Width: width, Inline: true}}
		if _, ok := page.RestyleContainers(m, metrics); !ok || stable == nil || m[aside].Before != stable {
			t.Fatal("expected to retain the unrelated branch")
		}
		clock.Commit()
		want, _ := CompileMeasuredViewport(root, nil, 800, 600, metrics, nil)()
		if got, ok := m[span]; !ok || got.Width != want[span].Width || got.Size != want[span].Size || got.Size == 0 {
			t.Fatalf("hidden descendant at %gpx: size %g width %v, want %g and %v", width, got.Size, got.Width, want[span].Size, want[span].Width)
		}
	}
}

func TestContainerCounterFallback(t *testing.T) {
	root, _ := html.Parse(strings.NewReader(`<style>
	main {container-type:inline-size}
	@container (width > 100px) {p {counter-increment: chapter}}
	aside::before {content:counter(chapter)}
	</style><main><p></p><aside></aside></main>`))
	cache := RenderCache{Initial: true}
	run, _ := cache.Compile(root, nil, 800, 600, nil, nil, false)
	m, _ := run(nil)
	for n := range m {
		if n.Data == "main" {
			if _, ok := cache.RestyleContainers(m, map[*html.Node]ContainerMetrics{n: {Width: 200, Inline: true}}); ok {
				t.Fatal("missed counter dependency outside the branch")
			}
			return
		}
	}
	t.Fatal("missing container")
}

func TestContainerBreakpointChanges(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<!doctype html><style>
		html {font-size:20px}
		main {container-type:inline-size}
		p::before {content:"keep"}
		@container (width >= 20rem) {p {width:50px}}
		@container (width >= 30rem) {p {width:80px}}
	</style><main><p>test</p></main>`))
	if err != nil {
		t.Fatal(err)
	}
	var main, para *html.Node
	for n := range root.Descendants() {
		switch n.Data {
		case "main":
			main = n
		case "p":
			para = n
		}
	}
	cache := RenderCache{Initial: true}
	run, _ := cache.Compile(root, nil, 800, 600, nil, nil, false)
	m, _ := run(nil)
	defer cache.EndProbe()
	for _, test := range []struct {
		width, want int
		changed     bool
	}{
		{350, 0, false}, {400, 50, true}, {500, 50, false}, {620, 80, true}, {610, 80, false}, {500, 50, true}, {300, 0, true},
	} {
		before := m[para].Before
		changed, ok := cache.RestyleContainers(m, map[*html.Node]ContainerMetrics{main: {Width: float64(test.width), Inline: true}})
		if !ok || changed != test.changed || !changed && (before == nil || before != m[para].Before) {
			t.Fatalf("at %dpx, changed = %v, ok = %v, want changed = %v", test.width, changed, ok, test.changed)
		}
		if got := m[para].Width.Pixels(800); got != test.want {
			t.Fatalf("at %dpx got width %d, want %d", test.width, got, test.want)
		}
	}
}

// A colour that a rule registers follows the container's colour scheme.
func TestContainerColourScheme(t *testing.T) {
	for scheme, want := range map[string]string{"light": "white", "dark": "black"} {
		root, _ := html.Parse(strings.NewReader(`<style>@property --c{syntax:"<color>";inherits:false;initial-value:red}
div{color-scheme:` + scheme + `;--c:light-dark(white,black)}@container style(--c:` + want + `){p{color:red}}</style><div><p></p></div>`))
		styles, _ := ComputePage(root, nil, 800)
		for n, c := range styles {
			if n.Data == "p" && c.Colour.R != 255 {
				t.Errorf("%s doesn't match %s", scheme, want)
			}
		}
	}
}

func TestContainerText(t *testing.T) {
	for query, want := range map[string]string{
		"STyle( --Foo :bar  baz)":            "style(--Foo: bar  baz)",
		"style(--a:)":                        "style(--a: )",
		"style((--a: B) OR ( prop: val  ))":  "style((--a: B) or ( prop: val  ))",
		`style(100px  > --\{a >10px)`:        `style(100px > --\{a > 10px)`,
		"style(attr(a type(<number>))<=--b)": "style(attr(a type(<number>)) <= --b)",
		"( Min-Width:10px )":                 "(min-width: 10px)",
	} {
		if _, got, ok := ContainerText(query); !ok || got != want {
			t.Errorf("%s is %q, not %q", query, got, want)
		}
	}
}

func TestDetachedContainerRestyle(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<style>
		main {container-type:inline-size}
		div {position:absolute}
		@container (width > 200px) {div {width:80px}}
		@container (width > 400px) {div {container-type:inline-size}}
	</style><main><div></div></main>`))
	if err != nil {
		t.Fatal(err)
	}
	cache := RenderCache{Initial: true}
	run, _ := cache.Compile(root, nil, 800, 600, nil, nil, false)
	m, _ := run(nil)
	var main, div *html.Node
	for n := range m {
		switch n.Data {
		case "main":
			main = n
		case "div":
			div = n
		}
	}
	for _, width := range []float64{300, 500} {
		measure, ok := cache.RestyleContainers(m, map[*html.Node]ContainerMetrics{main: {Width: width, Inline: true}})
		if !ok || measure != (width == 500) || m[div].Width.Pixels(800) != 80 {
			t.Fatalf("at %gpx, remeasure = %v, ok = %v", width, measure, ok)
		}
	}
}

// Placeholder text goes the way of its field.
func TestPlaceholderProperties(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<style>input{writing-mode:vertical-rl}input::placeholder{text-orientation:upright;direction:rtl;color:red}</style><input>`))
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range Compute(root) {
		if n.Data == "input" && (c.Placeholder == nil || c.Placeholder.UprightText || c.Placeholder.RTL || c.Placeholder.Colour.R != 255) {
			t.Errorf("got %+v", c.Placeholder)
		}
	}
}

// A pseudo-element before or after an element that generates no box has none
// for its content, as it does when read from the styles of the page.
func TestReadPseudoContent(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<style>p::after{content:"x"}</style><p>a</p>`))
	if err != nil {
		t.Fatal(err)
	}
	var p *html.Node
	for n := range root.Descendants() {
		if n.Data == "p" {
			p = n
		}
	}
	page := CompileViewport(root, nil, 800, 600)
	for name, want := range map[string]string{"before": "content: none;", "after": `content: "x";`, "marker": "content: normal;"} {
		c, ok := page.ReadPseudo(p, name, nil)
		if !ok || !strings.Contains(c.CSS(), want) {
			t.Errorf("%s: want %s in %.40s", name, want, c.CSS())
		}
	}
}

func TestAnchoredFallbackQueries(t *testing.T) {
	c := &Computed{Anchor: &Anchoring{Tries: []PositionTry{
		{name: "--Panel", flips: []string{"flip-inline", "flip-block"}},
		{area: [2]string{"right", "span-bottom"}},
	}}}
	for _, tc := range []struct {
		choice       int
		arg          string
		match, known bool
	}{
		{0, "fallback: none", true, true},
		{0, "fallback", false, true},
		{1, "fallback: --Panel flip-inline flip-block", true, true},
		{1, "fallback: --Panel flip-block flip-inline", false, true},
		{1, "fallback: --panel flip-inline flip-block", false, true},
		{1, "fallback: --Panel", false, true},
		{2, "fallback: span-bottom", true, true},
		{2, "fallback: any inline-end", true, true},
		{2, "fallback: left", false, true},
		{2, "fallback: any none", false, false},
		{2, "not (fallback: 1)", false, false},
	} {
		got, known := (ContainerMetrics{Fallback: tc.choice}).anchored(tc.arg, c)
		if known != tc.known || known && got != tc.match {
			t.Errorf("choice %d, %q got (%v,%v) want (%v,%v)", tc.choice, tc.arg, got, known, tc.match, tc.known)
		}
	}
}
