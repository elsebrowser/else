package box_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
)

func nest(open, close string, depth int) string {
	var b strings.Builder
	b.WriteString(`<body style="margin:0;font:16px Helvetica">`)
	for i := range depth {
		// Each level out is taller, so every level has something to stretch.
		b.WriteString(strings.ReplaceAll(open, "TALL", strconv.Itoa(400-20*i)))
	}
	return b.String() + "some words here" + strings.Repeat(close, depth)
}

var nestingCases = []struct{ name, open, close string }{
	{"inline-block", `<span style="display:inline-block;padding:1px">`, `</span>`},
	{"stretched flex row", `<div style="display:flex"><div style="width:10px;height:TALLpx"></div><div style="flex:1">`, `</div></div>`},
	{"shrink-to-fit float", `<div style="float:left;padding:1px">`, `</div>`},
}

// Each level of nesting is one box, so the work should grow in step with
// the depth. Without a cache it doubles or triples per level, because a
// container measures a child and then lays it out, and the child does the
// same to its own child each time.
func TestCostOfNesting(t *testing.T) {
	for _, c := range nestingCases {
		t.Run(c.name, func(t *testing.T) {
			page, err := html.Parse([]byte(nest(c.open, c.close, 12)))
			if err != nil {
				t.Fatal(err)
			}
			p := layout.Prepared{Page: &page}
			p.EnsureStyles(800)
			r := styled(&page, p.Styles, nil, 800, 0)
			defer r.Close()
			if r.Stats.Layouts > 500 {
				t.Errorf("%d layouts at depth 12", r.Stats.Layouts)
			}
		})
	}
}

func BenchmarkNesting(b *testing.B) {
	for _, tc := range nestingCases {
		for depth := 2; depth <= 12; depth += 2 {
			b.Run(tc.name+"/"+strconv.Itoa(depth), func(b *testing.B) {
				page, err := html.Parse([]byte(nest(tc.open, tc.close, depth)))
				if err != nil {
					b.Fatal(err)
				}
				p := layout.Prepared{Page: &page}
				p.EnsureStyles(800)
				var layouts int
				for b.Loop() {
					r := styled(&page, p.Styles, nil, 800, 0)
					layouts = r.Stats.Layouts
					r.Close()
				}
				b.ReportMetric(float64(layouts), "layouts/op")
			})
		}
	}
}

func BenchmarkDefiniteWidths(b *testing.B) {
	for name, css := range map[string]string{
		"grid": "main{display:grid;grid-template-columns:repeat(4,minmax(0,1fr))}",
		"flex": "main{display:flex;flex-wrap:wrap}article{flex:0 0 25%;min-width:0}",
	} {
		b.Run(name, func(b *testing.B) {
			page, err := html.Parse([]byte("<style>" + css + "</style><main>" + strings.Repeat("<article>A card with <b>several words</b> beside an inline link.</article>", 100) + "</main>"))
			if err != nil {
				b.Fatal(err)
			}
			p := layout.Prepared{Page: &page}
			p.EnsureViewport(960, 600)
			b.ReportAllocs()
			var measures int
			for b.Loop() {
				r := styled(&page, p.Styles, nil, 960, 600)
				measures = r.Stats.Measures
				r.Close()
			}
			b.ReportMetric(float64(measures), "measures/op")
		})
	}
}

func TestIntrinsicWidthProbes(t *testing.T) {
	for _, tc := range []struct {
		name, css string
		need      bool
	}{
		{"fixed grid", "main{display:grid;grid-template-columns:200px}", false},
		{"fraction with zero minimum", "main{display:grid;grid-template-columns:minmax(0,1fr)}", false},
		{"fraction with automatic minimum", "main{display:grid;grid-template-columns:1fr}", true},
		{"fixed flex basis", "main{display:flex}article{flex:0 0 200px;min-width:0}", false},
		{"automatic flex minimum", "main{display:flex}article{flex:0 0 200px}", true},
		{"content flex basis", "main{display:flex}article{min-width:0}", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := lay(t, "<style>"+tc.css+"</style><main><article>Some words</article></main>", 400)
			if (r.Stats.Measures > 0) != tc.need {
				t.Fatalf("got %d intrinsic measurements, need measurements = %t", r.Stats.Measures, tc.need)
			}
		})
	}
}

// BenchmarkGridTracks holds the item count fixed while growing both axes.
// The WPT build also exercises the larger track budget.
func BenchmarkGridTracks(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		if n > style.MaxTracks {
			continue
		}
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			tracks := "repeat(" + strconv.Itoa(n) + ",1px)"
			page, err := html.Parse([]byte(`<main id="grid" style="position:absolute;display:grid;grid-template-columns:` + tracks + `;grid-template-rows:` + tracks + `"><div></div><div></div></main>`))
			if err != nil {
				b.Fatal(err)
			}
			p := layout.Prepared{Page: &page}
			p.EnsureViewport(960, 600)
			r := styled(&page, p.Styles, nil, 960, 600)
			size := named(&page, r)["grid"].Bounds.Size()
			r.Close()
			if size.X != n || size.Y != n {
				b.Fatalf("got %v for %d tracks", size, n)
			}
			b.ReportAllocs()
			for b.Loop() {
				r := styled(&page, p.Styles, nil, 960, 600)
				r.Close()
			}
		})
	}
}
