package style

import (
	"math"
	"testing"

	"github.com/elsebrowser/else/internal/css/parser"
)

func TestClipShapes(t *testing.T) {
	c := &Computed{Size: 20}
	for v, want := range map[string]bool{
		"none": true, "inset(1px)": true, "inset(0 -6px -6px)": true, "inset(0 calc(100% + 0px) 0 0px round 9999px)": true, "inset(0 round 0px)": true,
		"circle(closest-corner) margin-box": true, "ellipse(farthest-corner closest-corner)": true, "half-border-box": true,
		"circle()": true, "circle(50% at left 10px)": true, "ellipse(1em 2em)": true, "ellipse(closest-side 10%)": true, "polygon(evenodd, 0 0, 1px 1px)": true,
		`path("M0 0H9")`: true, "path(EvenOdd, 'M0 0H9')": true, "rect(auto 5px 6px 0)": true, "xywh(0 0 50% 5px)": true, "border-box": true, "circle() content-box": true, "circle(-1px)": true, // the grammar refuses one that is written so
		"inset()": false, "inset(1px 1px 1px 1px 1px)": false, "inset(1px round)": false, "circle(1px 2px)": false, "ellipse(1px)": false,
		"polygon()": false, "polygon(1px)": false, "polygon(1px 1px 1px)": false, "path(M0)": false, "rect(1px)": false, "xywh(0 0 -1px 0)": false, "circle() circle()": false, "border-box content-box": false, "url(#a)": true, "url(#a) circle()": false,
	} {
		if s, ok := c.shape(v, 16); ok != want {
			t.Error(v, s, ok)
		}
	}
	for v, want := range map[string]bool{"inset(0 round 0px)": true, "inset(1px)": true, "rect(0 1px 1px 0)": true, "inset(1px round 1px)": false, "circle()": false, "border-box": false} {
		if s, _ := c.shape(v, 16); s.Rectangle() != want {
			t.Error(v, "rectangle", !want)
		}
	}
	for v, want := range map[string][4]float64{
		"inset(10px 20% 5px)": {20, 10, 80, 45}, "inset(0 -6px -6px)": {-6, 0, 106, 56}, "inset(0 60% 0 60%)": {50, 0, 50, 50},
		"rect(auto auto 40px 5px)": {5, 0, 100, 40}, "xywh(10px 5px 50% 30px)": {10, 5, 60, 35},
	} {
		s, _ := c.shape(v, 16)
		x0, y0, x1, y1 := s.Rect(100, 50)
		if got := [4]float64{x0, y0, x1, y1}; got != want {
			t.Error(v, got, want)
		}
	}
	if s, _ := c.shape(`PATH("M0 0H9")`, 16); s == nil || s.Path != "M0 0H9" {
		t.Error("path", s)
	}
	if !parser.Supports("(clip-path: circle())") || parser.Supports("(clip-path: wedge())") || !parser.Supports("(filter: blur(1px))") {
		t.Error("@supports")
	}
}

func TestCalculatedShapeRadius(t *testing.T) {
	a := resolver{}
	c := &Computed{Size: 20}
	if got, ok := a.numbers(c, c, 20, "clip-path", "circle(min(-2px, 3px))"); !ok || got != "circle(0px)" {
		t.Errorf("computed shape: %q, valid %t", got, ok)
	}
}

func TestShapeText(t *testing.T) {
	for v, want := range map[string]string{
		"shape(nonzero from 0px 0px, line to 10px 10px)":                      "shape(from 0px 0px, line to 10px 10px)",
		"shape(evenodd from 1em 50%, hline by 80px, vline to center, close)":  "shape(evenodd from 1em 50%, hline by 80px, vline to center, close)",
		"shape(from 0px 0px, arc to 1px 2px of 10% small ccw rotate 0deg)":    "shape(from 0px 0px, arc to 1px 2px of 10%)",
		"shape(from 0px 0px, arc by 1px 2px of 3px 4px large rotate 9deg cw)": "shape(from 0px 0px, arc by 1px 2px of 3px 4px cw large rotate 9deg)",
		"shape(from 0px 0px line to 1px 1px)":                                 "",
		"shape(from 0px 0px)":                                                 "",
		"shape(from 0px 0px, line 1px 1px)":                                   "",
		"shape(from 0px 0px, curve to 1px 1px)":                               "",
		"shape(from 0px 0px, arc to 1px 1px)":                                 "",
		"shape(from 0px 0px, hline to top)":                                   "",
		"shape(from 0px 0px, close,)":                                         "",
	} {
		if got, ok := Specified("clip-path", v); ok != (want != "") || ok && got != want {
			t.Errorf("%s: %q %v, want %q", v, got, ok, want)
		}
	}
}

func traced(t *testing.T, v string) [][][2]float64 {
	t.Helper()
	c := styled(t, `<p id=x style="clip-path: `+v+`">`)
	if c.ClipPath == nil {
		t.Fatal(v, "has no shape")
	}
	return c.ClipPath.Outline(100, 200).Lines
}

func near(a, b [2]float64) bool { return math.Hypot(a[0]-b[0], a[1]-b[1]) < 1e-3 }

func TestShapeLines(t *testing.T) {
	// Each ends its first line at a point.
	for v, want := range map[string][2]float64{
		"shape(from 10px 20px, line by 5px 10%)":                                {15, 40},
		"shape(from 10px 20px, line to calc(10px + 15%) 5px)":                   {25, 5},
		"shape(from 10px 20px, hline to right)":                                 {100, 20},
		"shape(from 10px 20px, vline by 50%)":                                   {10, 120},
		"shape(from right 10px bottom 20px, hline by 1px)":                      {91, 180},
		"shape(from 10px 20px, curve to center bottom with 0px 0px)":            {50, 200},
		"shape(from 10px 20px, smooth by 30px 40px)":                            {40, 60},
		"shape(from 10px 20px, arc by 20px 0px of 10px)":                        {30, 20},
		"shape(from 10px 20px, arc to 60px 70px of 40px 20px cw rotate 30deg)":  {60, 70},
		"shape(from 10px 20px, line by 1px 1px, close, move to 5px 5px, close)": {10, 20},
	} {
		line := traced(t, v)[0]
		if !near(line[0], [2]float64{10, 20}) && !near(line[0], [2]float64{90, 180}) || !near(line[len(line)-1], want) {
			t.Errorf("%s: from %v to %v, want %v", v, line[0], line[len(line)-1], want)
		}
	}
}

func TestShapeControls(t *testing.T) {
	want := traced(t, "shape(from 10px 20px, curve to 50px 60px with 20px 0px / 30px 90px)")[0]
	for _, v := range []string{
		"shape(from 10px 20px, curve by 40px 40px with 10px -20px / 20px 70px)",
		"shape(from 10px 20px, curve to 50px 60px with 10px -20px from start / -20px 30px from end)",
		"shape(from 10px 20px, curve by 40px 40px with 20px 0px from origin / 30px 90px from origin)",
	} {
		got := traced(t, v)[0]
		if len(got) != len(want) {
			t.Errorf("%s: %d points, want %d", v, len(got), len(want))
			continue
		}
		for i := range got {
			if !near(got[i], want[i]) {
				t.Errorf("%s: point %d at %v, want %v", v, i, got[i], want[i])
				break
			}
		}
	}
}

func TestShapeZoom(t *testing.T) {
	styles, find := zoomStyles(t, `<p id=x style="zoom: 2; clip-path: shape(from 10px 20px, line by 5px 10%)">`)
	m := styles.Zoomed()[find("x")]
	line := m.ClipPath.Outline(100, 200).Lines[0]
	if !near(line[0], [2]float64{20, 40}) || !near(line[1], [2]float64{30, 60}) {
		t.Error(line)
	}
}

func TestShapeMotion(t *testing.T) {
	for _, c := range [][3]string{
		{"shape(from 0px 0px, line to 10px 10px)", "shape(from 10px 0px, line to 20px 30px)", "shape(from 5px 0px, line to 15px 20px)"},
		{`path("M0 0L10 10")`, "shape(from 10px 0px, line to 20px 30px)", "shape(from 5px 0px, line to 15px 20px)"},
		{"shape(from 0px 0px, line to 10px 10px)", "shape(from 10px 0px, line by 20px 30px)", "shape(from 10px 0px, line by 20px 30px)"},
	} {
		if got := new(resolver).mix("clip-path", c[0], c[1], .5); got != c[2] {
			t.Errorf("%s to %s: %s, want %s", c[0], c[1], got, c[2])
		}
	}
}

func TestShapeOutsideText(t *testing.T) {
	c := &Computed{Size: 20}
	for v, want := range map[string][2]string{ // as it is specified, and computed
		"circle(20px at center) margin-box":            {"circle(20px at center center)", "circle(20px at 50% 50%)"},
		"ellipse(4% 20% at top right)":                 {"ellipse(4% 20% at right top)", "ellipse(4% 20% at 100% 0%)"},
		"rect(10px auto 20px 30px round 0 1px)":        {"rect(10px auto 20px 30px round 0px 1px)", "inset(10px 0% calc(100% - 20px) 30px round 0px 1px)"},
		"rect(auto auto auto auto)":                    {"rect(auto auto auto auto)", "inset(0%)"},
		"xywh(10px 20px 30px 25px round 0)":            {"xywh(10px 20px 30px 25px)", "inset(20px calc(100% - 40px) calc(100% - 45px) 10px)"},
		"inset(+1px round 10px / 10px)":                {"inset(1px round 10px)", "inset(1px round 10px)"},
		"polygon(nonzero round 1em, 1px 2px, 3px 4px)": {"polygon(round 1em, 1px 2px, 3px 4px)", ""},
		"polygon(evenodd round 0, 1px 2px)":            {"polygon(evenodd, 1px 2px)", "polygon(evenodd, 1px 2px)"},
		"path(nonzero, 'M10,10h80v80h-80zm5 5 1 1')":   {`path("M 10 10 h 80 v 80 h -80 Z m 5 5 l 1 1")`, `path("M 10 10 H 90 V 90 H 10 Z M 15 15 L 16 16")`},
		"path(evenodd, 'M0,0a25,25,0,0,1,50,0')":       {`path(evenodd, "M 0 0 a 25 25 0 0 1 50 0")`, `path(evenodd, "M 0 0 A 25 25 0 0 1 50 0")`},
		"path('')":                                     {},
		"path(evenodd, 'not-a-path')":                  {},
		"ellipse(10px)":                                {},
		"circle(-1px)":                                 {},
		"polygon(round 1px nonzero, 1px 2px)":          {},
		"polygon(round 1px 1px 2px)":                   {},
		"radial-gradient(-1px, red, blue)":             {},
	} {
		text, ok := Specified("shape-outside", v)
		if ok != (want[0] != "") || ok && text != want[0] {
			t.Errorf("%s: specified %q", v, text)
		}
		if got := computedShape(c, nil, text, true); ok && want[1] != "" && got != want[1] {
			t.Errorf("%s: computed %q", v, got)
		}
	}
}

func TestShapeMixes(t *testing.T) {
	a := &resolver{}
	c := &Computed{Size: 20}
	computed := func(v string) string { // as scripts read it
		v, _ = Specified("shape-outside", v)
		v, _ = a.numbers(c, c, 16, "shape-outside", v)
		return computedShape(c, nil, v, true)
	}
	for _, v := range []struct {
		from, to string
		part     float64
		want     string
	}{
		{"circle(10px)", "circle(20px at 0% 0%)", .5, "circle(15px at 25% 25%)"},
		{"circle(10px)", "circle(20px)", -2, "circle(0px)"},
		{"circle(closest-side at 0% 0%)", "circle(closest-side at 10% 10%)", .25, "circle(at 0% 0%)"},
		{"inset(10% 20% 30% 40%)", "rect(50% 80% 70% 20%)", .5, "inset(30% 20% 30% 30%)"},
		{"inset(10px)", "inset(10px round 20px)", .5, "inset(10px round 10px)"},
		{"polygon(0px 0px, 9px 9px)", "polygon(round 20px, 0px 0px, 9px 9px)", .5, "polygon(round 10px, 0px 0px, 9px 9px)"},
		{`path("M 0 0 A 10 20 0 0 1 5 5")`, `path("M 10 10 A 20 30 0 0 1 15 15")`, .5, `path("M 5 5 A 15 25 0 0 1 10 10")`},
		{`path("M 0 0 H 9")`, "shape(from 10px 10px, hline to 19px)", .5, "shape(from 5px 5px, hline to 14px)"},
		{"polygon(evenodd, 0px 0px)", "polygon(1px 1px)", .75, "polygon(1px 1px)"},
	} {
		if got := computed(a.mix("shape-outside", v.from, v.to, v.part)); got != v.want {
			t.Errorf("%v: %s", v, got)
		}
	}
	if got := a.mix("clip-path", "circle(10px) margin-box", "circle(30px) margin-box", .5); got != "circle(20px) margin-box" {
		t.Errorf("clip-path keeps its box: %s", got)
	}
	from, _ := Specified("clip-path", "circle(10px) border-box")
	for part, want := range map[float64]string{-.1: "circle(10px)", 0: "circle(10px)", .4: "circle(10px)", .5: "circle(30px) content-box"} {
		if got := a.mix("clip-path", from, "circle(30px) content-box", part); got != want {
			t.Errorf("shapes in different boxes at %v: %s", part, got)
		}
	}
	for v, want := range map[[2]string]string{
		{"circle(10px at 1px 2%)", "circle(20px at 1px 50%)"}: "circle(30px at 2px 52%)",
		{"inset(1px round 2px)", "inset(5px)"}:                "inset(6px round 2px)",
		{"circle(10px)", "ellipse(1px 1px)"}:                  "",
		{"circle(farthest-side)", "circle(farthest-side)"}:    "",
	} {
		if got, ok := combine("shape-outside", v[0], v[1], false); ok != (want != "") || ok && computed(got) != want {
			t.Errorf("%v: %q", v, computed(got))
		}
	}
}
