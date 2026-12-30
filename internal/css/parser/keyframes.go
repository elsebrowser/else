package parser

import (
	"cmp"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// Frames are the steps of an animation, in order.
type Frames []Frame

// Frame is what an animation sets at a point from 0 to 1 along it.
type Frame struct {
	At           float64
	Easing       string // from here to the next step, or "" for the animation's own
	Composition  string // how it joins what is under it, or "" for the animation's own
	Declarations []Declaration
}

func readFrames(body string) (f Frames) {
	s := syntax.Scanner{Rest: body}
	for s.Rest != "" {
		steps, sep := s.Take("{")
		if sep != '{' {
			break
		}
		raw, end := s.Take("}")
		if end != '}' {
			break
		}
		var set Frame
		for _, d := range Declarations(raw) {
			name := strings.TrimPrefix(d.Name, "-webkit-")
			if name == "animation-timing-function" && !d.Important {
				set.Easing = d.Value
			}
			if name == "animation-composition" && !d.Important {
				set.Composition = d.Value
			}
			if !d.Important && !strings.HasPrefix(name, "animation") {
				set.Declarations = append(set.Declarations, d)
			}
		}
		for _, step := range syntax.SelectorList(uncommented(steps)) {
			switch {
			case strings.EqualFold(step, "from"):
				set.At = 0
			case strings.EqualFold(step, "to"):
				set.At = 1
			default:
				at, kind, ok := value.ResolveDimension(step, nil)
				if !ok || kind != value.KindPercent || at < 0 || at > 100 {
					continue
				}
				set.At = at / 100
			}
			f = append(f, set)
		}
	}
	slices.SortStableFunc(f, func(a, b Frame) int { return cmp.Compare(a.At, b.At) })
	return f
}

// keyframes returns the name in the prelude of a rule for an animation.
func keyframes(prelude string) (name string, ok bool) {
	at, name, _ := strings.Cut(strings.TrimSpace(prelude), " ")
	if !strings.EqualFold(at, "@keyframes") && !strings.EqualFold(at, "@-webkit-keyframes") {
		return "", false
	}
	name = strings.TrimSpace(name)
	if n := len(name); n > 1 && (name[0] == '"' || name[0] == '\'') && name[n-1] == name[0] {
		name = name[1 : n-1]
	}
	return name, name != ""
}
