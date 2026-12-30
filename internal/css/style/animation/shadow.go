package animation

import (
	"math"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/syntax"
)

// A drop is one shadow of a list, in the parts that move by themselves.
type drop struct {
	inset  bool
	colour syntax.Token // empty for the colour of the text
	sizes  []syntax.Token
}

// drops splits a list of shadows, which none is an empty one of.
func drops(value string) ([]drop, bool) {
	if value == "none" {
		return nil, true
	}
	list, ok := syntax.Tokens(value)
	if !ok || len(list) == 0 {
		return nil, false
	}
	out := []drop{{}}
	for _, t := range list {
		d := &out[len(out)-1]
		if t.Text == "," {
			out = append(out, drop{})
		} else if t.Folded == "inset" || syntax.ASCIILower(t.Text) == "inset" {
			d.inset = true
		} else if _, ok := colour.Specified(syntax.ASCIILower(t.Text)); ok {
			d.colour = t
		} else {
			d.sizes = append(d.sizes, t)
		}
	}
	for _, d := range out {
		if len(d.sizes) < 2 || len(d.sizes) > 4 {
			return nil, false
		}
	}
	return out, true
}

// MixShadows is the list of shadows part of the way from one to another.
func MixShadows(specified func(string, string) (string, bool), name, from, to string, part float64) (string, bool) {
	// Shadows are drawn at whole pixels, so what an easing lost can't matter.
	part = math.Round(part*1e5) / 1e5
	return PairShadows(specified, name, from, to, func(a, b syntax.Token) (string, bool) { return MixToken(a, b, part) })
}

// PairShadows joins two lists of shadows one by one. The shorter goes on with
// shadows that can't be seen, so one that starts from none fades in.
func PairShadows(specified func(string, string) (string, bool), name, from, to string, join func(a, b syntax.Token) (string, bool)) (string, bool) {
	a, okA := drops(from)
	b, okB := drops(to)
	if !okA || !okB {
		return "", false
	}
	most := 3
	if name == "box-shadow" {
		most = 4
	}
	clear := func(d drop) drop { return drop{inset: d.inset, colour: syntax.Token{Text: "rgba(0, 0, 0, 0)"}} }
	for len(a) < len(b) {
		a = append(a, clear(b[len(a)]))
	}
	for len(b) < len(a) {
		b = append(b, clear(a[len(b)]))
	}
	var out []string
	for i := range a {
		x, y := a[i], b[i]
		if x.inset != y.inset {
			return "", false
		}
		var one []string
		if x.colour.Text != "" || y.colour.Text != "" {
			for _, c := range []*syntax.Token{&x.colour, &y.colour} {
				if c.Text == "" {
					*c = syntax.Token{Text: "currentcolor", Folded: "currentcolor"}
				}
			}
			ink, ok := join(x.colour, y.colour)
			if !ok {
				return "", false
			}
			one = append(one, ink)
		}
		for j := range most {
			size := [2]syntax.Token{{Text: "0px"}, {Text: "0px"}}
			if j < len(x.sizes) {
				size[0] = x.sizes[j]
			}
			if j < len(y.sizes) {
				size[1] = y.sizes[j]
			}
			text, ok := join(size[0], size[1])
			if !ok {
				return "", false
			}
			if j == 2 && strings.HasPrefix(text, "-") {
				text = "0px" // a blur is never less than none
			}
			one = append(one, text)
		}
		if x.inset {
			one = append(one, "inset")
		}
		out = append(out, strings.Join(one, " "))
	}
	text := strings.Join(out, ", ")
	_, ok := specified(name, text)
	return text, ok
}

func FilterShadows(text string) string {
	if !strings.Contains(text, "drop-shadow(") {
		return text
	}
	list, ok := syntax.Tokens(text)
	if !ok {
		return text
	}
	for i, t := range list {
		if t.Folded != "drop-shadow" {
			continue
		}
		shadows, valid := drops(grammar.TokenText(t.Args))
		if !valid || len(shadows) != 1 {
			continue
		}
		d := shadows[0]
		ink := d.colour.Text
		if ink == "" {
			ink = "currentcolor"
		}
		sizes := grammar.TokenText(d.sizes)
		if len(d.sizes) == 2 {
			sizes += " 0px"
		}
		list[i].Text = "drop-shadow(" + ink + " " + sizes + ")"
	}
	return grammar.TokenText(list)
}
