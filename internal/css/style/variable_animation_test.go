package style

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

const registered = `
	@property --length { syntax: "<length>"; inherits: false; initial-value: 0px }
	@property --number { syntax: "<number>"; inherits: false; initial-value: 0 }
	@property --integer { syntax: "<integer>"; inherits: false; initial-value: 0 }
	@property --percentage { syntax: "<percentage>"; inherits: false; initial-value: 0% }
	@property --angle { syntax: "<angle>"; inherits: false; initial-value: 0deg }
	@property --color { syntax: "<color>"; inherits: true; initial-value: black }
	@property --lengths { syntax: "<length>#"; inherits: false; initial-value: 0px }
	@property --sizes { syntax: "<length-percentage>+"; inherits: false; initial-value: 0px }
	@property --numbers { syntax: "<number>+"; inherits: false; initial-value: 0 }
	@property --colors { syntax: "<color>+"; inherits: false; initial-value: black }
	@property --moves { syntax: "<transform-list>"; inherits: false; initial-value: scale(1) }
	@property --either { syntax: "<length> | <percentage>"; inherits: false; initial-value: 0px }
	@property --word { syntax: "<custom-ident>"; inherits: false; initial-value: none }
	@property --any { syntax: "*"; inherits: false }
`

func (m *moving) custom(id, name, want string) {
	m.t.Helper()
	if got := m.styles[m.node(id)].Variable(name); got != want {
		m.t.Errorf("at %vs %s of %s is %q, want %q", m.motion.Now, name, id, got, want)
	}
}

func TestCustomPropertiesInKeyframes(t *testing.T) {
	for _, test := range []struct{ name, from, to, want string }{
		{"--length", "10px", "30px", "15px"},
		{"--length", "1em", "60px", "30px"}, // of an element with a font of 20px
		{"--number", "1", "2", "1.25"},
		{"--integer", "0", "10", "3"},
		{"--percentage", "0%", "40%", "10%"},
		{"--angle", "0deg", "360deg", "90deg"},
		{"--color", "rgb(0, 0, 0)", "rgb(200, 100, 0)", "rgb(50, 25, 0)"},
		{"--color", "currentcolor", "black", "rgb(0, 96, 0)"},
		{"--lengths", "0px, 8px", "4px, 0px", "1px, 6px"},
		{"--lengths", "0px, 8px", "4px", "0px, 8px"},
		{"--sizes", "0px 40% 20px", "40% 0px 0%", "10% 30% calc(0% + 15px)"},
		{"--numbers", "0 8", "4 0", "1 6"},
		{"--colors", "black white", "white black", "rgb(64, 64, 64) rgb(191, 191, 191)"},
		{"--moves", "translateX(0px) scale(1)", "translateX(8px) scale(3)", "translateX(2px) scale(1.5)"},
		{"--either", "0px", "40%", "0px"},
		{"--word", "first", "second", "first"},
		{"--any", "0px", "40px", "0px"},
		{"--unknown", "0px", "40px", "0px"},
		{"--length", "wrong", "40px", "10px"}, // from its first value
	} {
		m := movingPage(t, registered+`@keyframes k { from { `+test.name+`: `+test.from+` } to { `+test.name+`: `+test.to+` } }
			div { color: rgb(0, 128, 0); font-size: 20px; animation: k 4s linear both }`, `<div id=a>x</div>`)
		m.at(1)
		m.custom("a", test.name, test.want)
	}
}

func TestUnregisteredPropertiesFlip(t *testing.T) {
	m := movingPage(t, registered+`@keyframes k { from { --x: 10px; --any: 10px; --word: first } to { --x: 30px; --any: 30px; --word: second } }
		div { animation: k 4s linear both; width: var(--x) }`, `<div id=a>x</div>`)
	for _, step := range []struct {
		at         float64
		size, word string
	}{{1.9, "10px", "first"}, {2, "30px", "second"}, {5, "30px", "second"}} {
		m.at(step.at)
		m.custom("a", "--x", step.size)
		m.custom("a", "--any", step.size)
		m.custom("a", "--word", step.word)
	}
}

// Whatever refers to an animated value follows it, on the element and in it.
func TestReferencesFollowAnimatedProperties(t *testing.T) {
	m := movingPage(t, registered+`
		@keyframes k { to { --color: rgb(200, 0, 0); --length: 40px; --angle: 180deg; --number: var(--twin) } }
		@keyframes twin { to { --twin: 8 } }
		@property --twin { syntax: "<number>"; inherits: false; initial-value: 0 }
		#a { animation: k 4s linear both, twin 4s linear both; background-color: var(--color); width: var(--length); background-image: linear-gradient(var(--angle), red, blue) }
		p { background-color: var(--color) }`, `<div id=a><p id=in>x</p></div>`)
	m.at(1)
	m.red("a", 50)
	m.red("in", 50)
	m.custom("a", "--angle", "45deg")
	m.custom("a", "--number", "0.5") // a quarter of the way to 2
	if got := m.styles[m.node("a")].Width.Value; got != 10 {
		t.Errorf("the width is %v, want 10", got)
	}
	m.at(4)
	m.red("in", 200)
	m.custom("a", "--number", "8")
}

func TestImportantPropertiesDoNotAnimate(t *testing.T) {
	m := movingPage(t, registered+`@keyframes k { to { --length: 40px } } div { --length: 5px !important; animation: k 4s linear both }`, `<div id=a>x</div>`)
	m.at(2)
	m.custom("a", "--length", "5px")
}

func TestAnimationsBuildOnOthers(t *testing.T) {
	for _, test := range []struct{ how, name, own, from, to, want string }{
		{"replace", "--length", "100px", "10px", "30px", "20px"},
		{"add", "--length", "100px", "10px", "30px", "120px"},
		{"accumulate", "--length", "100px", "10px", "30px", "120px"},
		{"add", "--color", "rgb(10, 20, 30)", "rgb(0, 0, 0)", "rgb(100, 100, 250)", "rgb(60, 70, 155)"},
		{"add", "--moves", "translateX(5px)", "scale(1)", "scale(3)", "translateX(5px) scale(2)"},
		{"accumulate", "--moves", "scale(2)", "scale(1)", "scale(3)", "scale(3)"},
		{"add", "--word", "own", "first", "second", "second"},
	} {
		m := movingPage(t, registered+`@keyframes k { from { `+test.name+`: `+test.from+` } to { `+test.name+`: `+test.to+` } }
			div { `+test.name+`: `+test.own+`; animation: k 4s linear both; animation-composition: `+test.how+` }`, `<div id=a>x</div>`)
		m.at(2)
		m.custom("a", test.name, test.want)
	}
	m := movingPage(t, registered+`@keyframes one { from, to { --length: 10px } } @keyframes two { from, to { --length: 5px; animation-composition: add } }
		div { animation: one 4s, two 4s }`, `<div id=a>x</div>`)
	m.at(1)
	m.custom("a", "--length", "15px")
}

func TestCustomPropertiesHaveTransitions(t *testing.T) {
	for _, test := range []struct{ name, from, to, want string }{
		{"--length", "10px", "30px", "15px"},
		{"--length", "1em", "60px", "30px"},
		{"--number", "1", "2", "1.25"},
		{"--integer", "0", "1", "0"},
		{"--integer", "0", "10", "3"},
		{"--angle", "0deg", "360deg", "90deg"},
		{"--color", "rgb(0, 0, 0)", "rgb(200, 100, 0)", "rgb(50, 25, 0)"},
		{"--lengths", "0px, 8px", "4px, 0px", "1px, 6px"},
		{"--lengths", "0px, 8px", "4px", "4px"},
		{"--word", "first", "second", "second"},
		{"--unknown", "0px", "40px", "40px"},
	} {
		for _, target := range []string{"all", test.name} {
			m := movingPage(t, registered+`div { font-size: 20px; `+test.name+`: `+test.from+`; transition: `+target+` 4s linear } .on { `+test.name+`: `+test.to+` }`, `<div id=a>x</div>`)
			m.set("a", "class", "on")
			m.at(1)
			m.custom("a", test.name, test.want)
			m.at(4)
			m.custom("a", test.name, test.to)
		}
	}
}

// set changes an attribute, after which the whole page is styled again.
func (m *moving) set(id, name, value string) {
	n := m.node(id)
	n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool { return a.Key == name })
	n.Attr = append(n.Attr, html.Attribute{Key: name, Val: value})
	m.cascade()
}

func TestTransitionsTurnBack(t *testing.T) {
	m := movingPage(t, registered+`div { transition: --length 4s linear; width: var(--length) } .on { --length: 40px }`, `<div id=a>x</div>`)
	m.set("a", "class", "on")
	m.at(1)
	m.custom("a", "--length", "10px")
	if got := m.styles[m.node("a")].Width.Value; got != 10 {
		t.Errorf("the width is %v, want 10", got)
	}
	m.set("a", "class", "")
	m.at(1.5)
	m.custom("a", "--length", "5px")
	m.at(2)
	m.custom("a", "--length", "0px")
}

func TestTransitionsInSteps(t *testing.T) {
	m := movingPage(t, registered+`div { --length: 100px }`, `<div id=a>x</div>`)
	m.set("a", "style", "transition: --length steps(2, start) 100s; --length: 200px")
	m.custom("a", "--length", "150px")
}

func TestInheritedTransitions(t *testing.T) {
	m := movingPage(t, registered+`div { --length: 100px } #a { transition: --length 100s linear -50s } #b { transition: inherit }`, `<div id=a><div id=b>x</div></div>`)
	m.set("b", "style", "--length: 200px")
	m.custom("b", "--length", "150px")
}

func TestTransformListsOfTwoLengths(t *testing.T) {
	m := movingPage(t, registered+`@keyframes a { from { --moves: rotate(10deg) } to { --moves: rotate(30deg) scale(3) } } #a { animation: a 2s linear }`, `<div id=a>x</div>`)
	m.at(1)
	m.custom("a", "--moves", "rotate(20deg) scale(2)")
}

func TestDiscreteTransitionsWhenAllowed(t *testing.T) {
	m := movingPage(t, registered+`div { --word: first; --x: 1; transition: all 4s linear allow-discrete } .on { --word: second; --x: 2 }`, `<div id=a>x</div>`)
	m.set("a", "class", "on")
	m.at(1)
	m.custom("a", "--word", "first")
	m.custom("a", "--x", "1")
	m.at(3)
	m.custom("a", "--word", "second")
	m.custom("a", "--x", "2")
}

// A value that an element inherits while it moves does not start a transition
// of its own at each step.
func TestInheritedValuesMoveOnce(t *testing.T) {
	m := movingPage(t, registered+`#a { --color: rgb(0, 0, 0); transition: --color 4s linear } #a.on { --color: rgb(200, 0, 0) }
		p { background-color: var(--color); transition: all 4s linear }`, `<div id=a><p id=in>x</p></div>`)
	m.set("a", "class", "on")
	m.at(1)
	m.red("in", 50)
	m.at(2)
	m.red("in", 100)
	m.at(4)
	m.red("in", 200)
}

func TestAttributesStayPrivateOnTheMove(t *testing.T) {
	m := movingPage(t, `@keyframes k { from, to { --x: attr(title) } } div { animation: k 4s; background-image: url(var(--x)); list-style-image: image-set(var(--x)) }`, `<div id=a title="https://example.com/">x</div>`)
	m.at(1)
	if got := m.styles[m.node("a")].Inherited.vars.Expand("image-set(var(--x))"); got != "" {
		t.Errorf("an attribute reached an address: %q", got)
	}
}

// An address a sheet wrote out in full may stand beside an attribute, as the
// attribute chose none of it.
func TestWrittenAddressBesideAttribute(t *testing.T) {
	m := movingPage(t, `div { --x: attr(title) }`, `<div id=a title="https://example.com/">x</div>`)
	vars := m.styles[m.node("a")].Inherited.vars
	for value, kept := range map[string]bool{
		`url(a.png) "before " attr(title)`:                                                    true,
		`image-set("a.png" 1x) var(--x)`:                                                      true,
		`if(style(--x: attr(title)): url(a.png))`:                                             false,
		`-webkit-image-set(url(a.png) attr(title))`:                                           false,
		`image-set(linear-gradient(attr(shade type(<color>), red), black) 1x, url(a.png) 2x)`: true,
		`url(a.png) image-set(var(--x))`:                                                      false,
		`url(a.png) var(--x) url(var(--x))`:                                                   false,
	} {
		if got := vars.Expand(value); (got != "") != kept {
			t.Errorf("%s became %q, kept %v", value, got, kept)
		}
	}
}

// TestAlikeElementsMoveApart checks that elements with the values of one rule
// don't share what one of them changes to.
func TestAlikeElementsMoveApart(t *testing.T) {
	m := movingPage(t, registered+`div { --length: 10px; --number: 1 } .on { transition: --length 4s linear; --length: 50px }`, `<div id=a>x</div><div id=b>y</div><div id=c>z</div>`)
	m.motion.Now = 1
	m.set("b", "class", "on")
	m.at(3)
	m.custom("b", "--length", "30px")
	m.custom("b", "--number", "1")
	for _, id := range []string{"a", "c"} {
		m.custom(id, "--length", "10px")
	}
	m.at(9)
	m.set("a", "class", "on")
	m.at(10)
	m.custom("a", "--length", "20px")
	m.custom("b", "--length", "50px")
	m.custom("c", "--length", "10px")
}

// BenchmarkTypedProperties styles a page whose elements all have registered
// properties of their own, as those of Tailwind do.
func BenchmarkTypedProperties(b *testing.B) {
	var css, given strings.Builder
	for i := range 50 {
		fmt.Fprintf(&css, "@property --p%d { syntax: \"<length>\"; inherits: false; initial-value: 0px }", i)
		fmt.Fprintf(&given, "--p%d: %dpx;", i, i)
	}
	root, err := html.Parse(strings.NewReader("<!doctype html><style>" + css.String() + "@keyframes k { to { top: 1px } } div {" + given.String() + "transition: opacity 1s; animation: k 2s linear 1s }</style>" + strings.Repeat("<div>x</div>", 500)))
	if err != nil {
		b.Fatal(err)
	}
	run, _ := CompileMoving(root, nil, 800, 600, nil, &Motion{}, false)
	for b.Loop() {
		run(nil)
	}
}

// A pseudo-element can take the lists of animations of its element.
func TestInheritedAnimationLists(t *testing.T) {
	m := movingPage(t, `@keyframes k { 50% { --x: on } }
		div::after { content: ""; --x: off; animation: none 50s linear infinite, k 100s step-end infinite; animation-play-state: paused; animation-delay: inherit }`,
		`<div id=a style="animation-delay:-50s">x</div>`)
	m.at(0)
	after := m.styles[m.node("a")].After
	if after == nil {
		t.Fatal("there is no ::after")
	}
	if got := m.styles[after].Variable("--x"); got != "on" {
		t.Errorf("--x after the element is %q, as if it had no delay", got)
	}
}
