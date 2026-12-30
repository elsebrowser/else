package style

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/style/box"
	"github.com/elsebrowser/else/internal/css/style/transform"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/paint"
)

type Offset = box.Offset
type ClipRect = box.ClipRect
type ClipEdge = box.ClipEdge

func (c *Computed) offset(v string, root float64) (Offset, bool) {
	return box.ParseOffset(v, c.Size, root, c.viewport)
}

type Placement struct {
	Anchor                   *Anchoring
	Transform                *Transform
	Route                    *MotionPath
	ZIndex                   int
	ZSet, Isolate            bool
	Cloned                   bool // box-decoration-break: clone, where each piece of a split box has every edge
	EmptyClip                bool
	ShapeOutside             *Shape
	ShapeImage               *LayerImage  // in place of ShapeOutside
	ShapeMargin              paint.Extent // around either
	ShapeThreshold           float64      // the alpha above which an image is part of the shape
	ClipPath                 *Shape
	ClipRect                 *ClipRect
	FlowRoot                 bool
	Clear                    string
	Position, Float          string
	Left, Right, Top, Bottom Offset
}

func (p Placement) Detached() bool { return p.Position == "absolute" || p.Position == "fixed" }

// Stacking returns how a box takes part in painting order: its z-index,
// whether it is positioned, and whether it is a stacking context. The
// z-index of a box in normal flow counts only if it is a flex or grid item.
func (c *Computed) Stacking(item bool) (z int, positioned, context bool) {
	positioned = c.Position != "" && c.Position != "static"
	if positioned || item {
		z = c.ZIndex
	}
	context = c.Isolate || c.Apart() || (c.ZSet || c.promised&promisesLayer != 0) && (positioned || item) || c.Position == "fixed" || c.Position == "sticky" || c.Holds() || c.ClipPath != nil
	return z, positioned, context
}

func (c *Computed) positionProperty(name, v string, root float64) {
	var dst *Offset
	switch name {
	case "clear":
		v = strings.NewReplacer("inline-start", "left", "inline-end", "right").Replace(v)
		if v == "left" || v == "right" || v == "both" || v == "none" {
			c.Clear = v
		}
		return
	case "float":
		v = strings.NewReplacer("inline-start", "left", "inline-end", "right").Replace(v)
		if v == "left" || v == "right" || v == "none" {
			c.Float = v
		}
		return
	case "z-index":
		if v == "auto" {
			c.ZIndex, c.ZSet = 0, false
		} else if z, err := value.WholeNumber(v); err == nil || errors.Is(err, strconv.ErrRange) {
			// A number that is too large is the largest there is.
			z = max(math.MinInt32, min(math.MaxInt32, z))
			c.ZIndex, c.ZSet = z, true
		}
		return
	case "box-decoration-break", "-webkit-box-decoration-break":
		if v == "clone" || v == "slice" {
			c.Cloned = v == "clone"
		}
		return
	case "isolation":
		if v == "isolate" || v == "auto" {
			c.Isolate = v == "isolate"
		}
		return
	case "shape-outside":
		if s, ok := c.shapeIn(v, root, "margin-box"); ok {
			c.ShapeOutside, c.ShapeImage = s, nil
		}
		return
	case "shape-margin":
		if m, ok := c.extent(v, root); ok {
			c.ShapeMargin = m
		}
		return
	case "shape-image-threshold":
		if alpha, ok := transform.ScaleFactor(v); ok {
			c.ShapeThreshold = max(0, min(1, alpha))
		}
		return
	case "clip-path":
		if s, ok := c.shape(v, root); ok {
			c.ClipPath = s
		}
		return
	case "clip":
		// An empty rectangle hides positioned skip links until focused.
		if v == "auto" || v == "unset" {
			c.EmptyClip, c.ClipRect = false, nil
			return
		}
		if strings.HasPrefix(v, "rect(") && strings.HasSuffix(v, ")") {
			body := v[5 : len(v)-1]
			edges := syntax.SplitValues(body, strings.Contains(body, ","))
			if len(edges) != 4 {
				return
			}
			var rect ClipRect
			for i, edge := range edges {
				if edge == "auto" {
					rect[i].Auto = true
					continue
				}
				raw, neg := strings.CutPrefix(edge, "-")
				d, ok := length(raw, c.Size, root, c.viewport)
				if !ok || d.Percent {
					return
				}
				rect[i].At = d.Evaluate(0)
				if neg {
					rect[i].At = -rect[i].At
				}
			}
			empty := func(low, high ClipEdge) bool { return !low.Auto && !high.Auto && high.At <= low.At }
			c.EmptyClip, c.ClipRect = empty(rect[3], rect[1]) || empty(rect[0], rect[2]), &rect
		}
		return
	case "position":
		switch v {
		case "static", "relative", "absolute", "fixed", "sticky":
			c.Position = v
		}
		return
	case "inset", "inset-block", "inset-inline":
		sides := []*Offset{&c.Top, &c.Right, &c.Bottom, &c.Left}
		if name == "inset-block" {
			sides = []*Offset{&c.Top, &c.Bottom}
		}
		if name == "inset-inline" {
			sides = []*Offset{&c.Left, &c.Right}
		}
		fields := syntax.SplitValues(v, false)
		if len(fields) == 0 || len(fields) > len(sides) {
			return
		}
		var values [4]Offset
		for j, part := range fields {
			d, ok := c.offset(part, root)
			if !ok {
				return
			}
			values[j] = d
		}
		for j, side := range sides {
			*side = values[box.EdgeOrder[len(fields)-1][j]]
		}
		return
	case "top", "inset-block-start":
		dst = &c.Top
	case "bottom", "inset-block-end":
		dst = &c.Bottom
	case "left", "inset-inline-start":
		dst = &c.Left
	case "right", "inset-inline-end":
		dst = &c.Right
	case "text-indent":
		var size string
		hanging, each := false, false
		for _, word := range syntax.SplitValues(v, false) {
			switch {
			case word == "hanging" && !hanging:
				hanging = true
			case word == "each-line" && !each:
				each = true
			case size == "":
				size = word
			default:
				return
			}
		}
		if d, ok := c.offset(size, root); ok && size != "" && size != "auto" {
			c.TextIndent, c.IndentHanging, c.IndentEachLine = d, hanging, each
		}
		return
	case "transform":
		c.Untransformed = v == "none"
		c.parseTransform(v, root)
		return
	default:
		return
	}
	if d, ok := c.offset(v, root); ok {
		*dst = d
	}
}
