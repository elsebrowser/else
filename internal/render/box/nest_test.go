package box

import (
	"testing"

	"github.com/elsebrowser/else/internal/render/paint"
)

// The groups of a page in a frame go inside the group that the frame is in,
// without changing the page's own list.
func TestFrameGroups(t *testing.T) {
	frame := &paint.Group{Alpha: .5}
	outer := &paint.Group{Alpha: .4}
	inner := &paint.Group{Alpha: .3, Parent: outer}
	made := map[*paint.Group]*paint.Group{nil: frame}
	got := nest(inner, made)
	if got == inner || got.Alpha != .3 || got.Parent.Alpha != .4 || got.Parent.Parent != frame || outer.Parent != nil {
		t.Error("groups are not inside the frame's")
	}
	if nest(outer, made) != got.Parent || nest(nil, made) != frame {
		t.Error("a group was copied twice")
	}
	if nest(inner, map[*paint.Group]*paint.Group{nil: nil}) != inner {
		t.Error("a frame in no group should leave them alone")
	}
}
