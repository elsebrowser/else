package style

import (
	"fmt"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"

	"golang.org/x/net/html/atom"
)

func TestMixes(t *testing.T) {
	for _, test := range []struct {
		name, from, to string
		want           bool
	}{
		{"font-style", "italic", "normal", false},
		{"font-style", "normal", "italic", false},
		{"font-style", "normal", "oblique 10deg", true},
		{"font-weight", "bold", "700", false},
		{"font-weight", "normal", "bold", true},
		{"transform-origin", "left", "0% 50%", false},
		{"transform-origin", "left", "right", true},
	} {
		if got := new(resolver).mixes(test.name, test.from, test.to); got != test.want {
			t.Errorf("%s from %s to %s: got %v, want %v", test.name, test.from, test.to, got, test.want)
		}
	}
}

func TestShadowsMix(t *testing.T) {
	for _, test := range []struct {
		name, from, to string
		part           float64
		want           string
	}{
		{"box-shadow", "none", "rgba(0, 0, 0, 0.5) 0px 4px 8px", .5, "rgba(0, 0, 0, 0.25) 0px 2px 4px 0px"},
		{"box-shadow", "rgb(0, 0, 0) 0px 4px 8px 2px", "none", .5, "rgba(0, 0, 0, 0.5) 0px 2px 4px 1px"},
		{"box-shadow", "0px 2px black", "rgb(0, 0, 0) 4px 2px 0px 2px", .5, "rgb(0, 0, 0) 2px 2px 0px 1px"},
		{"box-shadow", "none", "red 2px 2px inset", .5, "rgba(255, 0, 0, 0.5) 1px 1px 0px 0px inset"},
		{"box-shadow", "red 2px 2px inset", "red 4px 4px", .75, "red 4px 4px"},
		{"text-shadow", "none", "rgb(0, 128, 0) 20px 20px 20px", .3, "rgba(0, 128, 0, 0.3) 6px 6px 6px"},
		{"text-shadow", "none", "rgb(0, 128, 0) 20px 20px 20px", 1.5, "rgb(0, 192, 0) 30px 30px 30px"},
		{"text-shadow", "none", "red 2px 2px", 0, "rgba(0, 0, 0, 0) 0px 0px 0px"},
		{"text-shadow", "black 0px 0px 5px", "orange 10px 0px 25px", -1, "rgb(0, 0, 0) -10px 0px 0px"},
	} {
		if got := new(resolver).mix(test.name, test.from, test.to, test.part); got != test.want {
			t.Errorf("%s from %s to %s at %v is %s, want %s", test.name, test.from, test.to, test.part, got, test.want)
		}
	}
}

// A shape on its way to an inherited one, or to one in other units, is part of
// the way there.
func TestAnimatedClipPath(t *testing.T) {
	for _, tc := range []struct {
		from, to, css, want string
	}{
		{"circle(20px)", "circle(2em)", "font-size:20px", "circle(30px)"},
		{"circle(20px at 20px 20px)", "inherit", "", "circle(35px at 10px 10px)"},
		{"circle(20px at 20px 20px)", "unset", "", "none"},
		{"inset(10px)", "none", "", "none"},
	} {
		page, err := html.Parse([]byte(`<style>@keyframes a{from{clip-path:` + tc.from + `}to{clip-path:` + tc.to + `}}body{clip-path:circle(50px at 0 0)}p{animation:a 2s -1s linear paused;` + tc.css + `}</style><p>`))
		if err != nil {
			t.Fatal(err)
		}
		for n, c := range Compute(page.DOM) {
			if n.DataAtom != atom.P {
				continue
			}
			got := "none"
			if s := c.ClipPath; s != nil {
				got = fmt.Sprintf("circle(%gpx", s.Radii[0].Of(100))
				if x, y := s.Centre[0].Of(100), s.Centre[1].Of(100); x != 50 || y != 50 {
					got += fmt.Sprintf(" at %gpx %gpx", x, y)
				}
				got += ")"
			}
			if got != tc.want {
				t.Errorf("%s to %s: %s, want %s", tc.from, tc.to, got, tc.want)
			}
		}
	}
}

func TestIndividualTransformComposition(t *testing.T) {
	for _, tc := range []struct{ name, base, add, want string }{
		{"scale", "2", "3 4 5", "6 8 5"},
		{"translate", "1px 2px 3px", "4px", "5px 2px 3px"},
		{"perspective", "20px", "none", "none"},
		{"transform-origin", "10px 20px", "30px 40px 50px", "40px 60px 50px"},
	} {
		if got, ok := combine(tc.name, tc.base, tc.add, false); !ok || got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestFontKeywordsMix(t *testing.T) {
	for _, test := range []struct{ name, from, to, want string }{
		{"font-weight", "normal", "bold", "550"},
		{"object-position", "center", "right top", "75% 25%"},
		{"transform-origin", "left", "right", "50% 50%"},
		{"transform-origin", "top left", "20px", "calc(0%*0.5 + 20px*0.5) 25%"},
		{"transform-origin", "0 0", "center bottom 10px", "25% 50% 5px"},
		{"font-weight", "bold", "900", "800"},
		{"font-style", "normal", "oblique 10deg", "oblique 5deg"},
		{"font-style", "normal", "italic", "italic"},
		{"font-width", "condensed", "expanded", "100%"},
	} {
		if got := new(resolver).mix(test.name, test.from, test.to, .5); got != test.want {
			t.Errorf("%s from %s to %s is %s halfway, want %s", test.name, test.from, test.to, got, test.want)
		}
	}
}

func TestTransformsOfOneKindMix(t *testing.T) {
	for _, test := range []struct{ from, to, want string }{
		{"translateX(10px)", "translate(20px, 40px)", "translate(15px, 20px)"},
		{"translateY(100%)", "translate3d(0, 0, 0)", "translate3d(0px, 50%, 0px)"},
		{"translate(25%, 25%)", "translate3D(50%, 50%, 100px)", "translate3d(37.5%, 37.5%, 50px)"},
		{"translate(10px)", "translate(20px, 40px)", "translate(15px, 20px)"},
		{"scale(2)", "scaleX(4)", "scale(3, 1.5)"},
		{"scale(1)", "scale(1, 2)", "scale(1, 1.5)"},
		{"rotate(0deg) scale(1)", "rotateZ(90deg) scale(2)", "rotate3d(0, 0, 1, 45deg) scale(1.5)"},
		{"rotateX(0deg)", "rotateX(90deg)", "rotateX(45deg)"},
	} {
		if got := new(resolver).mix("transform", test.from, test.to, .5); got != test.want {
			t.Errorf("%s to %s is %s halfway, want %s", test.from, test.to, got, test.want)
		}
	}
}

func TestLegendStartsAsBlock(t *testing.T) {
	m := movingPage(t, `#a { transition: display 1s step-end allow-discrete } @starting-style { #a { display: inline } }`, `<legend id=a>x</legend>`)
	m.at(0)
	if got := m.motion.Turning(m.node("a"), ""); len(got) != 0 {
		t.Errorf("a legend has transitions %v", got)
	}
}
