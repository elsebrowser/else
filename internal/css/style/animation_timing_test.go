package style

import (
	"math"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

// moving is a page with a clock, for a test.
type moving struct {
	t      *testing.T
	root   *html.Node
	motion *Motion
	styles Map
	again  *Moving
}

func TestEmLengthFollowsInheritedFontTransition(t *testing.T) {
	m := movingPage(t, `#a { font-size: 20px; transition: font-size 2s linear }
		#b { width: 2em; transition: width 4s linear }`, `<div id=a><div id=b></div></div>`)
	m.set("a", "style", "font-size: 30px")
	for second, want := range []float64{40, 50, 60} {
		m.motion.Now = float64(second)
		m.cascade()
		if got := m.styles[m.node("b")].Width.Value; got != want {
			t.Errorf("at %ds width = %v, want %v", second, got, want)
		}
	}
}

func movingPage(t *testing.T, css, body string) *moving {
	t.Helper()
	root, err := html.Parse(strings.NewReader("<!doctype html><style>" + css + "</style>" + body))
	if err != nil {
		t.Fatal(err)
	}
	m := &moving{t: t, root: root, motion: &Motion{}}
	m.cascade()
	return m
}

func (m *moving) cascade() {
	run, again := CompileMoving(m.root, nil, 800, 600, nil, m.motion, false)
	m.styles, _ = run(nil)
	m.motion.Commit()
	m.again = again
}

func (m *moving) at(seconds float64) {
	m.t.Helper()
	m.motion.Now = seconds
	if _, ok := m.again.Advance(m.styles, nil, nil); !ok {
		m.t.Fatalf("at %vs the whole page had to be styled", seconds)
	}
}

func (m *moving) node(id string) *html.Node {
	for n := range m.root.Descendants() {
		if v, _ := state.Attr(n, "id"); v == id {
			return n
		}
	}
	m.t.Fatalf("no element %q", id)
	return nil
}

func (m *moving) red(id string, want int) {
	m.t.Helper()
	if got := int(m.styles[m.node(id)].Background.R); got < want-1 || got > want+1 {
		m.t.Errorf("at %vs the red of %s is %d, want %d", m.motion.Now, id, got, want)
	}
}

func TestScriptAnimationIterationSamples(t *testing.T) {
	for _, test := range []struct {
		animation string
		due       bool
	}{
		{"a 1s infinite", false},
		{"a 1s -999999s infinite", false},
		{"a 1s -250ms infinite reverse", false},
		{"a 1s infinite alternate", true},
		{"a 1s infinite alternate-reverse", true},
		{"a 1s 1", true},
		{"a 1s 1s infinite", true},
		{"a 1s infinite, b 2s infinite", true},
	} {
		m := movingPage(t, `@keyframes a { to { opacity: 0 } }
			@keyframes b { to { width: 10px } }
			div::after { content: ""; animation: `+test.animation+` }`, `<div id=a></div>`)
		m.motion.Script = &Script{}
		m.cascade()
		m.motion.Now = 1
		if due := len(m.motion.Due()) != 0; due != test.due {
			t.Errorf("%s at 1s: due = %v", test.animation, due)
		}
		m.motion.Now = 1.25
		if len(m.motion.Due()) == 0 {
			t.Errorf("%s missed a change between iterations", test.animation)
		}
	}
}

func TestAnimationsMove(t *testing.T) {
	m := movingPage(t, `@keyframes k { from { background-color: rgb(0,0,0) } to { background-color: rgb(200,0,0) } }
		div { animation: k 2s linear 1s both }`, `<div id=a><p id=in>x</p></div>`)
	m.red("a", 0)
	if got := m.motion.Wake(); got != 1 {
		t.Errorf("wakes at %v, want the end of the delay", got)
	}
	m.at(2)
	m.red("a", 100)
	if got := m.motion.Wake(); got != 2 {
		t.Errorf("wakes at %v, want at once", got)
	}
	m.at(4)
	m.red("a", 200)
	if got := m.motion.Wake(); !math.IsInf(got, 1) {
		t.Errorf("wakes at %v after the animation is over", got)
	}
}

func TestTransitionsMove(t *testing.T) {
	m := movingPage(t, `div { background-color: rgb(0,0,0); transition: background-color 1s linear } .on { background-color: rgb(200,0,0) }`, `<div id=a>x</div>`)
	if got := m.motion.Wake(); !math.IsInf(got, 1) {
		t.Errorf("a page at rest wakes at %v", got)
	}
	n := m.node("a")
	n.Attr = append(n.Attr, html.Attribute{Key: "class", Val: "on"})
	m.motion.Now = 10
	m.cascade()
	m.red("a", 0)
	m.at(10.5)
	m.red("a", 100)
	// Turning back takes only as long as it took to get here.
	n.Attr = n.Attr[:1]
	m.cascade()
	m.red("a", 100)
	m.at(10.75)
	m.red("a", 50)
	m.at(11)
	m.red("a", 0)
	if got := m.motion.Wake(); !math.IsInf(got, 1) {
		t.Errorf("wakes at %v after the transition is over", got)
	}
}

func TestInheritedColourMoves(t *testing.T) {
	m := movingPage(t, `@keyframes k { from { color: rgb(0,0,0) } to { color: rgb(200,0,0) } }
		div { animation: k 2s linear infinite }`, `<div id=a><p id=in>x</p></div>`)
	m.at(1)
	if got := m.styles[m.node("in")].Colour.R; got != 100 {
		t.Errorf("the text inside is %d, want 100", got)
	}
}

func TestPausedAnimation(t *testing.T) {
	m := movingPage(t, `@keyframes k { from { background-color: rgb(0,0,0) } to { background-color: rgb(200,0,0) } }
		div { animation: k 2s linear } .stop { animation-play-state: paused }`, `<div id=a>x</div>`)
	m.at(.5)
	n := m.node("a")
	n.Attr = append(n.Attr, html.Attribute{Key: "class", Val: "stop"})
	m.cascade()
	m.motion.Now = 5
	m.cascade()
	m.red("a", 50)
	if got := m.motion.Wake(); !math.IsInf(got, 1) {
		t.Errorf("a paused page wakes at %v", got)
	}
	n.Attr = n.Attr[:1]
	m.cascade()
	m.at(5.5)
	m.red("a", 100)
}

func TestGeneratedBoxesMove(t *testing.T) {
	m := movingPage(t, `@keyframes k { from { opacity: 0 } to { opacity: 1 } }
		div::before { content: "x"; animation: k 2s linear }`, `<div id=a>x</div>`)
	m.at(1)
	before := m.styles[m.node("a")].Before
	if before == nil {
		t.Fatal("no ::before")
	}
	if got := m.styles[before].Fade; math.Abs(got-.5) > .01 {
		t.Errorf("it is faded by %v, want .5", got)
	}
	generated := 0
	for n := range m.styles {
		if n.Data == before.Data {
			generated++
		}
	}
	if generated != 1 {
		t.Errorf("%d ::before boxes have styles, want 1", generated)
	}
}

// A script's animate() reaches the page as rules like these.
func TestScriptAnimationsMove(t *testing.T) {
	m := movingPage(t, `div { animation: none }
		@keyframes else-animation-1 { 0% { background-color: rgb(0,0,0); animation-timing-function: linear; } 100% { background-color: rgb(200,0,0); animation-timing-function: linear; } }
		[data-else-animation="1"] { animation-name: else-animation-1 !important; animation-duration: 2000ms !important; animation-timing-function: linear !important; animation-delay: 1000ms !important; animation-iteration-count: 1 !important; animation-direction: reverse !important; animation-fill-mode: both !important; animation-play-state: running !important; }`,
		`<div id=a data-else-animation=1>x</div>`)
	m.red("a", 200)
	m.at(2.5)
	m.red("a", 50)
	m.at(3)
	m.red("a", 0)
}

// Opacity fades the group without hiding its descendants from hit testing.
func TestTransparencyMoves(t *testing.T) {
	m := movingPage(t, `@keyframes in{from{opacity:0}to{opacity:1}} #nav{animation:in 1s linear} #menu{opacity:0} #nav:hover #menu{opacity:1}`,
		`<nav id=nav><a id=a href=x>x</a><div id=menu><b><i id=i>y</i></b></div></nav>`)
	for _, step := range []struct {
		at        float64
		nav, menu float64
		hover     bool
	}{{0, 1, 1, false}, {0.5, 0.5, 1, false}, {0.6, 0.4, 0, true}, {2, 0, 0, true}, {3, 0, 1, false}} {
		var to, from *html.Node
		if step.hover {
			to = m.node("a")
		} else {
			from = m.node("a")
		}
		m.motion.Now = step.at
		if _, ok := m.again.Advance(m.styles, nil, m.again.Point(state.HoverMark, from, to)); !ok {
			t.Fatal("the whole page had to be styled")
		}
		nav, menu := m.styles[m.node("nav")].Fade, m.styles[m.node("menu")].Fade
		if math.Abs(nav-step.nav) > 1e-6 || menu != step.menu {
			t.Errorf("at %v: nav and menu fade %v %v, want %v %v", step.at, nav, menu, step.nav, step.menu)
		}
		if m.styles[m.node("a")].Invisible || m.styles[m.node("i")].Invisible {
			t.Errorf("at %v: opacity hid a descendant", step.at)
		}
	}
}

func TestPositionTransition(t *testing.T) {
	m := movingPage(t, `div { position:relative; transition: position 4s linear allow-discrete } .on { position:fixed }`, `<div id=a></div>`)
	m.set("a", "class", "on")
	m.at(1)
	if got := m.styles[m.node("a")].Position; got != "relative" {
		t.Errorf("before midpoint: %s", got)
	}
	m.at(2)
	if got := m.styles[m.node("a")].Position; got != "fixed" {
		t.Errorf("at midpoint: %s", got)
	}
}

func TestFlexTransitionDefaults(t *testing.T) {
	var a resolver
	for name, want := range map[string]string{"flex-grow": "0", "flex-shrink": "1", "flex-basis": "auto", "order": "0"} {
		if got := widely(name, "unset", nil); got != want {
			t.Errorf("initial %s = %q, want %q", name, got, want)
		}
	}
	if got := a.mix("flex-shrink", "1", "2", -2); got != "0" {
		t.Errorf("extrapolated flex-shrink = %q, want 0", got)
	}
}

func TestMixedFlexBasisComposition(t *testing.T) {
	var a resolver
	from, ok := combine("flex-basis", "10%", "100px", false)
	if !ok {
		t.Fatal("could not add lengths")
	}
	mixed := a.mix("flex-basis", from, "30%", .5)
	if strings.Contains(mixed, "max(") {
		t.Errorf("redundant clamp in %s", mixed)
	}
	if negative := a.mix("flex-basis", "calc(10% - 100px)", "30%", .5); !strings.Contains(negative, "max(") {
		t.Errorf("missing clamp in %s", negative)
	}
}

func TestLogicalShorthandTransition(t *testing.T) {
	m := movingPage(t, `div {margin-inline: 10px 20px; transition: margin-inline 2s linear} .on {margin-inline: 20px 40px}`, `<div id=a></div>`)
	n := m.node("a")
	n.Attr = append(n.Attr, html.Attribute{Key: "class", Val: "on"})
	m.cascade()
	m.motion.Now = 1
	m.cascade()
	margin := m.styles[n].Margin
	if margin[3].Pixels(0) != 15 || margin[1].Pixels(0) != 30 {
		t.Errorf("midpoint margins = %v", margin)
	}
}
