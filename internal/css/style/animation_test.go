package style

import (
	"github.com/elsebrowser/else/internal/lib/affine"
	"math"
	"testing"

	anim "github.com/elsebrowser/else/internal/css/style/animation"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/html"

	"golang.org/x/net/html/atom"
)

func TestSettledAnimations(t *testing.T) {
	const sheet = `@keyframes size{from{width:10px}50%{width:50px}to{width:90px}}@-webkit-keyframes "old"{to{height:7px}}@keyframes half{FROM{--w:20px}to{--w:30px}}@keyframes on{0%{opacity:0}}@keyframes mid{50%{width:80px}}@keyframes bare{to{width:revert-layer}}`
	for _, tc := range []struct {
		css           string
		width, height int
	}{
		{"animation:size 1s", 40, 5},
		{"animation:size 1s forwards", 90, 5},
		{"animation:size 1s 2s both", 90, 5},
		{"animation:size 1s backwards", 40, 5},
		{"animation:size 1s infinite", 10, 5},
		{"animation:size 1s infinite reverse", 90, 5},
		{"animation:size 0s infinite both", 90, 5},
		{"animation:size 1s forwards reverse", 10, 5},
		{"animation:size 1s forwards alternate 2", 10, 5},
		{"animation:size 1s forwards alternate 3", 90, 5},
		{"animation:size 1s forwards alternate-reverse 2", 90, 5},
		{"animation:size 1s forwards 0", 10, 5},
		{"animation:size 1s paused", 10, 5},
		{"animation:size 1s 1s paused", 40, 5},
		{"animation:size 1s 1s both paused", 10, 5},
		{"animation:size 1s forwards;width:60px", 90, 5},
		{"animation:size 1s forwards;width:60px!important", 60, 5},
		{"animation:size 1s forwards;animation:none", 40, 5},
		{"animation:size 1s;animation-fill-mode:forwards", 90, 5},
		{"animation-name:size;animation-duration:1s;animation-fill-mode:both", 90, 5},
		{"-webkit-animation:size 1s forwards", 90, 5},
		{"animation:size 1s forwards,old 1s forwards", 90, 7},
		{"animation-name:size,old;animation-fill-mode:none,both", 40, 7},
		{"--a:size 1s forwards;animation:var(--a)", 90, 5},
		{"animation:half 1s both;width:var(--w)", 30, 5},
		{"animation:missing 1s both", 40, 5},
		{"animation:size 1s both;animation-timeline:view()", 40, 5},
		{"animation:size 4s -1s paused linear", 30, 5},
		{"animation:size 4s -3s paused linear", 70, 5},
		{"animation:size 4s -5s paused linear infinite alternate", 70, 5},
		{"animation:size 4s -1s infinite linear", 30, 5},
		{"animation:size 4s -1s paused steps(1)", 10, 5},
		{"animation:size 4s 1s paused steps(1,start) both", 10, 5},
		{"animation:size 1000s -250s linear", 30, 5},
		{"animation:old 2s -1s linear paused", 40, 6},
		{"animation:mid 4s -1s linear paused", 60, 5},
		{"animation:mid 4s -3s linear paused", 60, 5},
		{"animation:bare 2s -1s linear paused", 40, 5},
	} {
		page, err := html.Parse([]byte(`<style>` + sheet + `p{width:40px;height:5px}</style><p style="` + tc.css + `">`))
		if err != nil {
			t.Fatal(err)
		}
		for n, c := range Compute(page.DOM) {
			if n.DataAtom == atom.P && (c.Width.Pixels(0) != tc.width || c.Height.Pixels(0) != tc.height) {
				t.Errorf("%s: %d by %d", tc.css, c.Width.Pixels(0), c.Height.Pixels(0))
			}
		}
	}
}

// A property that the page doesn't set starts from its first value.
func TestAnimatedFromNothing(t *testing.T) {
	page, err := html.Parse([]byte(`<style>@keyframes a{to{margin:30px;opacity:.5;scale:3;background:rgb(0 0 200)}}p{margin-top:10px;animation:a 2s -1s linear paused}</style><p>`))
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range Compute(page.DOM) {
		if n.DataAtom == atom.P && (c.Margin[0].Pixels(0) != 20 || c.Margin[1].Pixels(0) != 15 || c.Fade == 0 || c.Transform == nil || c.Background.A != 128) {
			t.Errorf("%v %v %v %v", c.Margin, c.Fade, c.Transform, c.Background)
		}
	}
}

func TestMix(t *testing.T) {
	var a resolver
	for _, tc := range []struct {
		name, from, to string
		part           float64
		want           string
	}{
		{"width", "0", "10px", .5, "5px"},
		{"width", "10px", "50%", .5, "calc(10px*0.5 + 50%*0.5)"},
		{"width", "auto", "10px", .4, "auto"},
		{"width", "auto", "10px", .5, "10px"},
		{"z-index", "1", "4", .5, "3"},
		{"opacity", "0", "1", 1.5, "1.5"},
		{"transform", "none", "translateX(10px) scale(3)", .5, "translatex(5px) scale(2)"},
		{"transform", "none", "perspective(400px)", .5, "perspective(800px)"},
		{"transform", "translate(100px)", "translate(200px) rotate(720deg)", .25, "translate(125px) rotate(180deg)"},
		{"scale", "2", "4 6 3", .5, "3 4 2"},
		{"translate", "20px", "10px 40px", .5, "15px 20px"},
		{"transform", "rotate(90deg)", "none", .5, "rotate(45deg)"},
		{"scale", "none", "3 1", .5, "2 1"},
		{"translate", "20px 10%", "none", .5, "10px 5%"},
		{"width", "min(50px, 30%)", "10px", .5, "calc((min(50px, 30%))*0.5 + (10px)*0.5)"},
		{"visibility", "hidden", "visible", .1, "visible"},
		{"display", "none", "block", .1, "block"},
		{"--x", "0px", "10px", .4, "0px"},
	} {
		if got := a.mix(tc.name, tc.from, tc.to, tc.part); got != tc.want {
			t.Errorf("%s from %s to %s at %g: %s", tc.name, tc.from, tc.to, tc.part, got)
		}
	}
	for _, tc := range []struct {
		easing     string
		part, want float64
	}{{"ease-in-out", .5, .5}, {"cubic-bezier(0, 1, 1, 0)", .5, .5}, {"steps(4)", .3, .25}, {"steps(4, start)", .3, .5}, {"steps(3, jump-none)", .4, .5}, {"step-start", 0, 1}} {
		if got := anim.Ease(tc.easing, tc.part); got < tc.want-1e-6 || got > tc.want+1e-6 {
			t.Errorf("%s at %g: %g", tc.easing, tc.part, got)
		}
	}
}

func TestFadedIn(t *testing.T) {
	page, err := html.Parse([]byte(`<style>@keyframes in{to{opacity:1;transform:none}}p{opacity:0;transform:translateY(9px);animation:in 1s forwards}</style><p>`))
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range Compute(page.DOM) {
		if n.DataAtom == atom.P && (c.Invisible || c.Fade != 0 || c.Transform != nil && c.Transform.Matrix(10, 10) != affine.Translate(0, 0)) {
			t.Error("still hidden or moved")
		}
	}
}

// A linear() easing is read with its number or its percentages first, is
// written back with the number first, and computes to every stop's place.
func TestLinearEasing(t *testing.T) {
	for value, want := range map[string]string{
		"linear(0% 0, 100% 1)": "linear(0 0%, 1 100%)", "linear( 0, 0.5 25% 75%, 1 )": "linear(0, 0.5 25% 75%, 1)",
		"linear(0)": "", "linear(0% 1 50%)": "", "linear(0 0% 50% 100%, 1)": "", "linear(0%, 100%)": "", "linear(0 10px, 1)": "",
	} {
		if got, ok := Specified("animation-timing-function", value); got != want || ok != (want != "") {
			t.Errorf("%s is read as %q, %v, want %q", value, got, ok, want)
		}
	}
	for value, want := range map[string]string{
		"linear(0, 1)": "linear(0 0%, 1 100%)", "linear(-10 -10%, -5 -5%, 0, 5, 10)": "linear(-10 -10%, -5 -5%, 0 30%, 5 65%, 10 100%)",
		"linear(0, 0.5 25% 75%, 1)": "linear(0 0%, 0.5 25%, 0.5 75%, 1 100%)", "linear(0 50%, 1 20%)": "linear(0 50%, 1 50%)", "ease, linear(0, 1)": "ease, linear(0 0%, 1 100%)",
	} {
		if got := computedEasing(nil, value); got != want {
			t.Errorf("%s computes to %q, want %q", value, got, want)
		}
	}
	// It rises to a half by a quarter of the way, stays there, and overshoots.
	for _, c := range []struct{ at, want float64 }{{0, 0}, {.125, .25}, {.5, .5}, {.875, .75}, {1, 1}, {1.25, 1.5}, {-.25, -.5}} {
		if got := anim.Ease("linear(0, 0.5 25% 75%, 1)", c.at); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("at %v it is %v, want %v", c.at, got, c.want)
		}
	}
	// A step is taken when a third of the time has passed, and a time can be a sum.
	if got := anim.Ease("steps(3, jump-start)", 1000.0/3000.0); math.Abs(got-2.0/3) > 1e-9 {
		t.Errorf("a third of the way through three steps is %v", got)
	}
	if got := anim.Seconds("calc(1.5 * -2s)"); got != -3 {
		t.Errorf("calc(1.5 * -2s) is %v seconds", got)
	}
}

// A block in braces is a value only when it is the whole of it. One among
// the arguments of a function is for the function to judge.
func TestBracesAlone(t *testing.T) {
	for value, want := range map[string]bool{
		"red": true, "{var(--x)}": true, " { var(--x) } ": true, "var(--x) { }": false, "{ } var(--x)": false,
		"{ var(--x) } A": false, "attr(x, {a b})": true, "random-item(--k; {a}; b)": true, "{a} {b}": false,
	} {
		if got := bracesAlone(value); got != want {
			t.Errorf("bracesAlone(%q) is %v", value, got)
		}
	}
}

// Sums in an easing are worked out and brought within what the easing takes,
// a count of steps that is no number is refused, and steps and curves carry
// on outside the time of an animation.
func TestEasingSums(t *testing.T) {
	for value, want := range map[string]string{
		"cubic-bezier(calc(-2), calc(0.7 / 2), calc(1.5), calc(0))": "cubic-bezier(0, 0.35, 1, 0)", "steps(calc(-10), start)": "steps(1, start)",
		"linear(0 min(25%, 50%), 1 max(60%, 75%))": "linear(0 25%, 1 75%)",
		"steps(calc(5 / 2), start)":                "steps(3, start)", "steps(calc(1), jump-none)": "steps(2, jump-none)", "steps(3)": "steps(3)", "linear(calc(0/0), 1)": "linear(0 0%, 1 100%)",
	} {
		if got := computedEasing(nil, value); got != want {
			t.Errorf("%s computes to %q, want %q", value, got, want)
		}
	}
	if _, ok := Specified("animation-timing-function", "steps(calc(0/0), jump-none)"); ok {
		t.Error("a count of steps that is no number is taken")
	}
	if got, _ := Specified("animation-timing-function", "linear(calc(0/0), 1)"); got != "linear(0 0%, 1 100%)" {
		t.Errorf("linear(calc(0/0), 1) is read as %q", got)
	}
	for _, c := range []struct {
		easing   string
		at, want float64
	}{
		{"step-start", 1.5, 2}, {"step-start", -.5, 0}, {"step-end", 2.5, 2}, {"step-end", -.5, -1}, {"steps(2, jump-none)", 1.5, 3}, {"steps(1, jump-both)", 2.5, 1.5},
		{"cubic-bezier(.5, 1, .5, 0)", -.1, -.2}, {"cubic-bezier(.5, 1, .5, 0)", 1.1, 1.2}, {"ease-in", -1, 0},
	} {
		if got := anim.Ease(c.easing, c.at); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s at %v is %v, want %v", c.easing, c.at, got, c.want)
		}
	}
}

func TestAnimatedFontMetrics(t *testing.T) {
	parent := Computed{Size: 30}
	if got := widely("font-size", "50%", &parent); got != "15px" {
		t.Fatal(got)
	}
	a := resolver{}
	if got := a.mix("font-size", "10px", "20px", -2); got != "0px" {
		t.Fatal(got)
	}
	if got := a.mix("font-variation-settings", `"wdth" 90, "wght" 100`, `"wght" 700, "wdth" 110`, .5); got != `"wdth" 100, "wght" 400` {
		t.Fatal(got)
	}
}

func TestMixLayers(t *testing.T) {
	for _, tc := range []struct {
		name, from, to string
		part           float64
		want           string
	}{
		{"mask-position", "top 0px left 0px", "left 80px top 80px", .5, "40px 40px"},
		{"background-position", "0px 0px, 80px 0px", "40px 40px, 80px 80px, 0px 80px", .5, "20px 20px, 80px 40px, 0px 40px, 60px 20px, 40px 40px, 40px 40px"},
		{"background-position", "1px 1px", "2px 2px, 3px 3px", 0, "1px 1px, 1px 1px"},
		{"background-position", "top", "right bottom", .5, "75% 50%"},
		{"background-position-x", "left", "right", .25, "25%"},
		{"background-size", "10px 10px", "20px 20px, 0px 0px", 1.25, "22.5px 22.5px, 0px 0px"},
		{"background-size", "auto", "20px 20px, 0px 0px", .3, "auto"},
	} {
		if got := new(resolver).mix(tc.name, tc.from, tc.to, tc.part); got != tc.want {
			t.Errorf("%s from %q to %q at %v: %q", tc.name, tc.from, tc.to, tc.part, got)
		}
	}
}

func TestMathInterpolation(t *testing.T) {
	for input, want := range map[string]float64{"abs(-4px)": 7, "hypot(3px, 4px)": 7.5, "round(3px, 2px)": 7} {
		args, _ := syntax.Tokens(input + " 10px")
		mixed, ok := anim.MixToken(args[0], args[1], .5)
		if !ok {
			t.Errorf("cannot interpolate %s with 10px", input)
			continue
		}

		if got, kind, ok := value.ResolveDimension(mixed, nil); !ok || kind != value.KindLength || got != want {
			t.Errorf("midpoint of %s and 10px: %s gives %g, want %gpx", input, mixed, got, want)
		}
	}
}
