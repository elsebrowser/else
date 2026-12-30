package animation

import (
	"math"
	"strings"

	"github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/style/transform"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// PairTransforms writes two functions that move or size in different ways as
// the one that does both, such as translateX() and translate().
func PairTransforms(a, b syntax.Token) (syntax.Token, syntax.Token) {
	x, kind, okX := axes(a)
	y, other, okY := axes(b)
	if !okX || !okY || kind != other || a.Folded == b.Folded && len(a.Args) == len(b.Args) {
		return a, b
	}
	name, n := kind, 2
	switch {
	case a.Folded == "matrix3d" || b.Folded == "matrix3d" || a.Folded == kind+"3d" || b.Folded == kind+"3d" || a.Folded == kind+"z" || b.Folded == kind+"z":
		name, n = kind+"3d", 3
	}
	write := func(list [3]syntax.Token) syntax.Token {
		t := syntax.Token{Folded: name, Function: true}
		for i, arg := range list[:n] {
			if i > 0 {
				t.Args = append(t.Args, syntax.Token{Text: ",", Folded: ","})
			}
			t.Args = append(t.Args, arg)
		}
		t.Text = name + "(" + grammar.TokenText(t.Args) + ")"
		return t
	}
	for i := range x[:n] {
		zero := func(t syntax.Token) bool { v, _, ok := value.Dimension(t.Text); return ok && v == 0 }
		// What isn't written has the unit of what it is paired with.
		switch p, q := &x[i], &y[i]; {
		case kind == "translate" && zero(*p) && zero(*q):
			*p, *q = syntax.Token{Text: "0px"}, syntax.Token{Text: "0px"}
		case p.Text == "0px" && strings.HasSuffix(q.Text, "%"):
			p.Text = "0%"
		case q.Text == "0px" && strings.HasSuffix(p.Text, "%"):
			q.Text = "0%"
		}
	}
	return write(x), write(y)
}

// rotation reads one of the functions that turn a box.
func rotation(t syntax.Token) (axisAngle, bool) {
	var words []string
	for _, arg := range t.Args {
		if arg.Text != "," {
			words = append(words, arg.Text)
		}
	}
	switch axis, found := strings.CutPrefix(t.Folded, "rotate"); {
	case !found || !t.Function:
		return axisAngle{}, false
	case axis == "x" || axis == "y":
		words = append([]string{axis}, words...)
	}
	return readRotation(strings.Join(words, " "))
}

func (r axisAngle) function() string {
	return "rotate3d(" + value.Plain(r.axis[0]) + ", " + value.Plain(r.axis[1]) + ", " + value.Plain(r.axis[2]) + ", " + value.Plain(r.radians*180/math.Pi) + "deg)"
}

// MixTransforms interpolates two lists function by function for as long as they
// are alike, and what is left of each as a whole.
func MixTransforms(x, y []syntax.Token, part float64) (string, bool) {
	var out []string
	for i := range max(len(x), len(y)) {
		var a, b syntax.Token
		var ok bool
		switch {
		case i >= len(x):
			b = y[i]
			a, ok = still(b)
		case i >= len(y):
			a = x[i]
			b, ok = still(a)
		default:
			a, b, ok = x[i], y[i], true
		}
		var text string
		if ok {
			text, ok = mixTransform(a, b, part)
		}
		if !ok {
			rest := func(list []syntax.Token) string {
				if i >= len(list) {
					return "none"
				}
				return grammar.TokenText(list[i:])
			}
			text, ok = transform.MixMatrices(rest(x), rest(y), part)
			if !ok {
				return "", false
			}
			return strings.Join(append(out, text), " "), true
		}
		out = append(out, text)
	}
	return strings.Join(out, " "), len(out) > 0
}

func mixTransform(a, b syntax.Token, part float64) (string, bool) {
	if matrix(a) && matrix(b) {
		return transform.MixMatrices(a.Text, b.Text, part)
	}
	if one, ok := rotation(a); ok && (a.Folded != b.Folded || a.Folded == "rotate3d") {
		two, ok := rotation(b)
		if !ok {
			return "", false
		}
		one, _ = one.with(two, part, false)
		return one.function(), true
	}
	a, b = PairTransforms(a, b)
	if !a.Function || !b.Function || a.Folded != b.Folded || len(a.Args) != len(b.Args) {
		return "", false
	}
	return MixToken(a, b, part)
}

// AddTransform accumulates one function on another whose numbers can't be added one by one.
func AddTransform(a, b syntax.Token) (string, bool) {
	if matrix(a) && matrix(b) {
		return transform.AddMatrices(a.Text, b.Text)
	}
	one, okA := rotation(a)
	if two, okB := rotation(b); okA && okB {
		one, _ = one.with(two, 1, true)
		return one.function(), true
	}
	if a.Folded != "perspective" || b.Folded != "perspective" || len(a.Args) != 1 || len(b.Args) != 1 {
		return "", false
	}
	x, okX := nearness(a.Args[0])
	y, okY := nearness(b.Args[0])
	return perspective(x + y), okX && okY
}

// nearness is what a perspective matrix stores, the reciprocal of the viewing
// distance. The identity has infinite distance.
func nearness(t syntax.Token) (float64, bool) {
	if t.Text == "none" {
		return 0, true
	}
	v, u, ok := value.Dimension(t.Text)
	return 1 / max(1, v), ok && (u == "px" || v == 0)
}

func perspective(near float64) string {
	if near <= 0 {
		return "perspective(none)"
	}
	return "perspective(" + value.Plain(1/near) + "px)"
}

func matrix(t syntax.Token) bool { return t.Folded == "matrix" || t.Folded == "matrix3d" }

// still returns a function like another that leaves everything where it is.
func still(t syntax.Token) (syntax.Token, bool) {
	text := ""
	switch t.Folded {
	case "matrix":
		text = "matrix(1, 0, 0, 1, 0, 0)"
	case "matrix3d":
		text = "matrix3d(1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1)"
	case "rotate3d":
		text = "rotate3d(0, 0, 1, 0deg)"
	default:
		list := Identity("transform", []syntax.Token{t})
		if len(list) != 1 {
			return t, false
		}
		return list[0], true
	}
	list, ok := syntax.Tokens(text)
	if !ok || len(list) != 1 {
		return t, false
	}
	return list[0], true
}

// axes returns what a function does along each axis, and its kind.
func axes(t syntax.Token) (out [3]syntax.Token, kind string, ok bool) {
	var args []syntax.Token
	for _, arg := range t.Args {
		if arg.Text != "," {
			args = append(args, arg)
		}
	}
	// Pure translation matrices can be paired directly without losing
	// the percentage component of the underlying transform.
	if t.Folded == "matrix3d" && len(args) == 16 || t.Folded == "matrix" && len(args) == 6 {
		start, dimensions, stride := 4, 2, 3
		if len(args) == 16 {
			start, dimensions, stride = 12, 3, 5
		}
		out[2] = syntax.Token{Text: "0px"}
		for i, arg := range args {
			v, err := value.Number(arg.Text)
			if err != nil {
				return out, "", false
			}
			if i >= start && i < start+dimensions {
				out[i-start] = syntax.Token{Text: value.Plain(v) + "px"}
				continue
			}
			identity := 0.
			if i%stride == 0 {
				identity = 1
			}
			if v != identity {
				return out, "", false
			}
		}
		return out, "translate", true
	}
	if !t.Function || len(args) == 0 || len(args) > 3 {
		return out, "", false
	}
	for _, kind := range []string{"translate", "scale"} {
		axis, found := strings.CutPrefix(t.Folded, kind)
		if !found {
			continue
		}
		rest := syntax.Token{Text: "0px"}
		if kind == "scale" {
			rest.Text = "1"
		}
		out = [3]syntax.Token{rest, rest, rest}
		if i := strings.Index("xyz", axis); axis != "" && i >= 0 {
			out[i] = args[0]
			return out, kind, true
		}
		copy(out[:], args)
		if axis == "" && kind == "scale" && len(args) == 1 {
			out[1] = args[0]
		}
		return out, kind, axis == "" || axis == "3d"
	}
	return out, "", false
}

func ExtendTransform(name string, short, long []syntax.Token) []syntax.Token {
	if len(short) == 0 {
		return short
	}
	switch name {
	case "transform", "filter", "backdrop-filter":
		return append(short, Identity(name, long[len(short):])...)
	case "scale":
		if len(short) == 1 {
			short = append(short, short[0])
		}
		if len(long) == 3 {
			short = append(short, syntax.Token{Text: "1"})
		}
	case "translate", "transform-origin":
		for len(short) < len(long) {
			short = append(short, syntax.Token{Text: "0px"})
		}
	}
	return short
}

// Identity returns transforms and filters that change nothing, of the same kinds
// as some others, or nil for anything else.
func Identity(name string, list []syntax.Token) []syntax.Token {
	switch name {
	case "translate", "rotate":
		out, ok := atRest(list, 0)
		if !ok {
			return nil
		}
		return out
	case "scale":
		out, ok := atRest(list, 1)
		if !ok {
			return nil
		}
		return out
	}
	var out []syntax.Token
	for _, t := range list {
		rest := 0.0
		switch t.Folded {
		case "drop-shadow":
			clear, _ := syntax.Tokens("drop-shadow(transparent 0px 0px 0px)")
			out = append(out, clear[0])
			continue
		case "perspective":
			t.Args, t.Text = []syntax.Token{{Text: "none"}}, "perspective(none)"
			out = append(out, t)
			continue
		case "translate", "translatex", "translatey", "translatez", "translate3d", "rotate", "rotatex", "rotatey", "rotatez", "skew", "skewx", "skewy",
			"blur", "grayscale", "hue-rotate", "invert", "sepia":
		case "scale", "scalex", "scaley", "scalez", "scale3d", "brightness", "contrast", "opacity", "saturate":
			rest = 1
		default:
			return nil
		}
		if !t.Function || len(t.Args) == 0 {
			return nil
		}
		args, ok := atRest(t.Args, rest)
		if !ok {
			return nil
		}
		t.Args, t.Text = args, ""
		out = append(out, t)
	}
	return out
}

// atRest returns a list with its numbers replaced, in the same units. A
// calculation takes the number alone.
func atRest(list []syntax.Token, rest float64) ([]syntax.Token, bool) {
	var out []syntax.Token
	for _, t := range list {
		_, unit, ok := value.Dimension(t.Text)
		switch {
		case ok && unit == "%":
			t = syntax.Token{Text: value.Plain(rest*100) + unit}
		case ok:
			t = syntax.Token{Text: value.Plain(rest) + unit}
		case IsMath(t):
			t = syntax.Token{Text: value.Plain(rest)}
		case t.Text != ",":
			return nil, false
		}
		out = append(out, t)
	}
	return out, true
}
