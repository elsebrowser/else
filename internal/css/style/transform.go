package style

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/style/transform"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/lib/affine"
)

type Transform = transform.Transform
type TransformSpace = transform.TransformSpace

func (c *Computed) transforms(root float64) transform.Context {
	return transform.Context{Em: c.Size, Root: root, Viewport: c.viewport}
}
func (c *Computed) parseTransform(v string, root float64) {
	if t, ok := c.transforms(root).Parse(v); ok {
		c.Transform = t
	}
}
func ReadTransform(text string) ([16]float64, bool, bool) { return transform.ReadTransform(text) }

// Deep reports whether the transforms of an element's children share its space
// rather than being flattened into its plane, as they are if it is painted as a
// unit or clips them.
func (c *Computed) Deep() bool {
	x, y := c.Clips()
	return c.Preserve3D && !c.unmoved && !c.Isolate && !c.Grouped() && c.Filters == nil && c.Backdrop == nil && !x && !y && c.ClipPath == nil && c.ClipRect == nil && !c.EmptyClip
}

// ViewedFrom reports whether an element gives its children perspective.
func (c *Computed) ViewedFrom() bool { return c.Perspective != 0 && !c.unmoved }

// Flattened is the space of a plane that is drawn with a matrix.
func Flattened(m *affine.Matrix) *TransformSpace { return transform.Flattened(m) }

func (c *Computed) ProjectIn(parent *TransformSpace, outer *affine.Matrix, x, y, w, h float64) (affine.Matrix, *TransformSpace) {
	ox, oy := w/2, h/2
	if c.Origin != nil {
		ox, oy = c.Origin[0].Of(w), c.Origin[1].Of(h)
	}
	return c.Transform.ProjectIn(ox, oy, c.OriginZ, parent, outer, x, y, w, h)
}

// Listed reports whether the transform property itself is set.
func (c *Computed) Listed() bool { return c.list != nil || c.Untransformed }

// TransformAttributes reads the attributes of an SVG shape as declarations.
func TransformAttributes(transform, origin string) Computed {
	var c Computed
	c.Size = 16
	if transform != "" {
		c.parseTransform(syntax.ASCIILower(strings.TrimSpace(transform)), 16)
	}
	if origin != "" {
		// A number is in the units of the drawing, which are pixels.
		parts := syntax.SplitValues(syntax.ASCIILower(strings.TrimSpace(origin)), false)
		for i, s := range parts {
			if _, err := cssvalue.Number(s); err == nil {
				parts[i] += "px"
			}
		}
		apply(&c, "transform-origin", strings.Join(parts, " "), 16)
	}
	return c
}
