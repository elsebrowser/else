package style

import (
	"math"
	"testing"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/lib/affine"
)

func TestTransformLists(t *testing.T) {
	for _, tc := range []struct {
		css  string
		want affine.Matrix
	}{
		{"translateY(-2px) rotate(90deg)", affine.Matrix{0, -1, 0, 1, 0, -2}},
		{"rotate(.25turn)translateY(-2px)", affine.Matrix{0, -1, 2, 1, 0, 0}},
		{"translate(calc(50% - 2px), 25%) scale(2,3)", affine.Matrix{2, 0, 38, 0, 3, 5}},
		{"translate(0.25px) translate(0.25px)", affine.Translate(.5, 0)},
		{"scaleX(-1) translateX(50%)", affine.Matrix{-1, 0, -40, 0, 1, 0}},
		{"matrix(1,2,3,4,5,6) translate(1px)", affine.Matrix{1, 3, 6, 2, 4, 8}},
	} {
		var c Computed
		apply(&c, "transform", tc.css, 16)
		if c.Transform == nil {
			t.Fatal(tc.css)
		}
		got := c.Transform.Matrix(80, 20)
		for i, v := range got {
			if math.Abs(v-tc.want[i]) > 1e-8 {
				t.Fatalf("%s: got %v want %v", tc.css, got, tc.want)
			}
		}
	}
}

func TestTransformCascade(t *testing.T) {
	var c Computed
	apply(&c, "transform", "translateY(-2px) rotate(45deg)", 16)
	previous := c.Transform
	for _, v := range []string{"translateX(10px) unknown(1)", "rotate(2px)", "scale(2,)", "rotate(30deg", "translate(auto)", "rotate(90deg) junk"} {
		apply(&c, "transform", v, 16)
		if c.Transform != previous {
			t.Fatal(v)
		}
	}
	apply(&c, "transform", "scale(2)", 16)
	if c.Transform == nil || c.Transform.Matrix(50, 50) != (affine.Matrix{2, 0, 0, 0, 2, 0}) {
		t.Fatal("stale operations")
	}
	apply(&c, "transform", "none", 16)
	if c.Transform != nil {
		t.Fatal(c.Transform)
	}
}

func TestIndependentTranslationCascade(t *testing.T) {
	for _, declarations := range []string{"translate:25% -4px;transform:scale(2)", "transform:scale(2);translate:25% -4px;translate:auto"} {
		var c Computed
		a := resolver{}
		a.applyRules(&c, &Computed{}, 16, []cascade.Rule{{Declarations: parser.Declarations(declarations)}}, false)
		if c.Transform == nil || c.Transform.Matrix(80, 20) != (affine.Matrix{2, 0, 20, 0, 2, -4}) {
			t.Fatal(declarations, c.Transform)
		}
	}
}

func TestSolidTransforms(t *testing.T) {
	same := affine.Translate(0, 0)
	for value, want := range map[string]affine.Matrix{
		"translateZ(0)":                             same,
		"translateZ(-1px)":                          same,
		"translate3d(-50%, 10px, 5px)":              affine.Translate(-40, 10),
		"scale3d(2, 3, 4)":                          {2, 0, 0, 0, 3, 0},
		"scaleZ(2) rotate(90deg)":                   {0, -1, 0, 1, 0, 0},
		"rotateY(180deg)":                           {-1, 0, 0, 0, 1, 0},
		"rotateX(60deg)":                            {1, 0, 0, 0, .5, 0},
		"rotateX(60deg) rotateX(-60deg)":            same,
		"rotate3d(0, 0, 2, 90deg)":                  {0, -1, 0, 1, 0, 0},
		"perspective(500px) translateZ(100px)":      {1.25, 0, 0, 0, 1.25, 0},
		"perspective(none) translateX(1px)":         affine.Translate(1, 0),
		"perspective(50px) translateZ(100px)":       {},
		"matrix3d(1,2,0,0,3,4,0,0,0,0,1,0,5,6,7,1)": {1, 3, 5, 2, 4, 6},
	} {
		c := styled(t, `<p id=x style="transform:`+value+`">`)
		if c.Transform == nil {
			t.Errorf("%s is ignored", value)
			continue
		}
		for i, v := range c.Transform.Matrix(80, 20) {
			if math.Abs(v-want[i]) > 1e-8 {
				t.Errorf("%s = %v, want %v", value, c.Transform.Matrix(80, 20), want)
				break
			}
		}
	}
	for _, value := range []string{"translateZ(10%)", "translate3d(1px, 2px)", "translate3d(1px, 2px, 3%)", "rotateX(1px)", "rotate3d(1, 2, 90deg)", "perspective(-1px)", "scale3d(1, 2)", "matrix3d(1)"} {
		if c := styled(t, `<p id=x style="transform:`+value+`">`); c.Transform != nil {
			t.Errorf("%s is accepted", value)
		}
	}
	for value, want := range map[string]string{
		"translate3d(1px, 2px, 0)": "matrix(1, 0, 0, 1, 1, 2)",
		"translateZ(3px)":          "matrix3d(1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 3, 1)",
	} {
		if got := styled(t, `<p id=x style="transform:`+value+`">`).TransformText(0, 0); got != want {
			t.Errorf("%s reads as %s, want %s", value, got, want)
		}
	}
}
