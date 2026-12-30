package shape

import (
	"regexp"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/style/box"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// Reader parses shape() arguments using the object-position grammar.
type Reader func([]syntax.Token) (*Text, bool)

// RewriteFunctions writes a value again with each of its functions changed. It
// returns nothing if one can't be.
func RewriteFunctions(s string, write func(syntax.Token) (string, bool)) string {
	if !strings.Contains(s, "(") {
		return s
	}
	list, ok := syntax.Tokens(s)
	if !ok {
		return ""
	}
	out := make([]string, len(list))
	for i, t := range list {
		if out[i] = t.Text; t.Function {
			if out[i], ok = write(t); !ok {
				return ""
			}
		}
	}
	return strings.Join(out, " ")
}

// tidyClip writes the shape of a clip-path or a shape-outside as scripts read it. It returns nothing for a
// shape() or path() that is not valid.
func (read Reader) tidyClip(s string) string {
	s = strings.NewReplacer("circle(closest-side", "circle(", " round 0px)", ")", "polygon(round 0px, ", "polygon(").Replace(s)
	s = strings.ReplaceAll(s, "circle( at", "circle(at")
	return RewriteFunctions(s, func(t syntax.Token) (string, bool) {
		switch t.Folded {
		case "shape":
			shape, ok := read(t.Args)
			if !ok {
				return "", false
			}
			return shape.String(), true
		case "path":
			return PathText(t.Args, false)
		case "polygon":
			return strings.Replace(t.Text, "polygon(evenodd round 0px, ", "polygon(evenodd, ", 1), true
		case "inset", "rect", "xywh":
			return insetText(t.Folded, t.Args), true
		}
		return t.Text, true
	})
}

// ClipPath also leaves out the box that a shape is in without one.
func (read Reader) ClipPath(s string) string {
	s = read.tidyClip(s)
	if shape, ok := strings.CutSuffix(s, " border-box"); ok {
		return shape
	}
	return s
}

// Outside also leaves out the box that a shape is in without one.
func (read Reader) Outside(s string) string {
	s = read.tidyClip(s)
	if shape, ok := strings.CutSuffix(s, " margin-box"); ok {
		return shape
	}
	return s
}

// insetText leaves out radii that say the same again.
func insetText(name string, args []syntax.Token) string {
	at := slices.IndexFunc(args, func(t syntax.Token) bool { return t.Text == "/" })
	if at > 0 {
		from := slices.IndexFunc(args, func(t syntax.Token) bool { return t.Folded == "round" }) + 1
		if syntax.JoinTokens(args[from:at]) == syntax.JoinTokens(args[at+1:]) {
			args = args[:at]
		}
	}
	if n := len(args); n > 2 && args[n-2].Folded == "round" && args[n-1].Text == "0px" {
		args = args[:n-2]
	}
	return name + "(" + syntax.JoinTokens(args) + ")"
}

// Computed resolves shape coordinates and serializes rectangles as inset().
func (read Reader) Computed(s string, lines bool, change func(string) string) string {
	return RewriteFunctions(s, func(t syntax.Token) (string, bool) {
		switch t.Folded {
		case "shape":
			shape, ok := read(t.Args)
			if !ok {
				return "", false
			}
			return shape.Computed(change), true
		case "path":
			return PathText(t.Args, lines)
		case "circle", "ellipse":
			if list, ok := syntax.Tokens(leastRadii(t)); ok {
				t = list[0]
			}
			at := slices.IndexFunc(t.Args, func(t syntax.Token) bool { return t.Folded == "at" })
			if at < 0 {
				return t.Text, true
			}
			words := []string{"at", value.PositionText(syntax.JoinTokens(t.Args[at+1:]), change)}
			if at > 0 {
				words = slices.Insert(words, 0, syntax.JoinTokens(t.Args[:at]))
			}
			return t.Folded + "(" + strings.Join(words, " ") + ")", true
		case "inset":
			return insetText(t.Folded, t.Args), true
		case "rect", "xywh":
			if len(t.Args) < 4 {
				return t.Text, true
			}
			e := insetEdges(t, change)
			sides := e[:]
			if e[1] == e[3] {
				if sides = e[:3]; e[0] == e[2] {
					if sides = e[:2]; e[0] == e[1] {
						sides = e[:1]
					}
				}
			}
			text := strings.Join(sides, " ")
			if len(t.Args) > 4 {
				return strings.Replace(insetText("inset", t.Args[4:]), "(", "("+text+" ", 1), true
			}
			return "inset(" + text + ")", true
		}
		return t.Text, true
	})
}

// insetEdges is how far each side of an inset(), rect() or xywh() is from the
// same side of its box.
func insetEdges(t syntax.Token, change func(string) string) (e [4]string) {
	n := slices.IndexFunc(t.Args, func(t syntax.Token) bool { return t.Folded == "round" })
	if n < 0 {
		n = len(t.Args)
	}
	n = min(n, 4)
	if n == 0 {
		return e
	}
	for i, k := range box.EdgeOrder[n-1] {
		e[i] = t.Args[k].Text
	}
	switch t.Folded {
	case "xywh":
		return [4]string{e[1], change("calc(100% - (" + e[0] + " + " + e[2] + "))"), change("calc(100% - (" + e[1] + " + " + e[3] + "))"), e[0]}
	case "rect":
		for i := range e {
			if e[i] == "auto" {
				e[i] = "0%"
			} else if i == 1 || i == 2 {
				e[i] = change("calc(100% - " + e[i] + ")")
			}
		}
	}
	return e
}

// insetRadii writes the radii of an inset in full, or as nothing if there are none.
func insetRadii(t syntax.Token) string {
	n := slices.IndexFunc(t.Args, func(t syntax.Token) bool { return t.Folded == "round" })
	if n < 0 {
		return ""
	}
	across := t.Args[n+1:]
	down := across
	if n := slices.IndexFunc(across, func(t syntax.Token) bool { return t.Text == "/" }); n >= 0 {
		across, down = across[:n], across[n+1:]
	}
	var out []string
	for _, list := range [][]syntax.Token{across, down} {
		if len(list) == 0 || len(list) > 4 {
			return ""
		}
		var words []string
		for _, k := range box.EdgeOrder[len(list)-1] {
			words = append(words, list[k].Text)
		}
		out = append(out, strings.Join(words, " "))
	}
	return strings.Join(out, " / ")
}

// pairShapes writes two shapes of the same kind with as many numbers as each
// other. It reports false if they are of different kinds.
func pairShapes(a, b syntax.Token) (syntax.Token, syntax.Token, bool) {
	in := [2]syntax.Token{a, b}
	var text [2]string
	same := func(s string) string { return s }
	upright := func(t syntax.Token) bool { return t.Folded == "inset" || t.Folded == "rect" || t.Folded == "xywh" }
	switch {
	case upright(a) && upright(b):
		radii := [2]string{insetRadii(a), insetRadii(b)}
		for i, t := range in {
			e := insetEdges(t, same)
			text[i] = "inset(" + strings.Join(e[:], " ")
			if radii[0]+radii[1] != "" {
				if radii[i] == "" {
					radii[i] = "0px 0px 0px 0px / 0px 0px 0px 0px"
				}
				text[i] += " round " + radii[i]
			}
			text[i] += ")"
		}
	case a.Folded != b.Folded:
		return a, b, false
	case a.Folded == "circle", a.Folded == "ellipse":
		var at [2]int
		for i, t := range in {
			at[i] = slices.IndexFunc(t.Args, func(t syntax.Token) bool { return t.Folded == "at" })
		}
		if at[0] < 0 && at[1] < 0 {
			return a, b, true
		}
		for i, t := range in {
			radii, place := t.Args, "50% 50%"
			if at[i] >= 0 {
				radii, place = t.Args[:at[i]], value.PositionText(syntax.JoinTokens(t.Args[at[i]+1:]), same)
			}
			text[i] = t.Folded + "(" + strings.TrimSpace(syntax.JoinTokens(radii)+" at "+place) + ")"
		}
	case a.Folded == "polygon":
		round := func(t syntax.Token) int {
			return slices.IndexFunc(t.Args, func(t syntax.Token) bool { return t.Folded == "round" })
		}
		if round(a) < 0 && round(b) < 0 {
			return a, b, true
		}
		for i, t := range in {
			if text[i] = t.Text; round(t) >= 0 {
				continue
			}
			if rest, ok := strings.CutPrefix(t.Text, "polygon(evenodd,"); ok {
				text[i] = "polygon(evenodd round 0px," + rest
			} else {
				text[i] = "polygon(round 0px, " + strings.TrimPrefix(t.Text, "polygon(")
			}
		}
	default:
		return a, b, true
	}
	for i := range in {
		list, ok := syntax.Tokens(text[i])
		if !ok || len(list) != 1 {
			return a, b, false
		}
		in[i] = list[0]
	}
	return in[0], in[1], true
}

// Join mixes or adds two values of clip-path or shape-outside.
func (read Reader) Join(name, from, to string, part float64, join func(a, b []syntax.Token) (string, bool)) (string, bool) {
	if name == "shape-outside" { // whose box this is when it names none
		from, to = strings.TrimSuffix(from, " margin-box"), strings.TrimSuffix(to, " margin-box")
	}
	x, okX := syntax.Tokens(from)
	y, okY := syntax.Tokens(to)
	if !okX || !okY {
		return "", false
	}
	if strings.Contains(from+to, "-side") || strings.Contains(from+to, "-corner") {
		return "", false // Only lengths can be mixed.
	}
	x, y = read.alignShapes(x, y, part)
	if x == nil {
		return "", false
	}
	out, ok := join(x, y)
	if !ok {
		return "", false
	}
	paths := strings.HasPrefix(from, "path(") && strings.HasPrefix(to, "path(")
	return RewriteFunctions(out, func(t syntax.Token) (string, bool) {
		if t.Folded == "shape" && paths {
			shape, ok := read(t.Args)
			if !ok {
				return "", false
			}
			return shape.Path(), true
		}
		return leastRadii(t), true
	}), true
}

// LeastSizes takes the sizes of shapes and radial gradients that came to less
// than zero as none.
func LeastSizes(s string) string {
	list, ok := syntax.Tokens(s)
	if !ok {
		return s
	}
	out := make([]string, len(list))
	for i, t := range list {
		if out[i] = t.Text; t.Function {
			out[i] = leastRadii(t)
		}
	}
	return grammar.Join(out)
}

// leastRadii takes the radii of a shape that went below zero as none.
func leastRadii(t syntax.Token) string {
	in := t.Folded == "circle" || t.Folded == "ellipse" || strings.HasSuffix(t.Folded, "radial-gradient")
	if !in && t.Folded != "inset" && t.Folded != "polygon" {
		return t.Text
	}
	args := slices.Clone(t.Args)
	for i := range args {
		switch args[i].Folded {
		case "at", ",":
			in = false
		case "round":
			in = true
		default:
			if v, unit, ok := value.Dimension(args[i].Text); in && ok && v < 0 {
				args[i].Text = "0" + unit
			}
		}
	}
	return t.Folded + "(" + strings.ReplaceAll(syntax.JoinTokens(args), " ,", ",") + ")"
}

func Interpolated(s string) string { return LeastSizes(noPixels.ReplaceAllString(s, "$1")) }

var noPixels = regexp.MustCompile(`calc\((-?[0-9.]+%) \+ 0px\)`)

// Redrawn is whether two shapes are written with the units of both even at the
// ends of the way between them.
func Redrawn(name, from, to string) bool {
	if name != "clip-path" && name != "shape-outside" && name != "offset-path" {
		return false
	}
	draws := func(s string) bool { return strings.HasPrefix(s, "shape(") || strings.HasPrefix(s, "path(") }
	if draws(from) && draws(to) {
		return from[0] == 's' || to[0] == 's'
	}
	return !draws(from) && !draws(to) && strings.Contains(from, "(") && strings.Contains(to, "(")
}

// alignShapes writes two clip paths alike, so that each number of one is
// opposite the same number of the other. A path() has the commands of a
// shape() under other names. It returns nothing if the two don't match.
func (read Reader) alignShapes(x, y []syntax.Token, part float64) ([]syntax.Token, []syntax.Token) {
	if len(x) != len(y) {
		return nil, nil
	}
	x, y = slices.Clone(x), slices.Clone(y)
	for i := range x {
		if !x[i].Function || !y[i].Function {
			continue
		}
		a, okA := read.commandsOf(x[i])
		b, okB := read.commandsOf(y[i])
		if !okA && !okB {
			if x[i], y[i], okA = pairShapes(x[i], y[i]); !okA {
				return nil, nil
			}
			continue
		}
		if !okA || !okB || !a.Align(b, part) {
			return nil, nil
		}
		for _, side := range []struct {
			t     *syntax.Token
			shape *Text
		}{{&x[i], a}, {&y[i], b}} {
			list, ok := syntax.Tokens(side.shape.String())
			if !ok {
				return nil, nil
			}
			*side.t = list[0]
		}
	}
	return x, y
}

func (read Reader) commandsOf(t syntax.Token) (*Text, bool) {
	switch t.Folded {
	case "shape":
		return read(t.Args)
	case "path":
		return ReadPath(t.Args)
	}
	return nil, false
}
