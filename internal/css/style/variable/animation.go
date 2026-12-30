package variable

import (
	"math"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	anim "github.com/elsebrowser/else/internal/css/style/animation"
	"github.com/elsebrowser/else/internal/css/style/transform"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// given returns the value that a declaration gives a custom property, with
// lengths that depend on the font as they are. It is false if that is no value.
func (v *Scope) ResolveGiven(name, raw string, st *Substitution, keyframe bool) (string, bool) {
	r := v.Registered[name]
	typed := r != nil && r.Syntax != nil
	inner := NewSubstitution()
	inner.Still = st.Still
	value, ok := v.substitute(raw, inner, []binding{{v, name}})
	value = strings.TrimSpace(value)
	st.Tainted = st.Tainted || inner.Tainted
	if ok && !syntax.WideKeyword(value) {
		if !typed {
			return value, true
		}
		if v.Numbers != nil && strings.Contains(value, "sibling-") {
			if value, ok = v.Numbers(value); !ok {
				return "", false
			}
		}
		if value, ok = r.Syntax.Match(value); ok {
			return value, true
		}
	}
	if !ok {
		// A failed substitution in a keyframe cannot supply an underlying
		// value for an additive animation. Literal mismatches use the default.
		if !typed || keyframe && parser.Substitutes(raw) {
			return "", false
		}
		value = "unset"
	}
	value = syntax.ASCIILower(value)
	if value == "inherit" || value != "initial" && (r == nil || r.Inherits) {
		above := NewSubstitution()
		above.Still = st.Still
		got, ok := v.Parent.property(name, above, nil)
		st.Tainted = st.Tainted || above.Tainted
		if ok || r == nil {
			return got, ok
		}
	}
	if r == nil {
		return "", false
	}
	return r.initial, r.initial != ""
}

// Mix returns the value of a custom property part of the way from one value to
// another. Unless both are the same type, and it is one that has values between
// others, the value changes over in the middle.
func (r *Registration) Mix(from, to string, part float64) string {
	if value, ok := r.blend(from, to, part); ok {
		return value
	}
	if part < .5 {
		return from
	}
	return to
}

// blend is mix for values that have others between them.
func (r *Registration) blend(from, to string, part float64) (string, bool) {
	c, x, y, ok := r.pair(from, to)
	if !ok || len(x) != len(y) && (c.Name != "<transform-function>" || c.list != '+') {
		return "", false
	}
	var out []string
	for i := range max(len(x), len(y)) {
		var item string
		switch {
		case i >= len(x): // What one list of transforms lacks comes in from nothing.
			item, ok = scaled(y[i], part)
		case i >= len(y):
			item, ok = scaled(x[i], 1-part)
		default:
			item, ok = c.mix(x[i], y[i], part)
		}
		if !ok && c.Name == "<transform-function>" && c.list != '#' {
			// After the first incompatible pair, interpolate the remaining
			// transforms as a single matrix.
			item, ok = transform.MixMatrices(c.Join(x[i:]), c.Join(y[i:]), part)
			if !ok {
				return "", false
			}
			return c.Join(append(out, item)), true
		}
		if !ok {
			return "", false
		}
		out = append(out, item)
	}
	return c.Join(out), true
}

// scaled returns a transform that does only part of what another does.
func scaled(value string, part float64) (string, bool) {
	t, same, ok := single(value, value)
	if !ok {
		return "", false
	}
	return anim.Sum(t, same, part-1, 0)
}

// Blends is whether there are values between two others.
func (r *Registration) Blends(from, to string) bool {
	_, ok := r.blend(from, to, .5)
	return ok
}

// pair splits two values of one type that has numbers or colours in it.
func (r *Registration) pair(from, to string) (c component, x, y []string, ok bool) {
	if r == nil || r.Syntax == nil {
		return c, nil, nil, false
	}
	c, x, okX := r.Syntax.Items(from)
	d, y, okY := r.Syntax.Items(to)
	_, numeric := syntaxKinds[c.Name]
	ok = okX && okY && c == d && (numeric || c.Name == "<color>" || c.Name == "<transform-function>")
	// A zero length adds nothing to a percentage during interpolation or
	// accumulation. Keep zero percentages, which can depend on the basis.
	if ok && c.Name == "<length-percentage>" && len(x) == len(y) {
		for i := range x {
			switch {
			case x[i] == "0px" && strings.HasSuffix(y[i], "%"):
				x[i] = "0%"
			case y[i] == "0px" && strings.HasSuffix(x[i], "%"):
				y[i] = "0%"
			}
		}
	}
	return c, x, y, ok
}

func single(a, b string) (x, y syntax.Token, ok bool) {
	one, okX := syntax.Tokens(a)
	two, okY := syntax.Tokens(b)
	if !okX || !okY || len(one) != 1 || len(two) != 1 {
		return x, y, false
	}
	return one[0], two[0], true
}

func (c component) mix(from, to string, part float64) (string, bool) {
	if c.Name == "<color>" {
		x, okX := anim.ReadChannels(from)
		y, okY := anim.ReadChannels(to)
		var out anim.Channels
		for i := range out {
			out[i] = x[i]*(1-part) + y[i]*part
		}
		return out.Text(), okX && okY
	}
	x, y, ok := single(from, to)
	if !ok {
		return "", false
	}
	out, ok := anim.MixToken(x, y, part)
	if c.Name == "<integer>" {
		if v, err := value.Number(out); err == nil {
			out = value.Plain(math.Floor(v + .5))
		}
	}
	return out, ok
}

// Add returns the sum of a value and some number of another. Transforms are put
// after one another instead, unless they accumulate.
func (r *Registration) Add(value, more string, times float64, accumulate bool) (string, bool) {
	c, x, y, ok := r.pair(value, more)
	if !ok {
		return "", false
	}
	if c.Name == "<transform-function>" && c.list == '+' && !accumulate {
		return c.Join(append(x, y...)), true
	}
	if len(x) != len(y) {
		return "", false
	}
	for i := range x {
		one, two, ok := single(x[i], y[i])
		if !ok {
			return "", false
		}
		if x[i], ok = anim.Sum(one, two, times, 0); !ok {
			return "", false
		}
	}
	return c.Join(x), true
}

// given is the value of a custom property that nothing has moved.
type Given struct {
	Value   string
	Tainted bool // by an attribute
}

// missing stands for a custom property without a value, as what it changes from
// or to. No sheet can write it.
const Missing = "\x00"
