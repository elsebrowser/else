package box

import (
	"strings"
	"testing"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/paint"
	"golang.org/x/net/html"
)

func TestBlendingStaysInItsStackingContext(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<!doctype html><style>i{display:block;height:9px;background:red;mix-blend-mode:multiply}</style>
		<i id=loose></i><div><i id=plain></i></div><div style="position:relative;z-index:0"><p><i id=held></i></p></div>`))
	if err != nil {
		t.Fatal(err)
	}
	r := Layout(Page{Root: root, Styles: styles.Compute(root), Width: 800, Height: 600})
	var rootGroup *paint.Group
	seen := 0
	for _, c := range r.Paint(nil).Commands {
		if c.Node == nil || c.Node.Data != "i" {
			continue
		}
		seen++
		id, _ := state.Attr(c.Node, "id")
		if c.Group == nil || c.Group.Blend != "multiply" || c.Group.Parent == nil {
			t.Fatalf("%s: %+v", id, c.Group)
		}
		if id == "loose" {
			rootGroup = c.Group.Parent
		}
		if (c.Group.Parent != rootGroup) != (id == "held") {
			t.Errorf("%s: incorrect isolation group", id)
		}
	}
	if seen != 3 {
		t.Error("painted", seen)
	}
}
