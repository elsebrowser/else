package value

import (
	"math"
	"slices"
)

// Simplify folds what is known. Relative units stay when units is nil, and
// percentages always stay.
func (m *Math) Simplify(units *Units) *Math {
	if m.op == "" {
		unit, known := mathUnits[m.unit]
		if !known {
			return m
		}
		if unit.factor != 0 {
			return &Math{value: m.value * unit.factor, unit: unit.name}
		}
		if units != nil && units.Length != nil {
			if pixels, ok := units.Length(m.unit); ok {
				size := m.value * pixels
				if m.unit == "ch" {
					size = Characters(m.value, pixels)
				}
				return &Math{value: size, unit: "px"}
			}
		}
		return m
	}
	args := make([]*Math, len(m.args))
	for i, arg := range m.args {
		args[i] = arg.Simplify(units)
	}
	switch m.op {
	case "none", "channel", "anchor":
		return m
	case "sibling-index", "sibling-count":
		if units != nil && units.Sibling != nil {
			return &Math{value: float64(units.Sibling(m.op == "sibling-count"))}
		}
		return m
	case "+":
		return sumOf(args)
	case "*":
		return productOf(args)
	case "neg":
		return negate(args[0])
	case "inv":
		if args[0].op == "" && args[0].unit == "" {
			return &Math{value: 1 / args[0].value}
		}
		if args[0].op == "inv" {
			return args[0].args[0]
		}
		return &Math{op: "inv", args: args}
	case "clamp":
		low, high := args[0].op == "none", args[2].op == "none"
		switch {
		case low && high:
			return args[1]
		case low:
			return (&Math{op: "min", args: args[1:]}).Simplify(units)
		case high:
			return (&Math{op: "max", args: args[:2]}).Simplify(units)
		}
	case "min", "max":
		// Arguments in the same unit can already be compared, except for
		// percentages, whose base may be negative.
		var kept []*Math
		for _, arg := range args {
			at := -1
			if arg.op == "" && arg.unit != "%" {
				at = slices.IndexFunc(kept, func(k *Math) bool { return k.op == "" && k.unit == arg.unit })
			}
			if at < 0 {
				kept = append(kept, arg)
			} else {
				kept[at] = &Math{value: compute(m.op, "", []float64{kept[at].value, arg.value}), unit: arg.unit}
			}
		}
		if len(kept) == 1 {
			return kept[0]
		}
		return &Math{op: m.op, args: kept}
	}
	values := make([]float64, len(args))
	for i, arg := range args {
		// Relative units can resolve to zero. A sign cannot be folded
		// until their scale is known.
		if u, ok := mathUnits[arg.unit]; ok && u.factor == 0 && arg.value != 0 && m.op == "sign" {
			return &Math{op: m.op, mode: m.mode, args: args}
		}
		// The sign of a percentage depends on what it is a percentage of.
		if arg.op != "" || arg.unit != args[0].unit || arg.unit == "%" && (m.op == "sign" || m.op == "abs") {
			return &Math{op: m.op, mode: m.mode, args: args}
		}
		values[i] = arg.value
	}
	out := &Math{value: compute(m.op, m.mode, values)}
	switch m.op {
	case "clamp", "round", "mod", "rem", "hypot", "abs":
		out.unit = args[0].unit
	case "asin", "acos", "atan", "atan2":
		out.unit = "deg"
	}
	return out
}

// definite reports whether a calculation holds nothing but numbers and
// percentages.
func (m *Math) definite() bool {
	if m.op == "" {
		return m.unit == "" || m.unit == "%"
	}
	return len(m.args) > 0 && !slices.ContainsFunc(m.args, func(arg *Math) bool { return arg.op != "none" && !arg.definite() })
}

// settled compares percentages that have no base to wait for, as only those
// of lengths do.
func (m *Math) settled(kind int, asLength bool) *Math {
	if !asLength && kind == KindNumber && m.op != "" && m.hasPercent() && m.definite() {
		return &Math{value: m.evaluate(100)}
	}
	if asLength || kind != KindPercent || m.op == "" || !m.definite() {
		return m
	}
	return &Math{value: m.evaluate(100), unit: "%"}
}

func negate(m *Math) *Math {
	switch m.op {
	case "":
		return &Math{value: -m.value, unit: m.unit}
	case "neg":
		return m.args[0]
	case "+":
		out := &Math{op: "+"}
		for _, arg := range m.args {
			out.args = append(out.args, negate(arg))
		}
		return out
	}
	return &Math{op: "neg", args: []*Math{m}}
}

func sumOf(args []*Math) *Math {
	var terms []*Math
	for _, arg := range args {
		parts := []*Math{arg}
		if arg.op == "+" {
			parts = arg.args
		}
		for _, part := range parts {
			at := -1
			if part.op == "" {
				at = slices.IndexFunc(terms, func(t *Math) bool { return t.op == "" && t.unit == part.unit })
			}
			if at < 0 {
				terms = append(terms, part)
			} else {
				terms[at] = &Math{value: terms[at].value + part.value, unit: part.unit}
			}
		}
	}
	if len(terms) == 1 {
		return terms[0]
	}
	return &Math{op: "+", args: terms}
}

func productOf(args []*Math) *Math {
	var factors []*Math
	for _, arg := range args {
		if arg.op == "*" {
			factors = append(factors, arg.args...)
		} else if arg.op == "neg" {
			factors = append(factors, &Math{value: -1}, arg.args[0])
		} else {
			factors = append(factors, arg)
		}
	}
	// Fold the plain numbers, then the units that cancel.
	var number *Math
	var rest []*Math
	for _, f := range factors {
		if f.op != "" || f.unit != "" {
			rest = append(rest, f)
		} else if number == nil {
			number = f
		} else {
			number = &Math{value: number.value * f.value}
		}
	}
	if len(rest) == 0 {
		return number
	}
	if len(rest) == 1 && rest[0].op == "+" && number != nil && !slices.ContainsFunc(rest[0].args, func(m *Math) bool { return m.op != "" }) {
		out := &Math{op: "+"}
		for _, arg := range rest[0].args {
			out.args = append(out.args, &Math{value: arg.value * number.value, unit: arg.unit})
		}
		return out
	}
	value := 1.
	if number != nil {
		value = number.value
	}
	powers := map[string]int{}
	numeric := true
	for _, f := range rest {
		switch {
		case f.op == "":
			value *= f.value
			powers[f.unit]++
		case f.op == "inv" && f.args[0].op == "":
			value /= f.args[0].value
			powers[f.args[0].unit]--
		default:
			numeric = false
		}
	}
	unit, total := "", 0
	for name, power := range powers {
		if power != 0 {
			unit = name
			total += max(power, -power)
		}
	}
	if numeric {
		if total == 0 || total == 1 && powers[unit] == 1 {
			return &Math{value: value, unit: unit}
		}
	}
	// Fold what is known into one term, which goes before the rest.
	var waiting []*Math
	for _, f := range rest {
		if f.op != "" && (f.op != "inv" || f.args[0].op != "") {
			waiting = append(waiting, f)
		}
	}
	if len(waiting) > 0 && len(waiting) < len(rest) && (total == 0 || total == 1 && powers[unit] == 1) {
		if value == 1 && unit == "" && len(waiting) == 1 {
			return waiting[0]
		}
		return &Math{op: "*", args: append([]*Math{{value: value, unit: unit}}, waiting...)}
	}
	// Keep a unit factor on a product that cannot yet be reduced.
	// Dropping it can distribute a surrounding negation into a sum.
	if number != nil && (number.value != 1 || len(rest) == 1 && rest[0].op != "") {
		rest = append([]*Math{number}, rest...)
	}
	if len(rest) == 1 {
		return rest[0]
	}
	return &Math{op: "*", args: rest}
}

// NonnegativeSum reports whether a simplified length is a sum of
// nonnegative pixel and percentage terms, assuming a nonnegative base.
func (m *Math) NonnegativeSum() bool {
	if m.op == "+" {
		for _, term := range m.args {
			if !term.NonnegativeSum() {
				return false
			}
		}
		return true
	}
	return m.op == "" && (m.unit == "px" || m.unit == "%") && m.value >= 0
}

// Characters is the size of a number of digits of a given width, in pixels. It
// is rounded away from nothing to a 64th, as a line of text is, so that a line
// of as many fits in it.
func Characters(n, width float64) float64 {
	size := n * width * 64
	return math.Copysign(math.Ceil(math.Abs(size)-1e-3), size) / 64
}
