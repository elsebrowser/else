package animation

import (
	"math"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

// linearStop is a point of a linear() easing as it is written: what comes
// out there, and how far along it is, which can be left out or given twice
// for a stop that stays level between two places.
type linearStop struct {
	out string
	at  []string
}

// linearStops reads the stops of a linear() easing. Each has one number, and
// up to two percentages together before or after it, and there are two stops
// or more.
func linearStops(args []syntax.Token) ([]linearStop, bool) {
	stops := []linearStop{{}}
	number := -1 // where the number of this stop is among its parts
	parts := 0
	closeStop := func() bool {
		s := stops[len(stops)-1]
		return s.out != "" && (number == 0 || number == parts-1)
	}
	for _, t := range args {
		if t.Text == "," {
			if !closeStop() {
				return nil, false
			}
			stops, number, parts = append(stops, linearStop{}), -1, 0
			continue
		}
		text, kind, _, ok := cssvalue.ReadNumber(t.Text, false)
		s := &stops[len(stops)-1]
		switch {
		case ok && kind == cssvalue.KindNumber && s.out == "":
			s.out, number = text, parts
		case ok && kind == cssvalue.KindPercent && len(s.at) < 2:
			s.at = append(s.at, text)
		default:
			return nil, false
		}
		parts++
	}
	return stops, closeStop() && len(stops) >= 2
}

// linearText writes a linear() easing with the number of each stop first.
func linearText(stops []linearStop) string {
	list := make([]string, len(stops))
	for i, s := range stops {
		list[i] = strings.Join(append([]string{s.out}, s.at...), " ")
	}
	return "linear(" + strings.Join(list, ", ") + ")"
}

// linearPoints gives each stop of a linear() easing its place: the first is
// at the start and the last at the end unless they say, those between that
// say nothing are spread evenly, and none comes before the one ahead of it.
func linearPoints(stops []linearStop) (out, at []float64) {
	var given []bool
	for _, s := range stops {
		v, _ := worked(s.out, 0)
		places := s.at
		if len(places) == 0 {
			places = []string{""}
		}
		for _, place := range places {
			p, kind, ok := cssvalue.ResolveDimension(place, nil)
			out, at, given = append(out, v), append(at, p/100), append(given, ok && kind == cssvalue.KindPercent)
		}
	}
	last := len(at) - 1
	if !given[0] {
		at[0], given[0] = 0, true
	}
	if !given[last] {
		at[last], given[last] = 1, true
	}
	high := at[0]
	for i := 1; i <= last; i++ {
		if !given[i] {
			continue
		}
		at[i] = max(at[i], high)
		high = at[i]
	}
	for i := 1; i < last; i++ {
		if given[i] {
			continue
		}
		next := i
		for !given[next] {
			next++
		}
		for k := i; k < next; k++ {
			at[k] = at[i-1] + (at[next]-at[i-1])*float64(k-i+1)/float64(next-i+1)
		}
		i = next
	}
	return out, at
}

// UsedEasing is told when the numbers of a value came of sums that have
// already been worked out, and so may be past what the easing takes.
func UsedEasing(value string, sums bool, em float64) string {
	if !strings.Contains(value, "(") {
		return value
	}
	list := syntax.SelectorList(value)
	for i, item := range list {
		t, ok := syntax.Tokens(strings.TrimSpace(item))
		if !ok || len(t) != 1 || !t[0].Function {
			continue
		}
		var numbers []float64
		word := ""
		for _, arg := range t[0].Args {
			if arg.Text == "," {
				continue
			}
			if v, ok := worked(arg.Text, em); ok {
				numbers = append(numbers, v)
			} else {
				word = ", " + arg.Folded
			}
		}
		switch {
		case t[0].Folded == "linear":
			stops, ok := linearStops(t[0].Args)
			if !ok {
				continue
			}
			out, at := linearPoints(stops)
			points := make([]string, len(out))
			for k := range out {
				points[k] = cssvalue.FormatNumber(out[k]) + " " + cssvalue.FormatNumber(at[k]*100) + "%"
			}
			list[i] = "linear(" + strings.Join(points, ", ") + ")"
		case t[0].Folded == "cubic-bezier" && len(numbers) == 4 && (sums || strings.Count(item, "(") > 1):
			numbers[0], numbers[2] = min(max(numbers[0], 0), 1), min(max(numbers[2], 0), 1)
			for k, v := range numbers {
				points := cssvalue.FormatNumber(v)
				if k == 0 {
					list[i] = "cubic-bezier(" + points
				} else {
					list[i] += ", " + points
				}
			}
			list[i] += ")"
		case t[0].Folded == "steps" && len(numbers) == 1 && (sums || strings.Count(item, "(") > 1):
			least := 1.0
			if word == ", jump-none" {
				least = 2
			}
			list[i] = "steps(" + cssvalue.FormatNumber(max(math.Floor(numbers[0]+.5), least)) + word + ")"
		}
	}
	return strings.Join(list, ", ")
}

// worked returns the number that a number or a sum of numbers comes to.
func worked(s string, em float64) (float64, bool) {
	var units *cssvalue.Units
	if em > 0 {
		units = &cssvalue.Units{Length: func(unit string) (float64, bool) { return em, unit == "em" }}
	}
	v, kind, ok := cssvalue.ResolveDimension(s, units)
	return v, ok && kind == cssvalue.KindNumber
}

// linearEase follows the straight lines between the stops of a linear()
// easing, carrying the first and the last on past the ends.
func linearEase(args []syntax.Token, part float64) float64 {
	stops, ok := linearStops(args)
	if !ok {
		return part
	}
	out, at := linearPoints(stops)
	i := 0
	for i < len(at)-2 && part >= at[i+1] {
		i++
	}
	// Two stops in one place make a jump, which has no slope to follow.
	if at[i+1] == at[i] {
		if part < at[i] {
			return out[i]
		}
		return out[i+1]
	}
	return out[i] + (out[i+1]-out[i])*(part-at[i])/(at[i+1]-at[i])
}

func SpecifiedLinearEasing(t syntax.Token) (string, bool) {
	if !t.Function || t.Folded != "linear" {
		return "", false
	}
	stops, ok := linearStops(t.Args)
	if !ok {
		return "", false
	}
	// A sum that comes to no number is nothing, and is written so.
	text := linearText(stops)
	if !strings.Contains(text, "NaN") {
		return text, true
	}
	return UsedEasing(text, false, 0), true
}

// Ease returns how far a step has come when part of its time has passed.
func Ease(name string, part float64) float64 {
	switch name {
	case "linear":
		return part
	case "", "ease":
		return bezier(part, .25, .1, .25, 1)
	case "ease-in":
		return bezier(part, .42, 0, 1, 1)
	case "ease-out":
		return bezier(part, 0, 0, .58, 1)
	case "ease-in-out":
		return bezier(part, .42, 0, .58, 1)
	case "step-start":
		name = "steps(1, start)"
	case "step-end":
		name = "steps(1)"
	}
	t, ok := syntax.Tokens(name)
	if !ok || len(t) != 1 || !t[0].Function {
		return part
	}
	var numbers []float64
	word := ""
	for _, arg := range t[0].Args {
		if v, _, ok := cssvalue.Dimension(arg.Text); ok {
			numbers = append(numbers, v)
		} else if arg.Text != "," {
			word = arg.Folded
		}
	}
	switch {
	case t[0].Folded == "linear":
		return linearEase(t[0].Args, part)
	case t[0].Folded == "cubic-bezier" && len(numbers) == 4:
		return bezier(part, numbers[0], numbers[1], numbers[2], numbers[3])
	case t[0].Folded == "steps" && len(numbers) == 1 && numbers[0] >= 1:
		// A step is taken at the very time it is due, whatever the arithmetic lost.
		n, at := numbers[0], math.Floor(part*numbers[0]+1e-9)
		switch word {
		case "start", "jump-start":
			at++
		case "jump-both":
			at, n = at+1, n+1
		case "jump-none":
			n = max(1, n-1)
		}
		// Time outside the animation steps on at the same rate, but for the
		// first and last steps, which are not left before or after it.
		if part >= 0 {
			at = max(at, 0)
		}
		if part <= 1 {
			at = min(at, n)
		}
		return at / n
	}
	return part
}

// bezier returns the height of a curve from 0,0 to 1,1 at a distance along it.
func bezier(x, x1, y1, x2, y2 float64) float64 {
	// Outside its ends a curve goes on as it left them.
	switch {
	case x < 0 && x1 > 0:
		return x * y1 / x1
	case x < 0 && y1 == 0 && x2 > 0:
		return x * y2 / x2
	case x > 1 && x2 < 1:
		return 1 + (x-1)*(y2-1)/(x2-1)
	case x > 1 && y2 == 1 && x1 < 1:
		return 1 + (x-1)*(y1-1)/(x1-1)
	case x <= 0:
		return 0
	case x >= 1:
		return 1
	}
	at := func(t, a, b float64) float64 { return 3*(1-t)*(1-t)*t*a + 3*(1-t)*t*t*b + t*t*t }
	low, high := 0.0, 1.0
	for range 40 {
		t := (low + high) / 2
		pos := at(t, x1, x2)
		if pos == x {
			return at(t, y1, y2)
		}
		if pos < x {
			low = t
		} else {
			high = t
		}
	}
	return at((low+high)/2, y1, y2)
}
