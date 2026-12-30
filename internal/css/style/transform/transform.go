// Package transform parses and composes CSS transforms in two and three dimensions.
package transform

import (
	"math"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/box"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/lib/affine"
)

// Context supplies the font and viewport sizes used by relative lengths.
type Context struct {
	Em, Root float64
	Viewport int
}

func (c Context) offset(text string) (box.Offset, bool) {
	return box.ParseOffset(text, c.Em, c.Root, c.Viewport)
}

// Keep translation lengths unresolved until the border box is known.
type Transform struct{ ops []transformOp }
type transformOp struct {
	matrix solid
	x, y   box.Offset
}

func (c Context) Parse(v string) (*Transform, bool) {
	if v == "none" {
		return nil, true
	}
	var ops []transformOp
	for v != "" {
		i := strings.IndexByte(v, '(')
		if i <= 0 || len(ops) >= 64 {
			return nil, false
		}
		name := strings.ToLower(v[:i])
		body, rest, ok := syntax.FunctionArgs(v[i:])
		if !ok {
			return nil, false
		}
		v = strings.TrimSpace(rest)
		args := syntax.SplitValues(body, true)
		if len(args) == 0 {
			return nil, false
		}
		op := transformOp{matrix: flat(affine.Translate(0, 0))}
		switch name {
		case "translate", "translatex", "translatey", "translate3d":
			if name == "translate3d" {
				if len(args) != 3 {
					return nil, false
				}
				if op.matrix[11], ok = c.depth(args[2]); !ok {
					return nil, false
				}
				args = args[:2]
			}
			if len(args) > 2 || len(args) == 2 && (name == "translatex" || name == "translatey") {
				return nil, false
			}
			op.x, ok = c.offset(args[0])
			if !ok || !op.x.Set {
				return nil, false
			}
			if name == "translatey" {
				op.y, op.x = op.x, box.Offset{}
			}
			if len(args) == 2 {
				op.y, ok = c.offset(args[1])
				if !ok || !op.y.Set {
					return nil, false
				}
			}
		case "rotate", "rotatez":
			a, valid := cssvalue.Radians(args[0])
			if !valid || len(args) != 1 {
				return nil, false
			}
			op.matrix = flat(Rotation(a))
		case "translatez":
			if op.matrix[11], ok = c.depth(args[0]); !ok || len(args) != 1 {
				return nil, false
			}
		case "rotatex", "rotatey":
			a, valid := cssvalue.Radians(args[0])
			if !valid || len(args) != 1 {
				return nil, false
			}
			if name == "rotatex" {
				op.matrix = turn(1, 0, 0, a)
			} else {
				op.matrix = turn(0, 1, 0, a)
			}
		case "rotate3d":
			if len(args) != 4 {
				return nil, false
			}
			var axis [3]float64
			for j := range axis {
				x, err := cssvalue.Number(args[j])
				if err != nil || !(math.Abs(x) <= 1e6) {
					return nil, false
				}
				axis[j] = x
			}
			a, valid := cssvalue.Radians(args[3])
			if !valid {
				return nil, false
			}
			op.matrix = turn(axis[0], axis[1], axis[2], a)
		case "skew", "skewx", "skewy":
			var slant [2]float64
			for j, arg := range args {
				a, valid := cssvalue.Radians(arg)
				if !valid || len(args) > 2 || j > 0 && name != "skew" {
					return nil, false
				}
				slant[j] = math.Tan(a)
			}
			if name == "skewy" {
				slant[0], slant[1] = 0, slant[0]
			}
			op.matrix = flat(affine.Matrix{1, slant[0], 0, slant[1], 1, 0})
		case "perspective":
			if len(args) != 1 {
				return nil, false
			}
			if args[0] != "none" {
				d, valid := c.depth(args[0])
				if !valid || d < 0 {
					return nil, false
				}
				op.matrix[14] = -1 / max(1, d)
			}
		case "scalez", "scale3d", "matrix3d":
			if len(args) != map[string]int{"scalez": 1, "scale3d": 3, "matrix3d": 16}[name] {
				return nil, false
			}
			for j, arg := range args {
				x, valid := ScaleFactor(arg)
				if !valid || name == "matrix3d" && strings.HasSuffix(arg, "%") {
					return nil, false
				}
				switch name {
				case "scalez":
					op.matrix[10] = x
				case "scale3d":
					op.matrix[j*5] = x
				default:
					op.matrix[j%4*4+j/4] = x // it is written a column at a time
				}
			}
		case "scale", "scalex", "scaley", "matrix":
			if name == "matrix" && len(args) != 6 || name != "matrix" && (len(args) > 2 || len(args) == 2 && name != "scale") {
				return nil, false
			}
			var values [6]float64
			for j, arg := range args {
				x, valid := ScaleFactor(arg)
				if !valid || name == "matrix" && strings.HasSuffix(arg, "%") {
					return nil, false
				}
				values[j] = x
			}
			if name == "matrix" {
				op.matrix = flat(affine.Matrix{values[0], values[2], values[4], values[1], values[3], values[5]})
				break
			}
			if name != "scaley" {
				op.matrix[0] = values[0]
			}
			if name != "scalex" {
				op.matrix[5] = values[len(args)-1]
			}
		default:
			return nil, false
		}
		ops = append(ops, op)
	}
	if len(ops) > 0 {
		return &Transform{ops}, true
	}
	return nil, false
}

func Rotation(a float64) affine.Matrix {
	s, cos := math.Sincos(a)
	// Exact quarter turns must not grow rounded-out bounds.
	if math.Abs(s) < 1e-14 {
		s = 0
	}
	if math.Abs(cos) < 1e-14 {
		cos = 0
	}
	return affine.Matrix{cos, -s, 0, s, cos, 0}
}

func ScaleFactor(v string) (float64, bool) {
	x, ok := cssvalue.Ratio(v)
	return max(-1e6, min(1e6, x)), ok
}

// Rotate and Scale read the properties of those names.
// They give the transform and the value as it is written back.
func (c Context) Rotate(value string) (*Transform, string, bool) {
	if value == "none" || value == "initial" || value == "unset" {
		return nil, "", true
	}
	args := syntax.SplitValues(value, false)
	turnAt := slices.IndexFunc(args, func(s string) bool {
		_, ok := cssvalue.Radians(s)
		return ok && strings.ContainsAny(s, "abcdefghijklmnopqrstuvwxyz")
	})
	if turnAt < 0 || turnAt != 0 && turnAt != len(args)-1 {
		return nil, "", false // no angle, or one in the middle
	}
	turned := shortNumbers(args[turnAt])
	axis := slices.Delete(slices.Clone(args), turnAt, turnAt+1)
	if len(axis) == 3 {
		var n [3]float64
		for i, s := range axis {
			x, err := cssvalue.Number(s)
			if err != nil {
				return nil, "", false
			}
			n[i] = x
		}
		switch n {
		case [3]float64{1, 0, 0}:
			axis = []string{"x"}
		case [3]float64{0, 1, 0}:
			axis = []string{"y"}
		case [3]float64{0, 0, 1}:
			axis = nil
		}
	}
	switch strings.Join(axis, " ") {
	case "", "z":
		a, _ := cssvalue.Radians(args[turnAt])
		return &Transform{ops: []transformOp{{matrix: flat(Rotation(a))}}}, turned, true
	case "x", "y":
		t, ok := c.Parse("rotate" + axis[0] + "(" + args[turnAt] + ")")
		return t, axis[0] + " " + turned, ok
	}
	if len(axis) != 3 {
		return nil, "", false
	}
	t, ok := c.Parse("rotate3d(" + strings.Join(axis, ",") + "," + args[turnAt] + ")")
	return t, shortNumbers(strings.Join(axis, " ")) + " " + turned, ok
}

func (c Context) Scale(value string) (*Transform, bool) {
	if value == "none" || value == "initial" || value == "unset" {
		return nil, true
	}
	args := syntax.SplitValues(value, false)
	if len(args) == 3 {
		return c.Parse("scale3d(" + strings.Join(args, ",") + ")")
	}
	if len(args) < 1 || len(args) > 2 {
		return nil, false
	}
	x, ok := ScaleFactor(args[0])
	y, valid := ScaleFactor(args[len(args)-1])
	return &Transform{ops: []transformOp{{matrix: flat(affine.Matrix{x, 0, 0, 0, y, 0})}}}, ok && valid
}

// ReadTransform reads the transform functions that a script gives a matrix,
// where every length is in absolute units. It says whether they are all flat.
func ReadTransform(text string) (m [16]float64, isFlat, ok bool) {
	text = strings.TrimSpace(syntax.WithoutComments(text))
	if strings.EqualFold(text, "none") {
		return flat(affine.Translate(0, 0)), true, true
	}
	if cssvalue.HasRelativeUnit(text) || strings.ContainsAny(text, ";:") || !parser.Supports("(transform:"+text+")") {
		return m, false, false
	}
	t, valid := (Context{Root: 16}).Parse(text)
	if !valid || t == nil {
		return m, false, false
	}
	lower := strings.ToLower(text)
	isFlat = !strings.Contains(lower, "3d") && !strings.Contains(lower, "perspective") &&
		!strings.Contains(lower, "z(") && !strings.Contains(lower, "rotatex(") && !strings.Contains(lower, "rotatey(")
	return t.Matrix3D(0, 0), isFlat, true
}

// depth reads a length that can't be a percentage.
func (c Context) depth(v string) (float64, bool) {
	d, ok := c.offset(v)
	return d.Resolve(0), ok && d.Set && !d.DependsOnBase()
}

// Matrix is the transform as painted, for a box of a size.
func (t *Transform) Matrix(w, h float64) affine.Matrix {
	return t.Matrix3D(w, h).project()
}

func (t *Transform) Matrix3D(w, h float64) solid {
	m := flat(affine.Translate(0, 0))
	for _, op := range t.ops {
		a := op.matrix
		if op.x.Set {
			a[3] = op.x.Resolve(w)
		}
		if op.y.Set {
			a[7] = op.y.Resolve(h)
		}
		m = m.mul(a)
		for _, v := range m {
			if math.Abs(v) > 1e6 {
				return solid{15: 1}
			}
		}
	}
	return m
}

// The translate property has space-separated components and its own cascade.
func (c Context) Translate(value string) (*Transform, bool) {
	if value == "none" || value == "initial" || value == "unset" {
		return nil, true
	}
	args := syntax.SplitValues(value, false)
	if len(args) == 3 {
		if strings.HasSuffix(args[2], "%") {
			return nil, false
		}
		return c.Parse("translate3d(" + strings.Join(args, ",") + ")")
	}
	if len(args) < 1 || len(args) > 2 {
		return nil, false
	}
	op := transformOp{matrix: flat(affine.Translate(0, 0))}
	for i, dst := range []*box.Offset{&op.x, &op.y} {
		if i == len(args) {
			break
		}
		d, ok := c.offset(args[i])
		if !ok || !d.Set {
			return nil, false
		}
		*dst = d
	}
	return &Transform{ops: []transformOp{op}}, true
}

// shortNumbers writes the numbers in a value the way that scripts read them.
func shortNumbers(value string) string {
	words := strings.Fields(value)
	for i, word := range words {
		if x, unit, ok := cssvalue.Dimension(word); ok {
			words[i] = cssvalue.FormatNumber(x) + unit
		}
	}
	return strings.Join(words, " ")
}

func (t *Transform) Times(by float64) *Transform {
	if t == nil {
		return nil
	}
	ops := slices.Clone(t.ops)
	for i := range ops {
		op := &ops[i]
		op.x.Length, op.y.Length = op.x.Times(by), op.y.Times(by)
		for i := range 3 {
			op.matrix[i*4+3] *= by
			op.matrix[12+i] /= by
		}
	}
	return &Transform{ops}
}

func (t *Transform) ApplyMotion(list *Transform, m affine.Matrix, w, h float64) affine.Matrix {
	if list == t || list != nil && len(list.ops) >= len(t.ops) {
		return m.Mul(t.Matrix(w, h))
	}
	n := len(t.ops)
	if list != nil {
		n -= len(list.ops)
	}
	individual := Transform{ops: t.ops[:n]}
	out := individual.Matrix(w, h).Mul(m)
	if list != nil {
		out = out.Mul(list.Matrix(w, h))
	}
	return out
}

func (m solid) text() string { return m.write(cssvalue.FormatNumber) }

func (m solid) write(number func(float64) string) string {
	name, order := "matrix3d(", []int{0, 4, 8, 12, 1, 5, 9, 13, 2, 6, 10, 14, 3, 7, 11, 15}
	if m.plane() {
		name, order = "matrix(", []int{0, 4, 1, 5, 3, 7}
	}
	var list []string
	for _, i := range order {
		list = append(list, number(m[i]))
	}
	return name + strings.Join(list, ", ") + ")"
}

func (t *Transform) CSS(width, height float64) string { return t.Matrix3D(width, height).text() }
func (t *Transform) Append(list *Transform)           { t.ops = append(t.ops, list.ops...) }

func ScaleText(scale string) string {
	if t, ok := (Context{Root: 16}).Scale(scale); ok && t != nil {
		m := t.ops[0].matrix
		scale = cssvalue.FormatNumber(m[0])
		if y := cssvalue.FormatNumber(m[5]); y != scale || m[10] != 1 {
			scale += " " + y
		}
		if m[10] != 1 {
			scale += " " + cssvalue.FormatNumber(m[10])
		}
	}
	return scale
}
