package colour

import (
	"slices"
	"strings"
	"sync"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// Specified gives a colour as scripts read back what a sheet says, and
// whether it is a colour at all. Names stay as they are, plain colours take
// their standard form, and the functions that work from other colours keep
// their own shape around the standard form of those. Calculations have
// already been simplified, and are kept where the function is.
func Specified(v string) (string, bool) {
	v = strings.TrimSpace(v)
	out, ok := specified(v, 0)
	if ok && out != v && strings.Count(out, "(") > 1 {
		remember(out, v)
	}
	return out, ok
}

// written holds, for a standard form that rounds a colour inside it to whole
// steps of red, green and blue, the colour as it was written. A script that
// sets a colour leaves only its standard form in the style attribute, and the
// colour it computes to comes from what was written.
var written = struct {
	sync.Mutex
	from map[string]string
}{from: map[string]string{}}

func remember(standard, source string) {
	stub := Colour{Space: "srgb", Legacy: true}
	a, _ := read(standard, Context{Current: &stub}, 0)
	b, ok := read(source, Context{Current: &stub}, 0)
	written.Lock()
	defer written.Unlock()
	if !ok || a == b {
		delete(written.from, standard)
		return
	}
	if len(written.from) >= 4096 {
		clear(written.from)
	}
	written.from[standard] = source
}

// asWritten gives the colour a standard form was written as.
func asWritten(standard string) string {
	if strings.Count(standard, "(") < 2 {
		return standard
	}
	written.Lock()
	defer written.Unlock()
	if source, ok := written.from[standard]; ok {
		return source
	}
	return standard
}

func specified(v string, depth int) (string, bool) {
	open := strings.IndexByte(v, '(')
	if open < 0 {
		if v == "currentcolor" {
			return v, true
		}
		c, ok := named(v, Context{})
		if ok && v[0] == '#' {
			return c.Text(), true
		}
		return v, ok
	}
	body, rest, ok := syntax.FunctionArgs(v[open:])
	if !ok || rest != "" || depth > 16 {
		return "", false
	}
	switch name := v[:open]; name {
	case "color-mix":
		return mixText(body, depth+1)
	case "light-dark":
		pair := syntax.SplitValues(body, true)
		if len(pair) != 2 {
			return "", false
		}
		light, ok := specified(pair[0], depth+1)
		dark, valid := specified(pair[1], depth+1)
		return "light-dark(" + light + ", " + dark + ")", ok && valid
	case "contrast-color":
		c, ok := specified(strings.TrimSpace(body), depth+1)
		return "contrast-color(" + c + ")", ok
	default:
		return functionText(name, body, depth+1)
	}
}

// calculated is whether a channel is a math function, and waits is whether
// it is one of a kind the channel takes whose result is not known until it
// is on an element.
func calculated(part string) bool { return strings.Contains(part, "(") }

func waits(part string, reference float64) bool {
	if !calculated(part) {
		return false
	}
	if _, ok := channel(part, nil, reference); ok {
		return false
	}
	_, kind, _, ok := value.ReadNumber(part, false)
	return ok && (kind == value.KindNumber || kind == value.KindPercent && reference != 0 || kind == value.KindAngle && reference == 0)
}

// number writes a plain number in its standard form, with its unit.
func number(part string) string {
	if x, unit, ok := value.Dimension(part); ok {
		return value.FormatNumber(x) + unit
	}
	return part
}

func functionText(name, body string, depth int) (string, bool) {
	var values []string
	opacity, translucent := "", false
	old := false
	if name == "rgb" || name == "rgba" || name == "hsl" || name == "hsla" {
		if parts := syntax.SplitTop(body, ','); len(parts) > 1 {
			if len(parts) != 3 && len(parts) != 4 {
				return "", false
			}
			for i, part := range parts {
				if parts[i] = strings.TrimSpace(part); len(syntax.SplitValues(parts[i], false)) != 1 || strings.Contains(part, "/") {
					return "", false
				}
			}
			if values, old = parts[:3], true; len(parts) == 4 {
				opacity, translucent = parts[3], true
			}
		}
	}
	relative := false
	var how shape
	var ok bool
	if old {
		how, values, ok = shapeOf(name, values, false)
	} else {
		var channels string
		channels, opacity, translucent = cutSlash(body)
		opacity = strings.TrimSpace(opacity)
		values = syntax.SplitValues(strings.TrimSpace(channels), false)
		relative = len(values) > 1 && values[0] == "from"
		origin := ""
		if relative {
			origin = values[1]
		}
		if how, values, ok = shapeOf(name, values, relative); ok && relative {
			return relativeText(how, origin, values, opacity, translucent, depth)
		}
	}
	if !ok {
		return "", false
	}
	// A function whose channels are all known is the colour they make. The
	// functions that are read back as themselves keep their calculations.
	legacy := how.base == "rgb" || how.base == "hsl" || how.base == "hwb"
	late := translucent && waits(opacity, 1)
	for i, part := range values {
		late = late || waits(part, how.references[i])
	}
	if !late {
		c, ok := function(name, body, Context{}, depth)
		if !ok {
			return "", false
		}
		if legacy || !strings.Contains(body, "(") {
			return c.Text(), true
		}
	}
	if old && slices.Contains(append(values, opacity), "none") {
		return "", false
	}
	out := make([]string, 3)
	for i, part := range values {
		reference := how.references[i]
		switch {
		case part == "none":
		case calculated(part) && (!legacy || waits(part, reference)):
			if !legacy && !waits(part, reference) {
				if _, ok := channel(part, nil, reference); !ok {
					return "", false
				}
			}
		default:
			x, ok := channel(part, nil, reference)
			if !ok {
				return "", false
			}
			switch {
			case how.base == "rgb":
				x = min(255, max(0, x))
			case how.base == "hsl" && i == 1:
				x = max(0, x)
			case legacy || how.base == "color":
			case i == 0:
				x = min(reference, max(0, x))
			case i == 1 && how.references[2] == 0:
				x = max(0, x)
			}
			part = value.FormatNumber(x)
		}
		out[i] = part
	}
	text := how.base + "("
	if how.base == "color" {
		text += how.space + " "
	}
	text += strings.Join(out, " ")
	switch {
	case !translucent:
	case opacity == "none" || calculated(opacity) && (!legacy || waits(opacity, 1)):
		text += " / " + opacity
	default:
		x, ok := channel(opacity, nil, 1)
		if !ok {
			return "", false
		}
		if x < 1 {
			text += " / " + value.FormatNumber(max(0, x))
		}
	}
	return text + ")", true
}

// relativeText keeps a relative colour as it is written, around the
// standard form of the colour it starts from.
func relativeText(how shape, origin string, values []string, opacity string, translucent bool, depth int) (string, bool) {
	from, ok := specified(origin, depth)
	if !ok {
		return "", false
	}
	names := map[string]float64{how.keys[0]: 1, how.keys[1]: 1, how.keys[2]: 1, "alpha": 1}
	part := func(s string, reference float64) (string, bool) {
		if _, named := names[s]; s == "none" || named {
			return s, true
		}
		if _, ok := channel(s, names, reference); !ok && !waits(s, reference) {
			return "", false
		}
		if calculated(s) {
			return s, true
		}
		return number(s), true
	}
	text := how.base + "(from " + from
	if how.base == "color" {
		text += " " + how.space
	}
	for i, v := range values {
		v, ok := part(v, how.references[i])
		if !ok {
			return "", false
		}
		text += " " + v
	}
	if translucent {
		v, ok := part(opacity, 1)
		if !ok {
			return "", false
		}
		text += " / " + v
	}
	return text + ")", true
}

// mixText writes color-mix() with each share after its colour. Shares that
// are all the same and leave nothing over are left out, and one left out
// beside others that are written is written too.
func mixText(body string, depth int) (string, bool) {
	parts := syntax.SplitValues(body, true)
	text := "color-mix("
	if len(parts) > 0 && strings.HasPrefix(parts[0], "in ") {
		space, hue, ok := InterpolationMethod(parts[0])
		if !ok {
			return "", false
		}
		// The space that is used when none is given is not written.
		if space != "oklab" {
			if text += "in " + space; hue != "shorter" {
				text += " " + hue + " hue"
			}
			text += ", "
		}
		parts = parts[1:]
	}
	if len(parts) == 0 {
		return "", false
	}
	n := len(parts)
	colours, shares := make([]string, n), make([]string, n)
	amounts, written := make([]float64, n), make([]bool, n)
	math := false
	for i, part := range parts {
		c, amount, ok := share(part)
		if !ok {
			return "", false
		}
		if colours[i], ok = specified(c, depth); !ok {
			return "", false
		}
		switch {
		case amount == "":
			continue
		case calculated(amount):
			if _, kind, _, ok := value.ReadNumber(amount, false); !ok || kind != value.KindPercent {
				return "", false
			}
			math = true
		default:
			w, unit, valid := value.Dimension(amount)
			if !valid || unit != "%" || !(w >= 0 && w <= 100) {
				return "", false
			}
			amounts[i], amount = w, value.FormatNumber(w)+"%"
		}
		shares[i], written[i] = amount, true
	}
	if !math && slices.Contains(written, true) {
		weights(amounts, written)
		even := true
		for i, w := range amounts {
			even = even && w == amounts[0]
			shares[i] = value.FormatNumber(w) + "%"
		}
		if even && amounts[0]*float64(n) >= 100-1e-9 {
			clear(shares)
		}
	}
	for i, c := range colours {
		if i > 0 {
			text += ", "
		}
		if text += c; shares[i] != "" {
			text += " " + shares[i]
		}
	}
	return text + ")", true
}
