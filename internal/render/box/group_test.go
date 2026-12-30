package box_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/layout"
)

// Each command is given with the opacity of the groups that it is in, innermost
// first, and those of one group are together.
func TestOpacityGroups(t *testing.T) {
	for name, test := range map[string][2]string{
		"contents":           {`<div id=a class=o>x<div id=b>y</div></div>z`, "z a.5 b.5 x.5 y.5"},
		"nested":             {`<div id=a class=o><div id=b class=q>y</div></div>`, "a.5 b.2.5 y.2.5"},
		"inline background":  {`x <span id=a class=o>y</span>`, "x a.5 y.5"},
		"inline over lines":  {`<span id=a class=o>x<br>y</span>`, "a.5 x.5 a.5 y.5"},
		"block in an inline": {`<span class=o>x<div id=a>y</div></span>`, "x.5 a.5 y.5"},
		"display: contents":  {`<div class=o style="display:contents"><div id=a>x</div></div>`, "a x"},
		"nothing shows":      {`<div id=a style="opacity:0">x<div id=b style="visibility:visible">y</div></div>z`, "z"},
		"fully opaque":       {`<div id=a style="opacity:1">x</div>`, "a x"},
		"percentage":         {`<div id=a style="opacity:50%">x</div>`, "a.5 x.5"},
		"positioned":         {`<div class=o>x<div id=a style="position:absolute">y</div></div>`, "x.5 a.5 y.5"},
	} {
		page, err := html.Parse([]byte(`<!doctype html><style>[id]{background:red}.o{opacity:.5}.q{opacity:.2}</style>` + test[0]))
		if err != nil {
			t.Fatal(err)
		}
		p := layout.Prepared{Page: &page}
		p.EnsureViewport(400, 300)
		r := styled(&page, p.Styles, nil, 400, 300)
		var got []string
		for _, cmd := range r.Paint(nil).Commands[1:] {
			name := cmd.Text
			if name == "" {
				name, _ = state.Attr(cmd.Node, "id")
			}
			for g := cmd.Group; g != nil; g = g.Parent {
				name += strings.TrimPrefix(fmt.Sprintf("%.1g", g.Alpha), "0")
			}
			got = append(got, name)
		}
		r.Close()
		if order := strings.Join(got, " "); order != test[1] {
			t.Errorf("%s: painted %q, want %q", name, order, test[1])
		}
	}
}
