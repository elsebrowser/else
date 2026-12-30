package animation

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

// MixTracks returns the track list part of the way from one to another. A
// track or part of one with nothing between its two sizes changes over in the
// middle, as the names of the lines do. It is false if the lists don't match.
func MixTracks(from, to string, part float64) (string, bool) {
	return joinTracks(from, to, part >= .5, func(a, b syntax.Token) (string, bool) { return MixToken(a, b, part) })
}

// AddTracks returns a track list with the sizes of the one under it added.
func AddTracks(under, value string) (string, bool) {
	return joinTracks(under, value, true, func(a, b syntax.Token) (string, bool) {
		x, unit, okX := cssvalue.Dimension(a.Text)
		y, other, okY := cssvalue.Dimension(b.Text)
		switch {
		case okX && okY && unit == other:
			return cssvalue.Plain(x+y) + unit, true
		case a.Text == "0":
			return b.Text, true
		case b.Text == "0":
			return a.Text, true
		}
		return "calc(" + a.Text + " + " + b.Text + ")", true
	})
}

// joinTracks joins two track lists size by size. Last is whether names and
// sizes that can't be joined come from the second.
func joinTracks(from, to string, last bool, join func(a, b syntax.Token) (string, bool)) (string, bool) {
	x, okX := syntax.Tokens(from)
	y, okY := syntax.Tokens(to)
	if !okX || !okY {
		return "", false
	}
	return joinTrackTokens(x, y, last, join)
}

func joinTrackTokens(a, b []syntax.Token, last bool, join func(a, b syntax.Token) (string, bool)) (string, bool) {
	sizes := func(list []syntax.Token) (out []syntax.Token) {
		for _, t := range list {
			if !strings.HasPrefix(t.Text, "[") {
				out = append(out, t)
			}
		}
		return out
	}
	x, y, shown := sizes(a), sizes(b), a
	if last {
		shown = b
	}
	if len(x) != len(y) || len(x) == 0 {
		return "", false
	}
	var out []string
	n := 0
	for _, t := range shown {
		if !strings.HasPrefix(t.Text, "[") {
			s, ok := joinTrack(x[n], y[n], last, join)
			if !ok {
				return "", false
			}
			t.Text = s
			n++
		}
		out = append(out, t.Text)
	}
	return strings.Join(out, " "), true
}

func joinTrack(a, b syntax.Token, last bool, join func(a, b syntax.Token) (string, bool)) (string, bool) {
	for _, t := range []syntax.Token{a, b} {
		if t.Folded == "none" || t.Folded == "subgrid" {
			return "", false
		}
	}
	switch {
	case a.Folded == "repeat" || b.Folded == "repeat":
		// Those that fill the grid have no number to match.
		if a.Folded != b.Folded || len(a.Args) < 3 || len(b.Args) < 3 || a.Args[0].Text != b.Args[0].Text || strings.HasPrefix(a.Args[0].Folded, "auto") {
			return "", false
		}
		tracks, ok := joinTrackTokens(a.Args[2:], b.Args[2:], last, join)
		return "repeat(" + a.Args[0].Text + ", " + tracks + ")", ok
	case a.Folded == "fit-content" && b.Folded == "fit-content" && len(a.Args) == 1 && len(b.Args) == 1:
		return "fit-content(" + joinSize(a.Args[0], b.Args[0], last, join) + ")", true
	case a.Folded == "minmax" && b.Folded == "minmax" && len(a.Args) == 3 && len(b.Args) == 3:
		return "minmax(" + joinSize(a.Args[0], b.Args[0], last, join) + ", " + joinSize(a.Args[2], b.Args[2], last, join) + ")", true
	}
	return joinSize(a, b, last, join), true
}

func joinSize(a, b syntax.Token, last bool, join func(a, b syntax.Token) (string, bool)) string {
	kind := func(t syntax.Token) string {
		_, unit, ok := cssvalue.Dimension(t.Text)
		switch {
		case ok && unit == "fr":
			return unit
		case ok || IsMath(t):
			return "length"
		}
		return ""
	}
	if k := kind(a); k != "" && k == kind(b) {
		if s, ok := join(a, b); ok {
			// Going past an end stops at nothing.
			if v, unit, ok := cssvalue.Dimension(s); ok && v < 0 {
				return "0" + unit
			}
			return s
		}
	}
	if last {
		return b.Text
	}
	return a.Text
}
