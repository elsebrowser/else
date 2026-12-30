package box_test

import (
	"image"
	"slices"
	"testing"
)

func TestListNumbers(t *testing.T) {
	const list = `list-style:decimal;padding-left:40px`
	for _, tc := range []struct {
		name, markup string
		want         []string
	}{
		{"start and value", `<ol start=3 style="` + list + `"><li>a</li><li value=9>b</li><li>c</li></ol>`, []string{"3.", "a", "9.", "b", "10.", "c"}},
		{"nested", `<ol style="` + list + `"><li>a<ol style="` + list + `"><li>b</li></ol></li><li>c</li></ol>`, []string{"1.", "a", "1.", "b", "2.", "c"}},
		{"none", `<ol style="list-style:none"><li>a</li></ol>`, []string{"a"}},
		{"not a list item", `<ol style="` + list + `"><li style="display:block">a</li><li style="display:flex">b</li><li>c</li></ol>`, []string{"a", "b", "1.", "c"}},
		{"hidden", `<ol style="` + list + `"><li style="visibility:hidden">a</li><li>b</li></ol>`, []string{"2.", "b"}},
		{"any element", `<div style="display:list-item;list-style:decimal">a</div>`, []string{"1.", "a"}},
	} {
		if got := said(drawn(t, tc.markup, 300)); !slices.Equal(got, tc.want) {
			t.Errorf("%s: painted %q, want %q", tc.name, got, tc.want)
		}
	}
}

// A shape sits left of the first line of the item, however deep that is.
func TestListShapes(t *testing.T) {
	for _, tc := range []struct{ shape, inside string }{{"disc", "x"}, {"circle", "<div><p style='margin:0'>x</p></div>"}, {"square", "x"}} {
		cmds := drawn(t, `<ul style="padding-left:40px;list-style:`+tc.shape+`"><li>`+tc.inside+`</li></ul>`, 300)
		mark := cmds[0]
		if len(cmds) != 2 || mark.Text != "" {
			t.Fatalf("%s: %d commands, first %q", tc.shape, len(cmds), mark.Text)
		}
		if b := mark.Bounds; b.Max.X >= 40 || b.Min.X < 20 || b.Dx() != b.Dy() || b.Dx() < 4 || b.Min.Y < 5 || b.Max.Y > 15 {
			t.Errorf("%s: drawn at %v", tc.shape, b)
		}
		if rounded := mark.Box != nil; rounded != (tc.shape != "square") {
			t.Errorf("%s: rounded is %v", tc.shape, rounded)
		}
	}
	checkRects(t, "empty item", plain+`<ul style="list-style:disc"><li id=a></li><li id=b style="list-style:none"></li></ul>`, 300,
		map[string]image.Rectangle{"a": image.Rect(0, 0, 300, 20), "b": image.Rect(0, 20, 300, 20)})
}
