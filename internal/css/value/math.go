package value

import (
	"math"
	"strings"
)

// Kinds of number that a calculation may give.
const (
	KindNumber = iota
	KindLength
	KindAngle
	KindTime
	KindFrequency
	KindResolution
	KindFlex
	KindPercent
	kinds
)

// mathType holds the power of each kind, so that lengths may be multiplied
// and divided as long as the whole calculation comes back to one kind.
type mathType [kinds]int8

type mathUnit struct {
	kind   int
	factor float64 // to the canonical unit, or 0 when it depends on the element
	name   string  // canonical unit
}

var mathUnits = map[string]mathUnit{
	"px": {KindLength, 1, "px"}, "cm": {KindLength, 96 / 2.54, "px"}, "mm": {KindLength, 96 / 25.4, "px"}, "q": {KindLength, 96 / 101.6, "px"},
	"in": {KindLength, 96, "px"}, "pt": {KindLength, 96. / 72, "px"}, "pc": {KindLength, 16, "px"},
	"deg": {KindAngle, 1, "deg"}, "grad": {KindAngle, 0.9, "deg"}, "rad": {KindAngle, 180 / math.Pi, "deg"}, "turn": {KindAngle, 360, "deg"},
	"s": {KindTime, 1, "s"}, "ms": {KindTime, 0.001, "s"},
	"hz": {KindFrequency, 1, "hz"}, "khz": {KindFrequency, 1000, "hz"},
	"dppx": {KindResolution, 1, "dppx"}, "x": {KindResolution, 1, "dppx"}, "dpi": {KindResolution, 1. / 96, "dppx"}, "dpcm": {KindResolution, 2.54 / 96, "dppx"},
	"fr": {KindFlex, 1, "fr"}, "%": {KindPercent, 1, "%"},
}

func init() {
	for _, unit := range strings.Fields("em ex ch cap ic lh rem rex rch rcap ric rlh cqw cqh cqi cqb cqmin cqmax") {
		mathUnits[unit] = mathUnit{KindLength, 0, unit}
	}
	for _, size := range []string{"", "s", "l", "d"} {
		for _, side := range strings.Fields("vw vh vi vb vmin vmax") {
			mathUnits[size+side] = mathUnit{KindLength, 0, size + side}
		}
	}
}

// Units resolves what a calculation takes from its element.
type Units struct {
	Length  func(unit string) (float64, bool) // pixels in one relative unit
	Sibling func(count bool) int              // sibling-index(), or sibling-count()
}

// Math is a parsed calculation: a number with a unit, "+" for a sum, "*" for
// a product, "neg", "inv", "channel" for one of a
// relative colour, or the name of a function.
type Math struct {
	op    string
	value float64
	unit  string
	mode  string // rounding strategy, "deg" for trigonometry on an angle, or a channel's name
	args  []*Math
}

func (t mathType) kind() (int, bool) {
	kind := KindNumber
	for i, power := range t {
		if power == 0 {
			continue
		}
		if power != 1 || kind != KindNumber {
			return 0, false
		}
		kind = i
	}
	return kind, true
}

// typed checks that a calculation adds and compares only like with like.
func (m *Math) typed(percentKind int) (t mathType, ok bool) {
	if m.op == "anchor" {
		t[KindLength] = 1
		return t, true
	}
	if m.op == "" {
		if m.unit != "" {
			kind := mathUnits[m.unit].kind
			if kind == KindPercent {
				kind = percentKind
			}
			t[kind] = 1
		}
		return t, true
	}
	same := true
	var types []mathType
	for _, arg := range m.args {
		if arg.op == "none" {
			continue
		}
		each, ok := arg.typed(percentKind)
		if !ok {
			return t, false
		}
		types = append(types, each)
		same = same && each == types[0]
	}
	var number, angle mathType
	angle[KindAngle] = 1
	switch m.op {
	case "+", "neg", "min", "max", "clamp", "mod", "rem", "hypot", "abs":
		return types[0], same
	case "round":
		return types[0], same && (len(types) == 2 || types[0] == number)
	case "*":
		for _, each := range types {
			for i := range t {
				t[i] += each[i]
			}
		}
		return t, true
	case "inv":
		for i := range t {
			t[i] = -types[0][i]
		}
		return t, true
	case "progress":
		total := int8(0)
		for _, power := range types[0] {
			total += max(power, -power)
		}
		return number, same && total <= 1
	case "sign":
		return number, same
	case "sin", "cos", "tan":
		if types[0] == angle {
			m.mode = "deg"
		}
		return number, types[0] == angle || types[0] == number
	case "asin", "acos", "atan":
		return angle, types[0] == number
	case "atan2":
		return angle, same
	case "pow", "sqrt", "exp", "log":
		return number, same && types[0] == number
	}
	return number, true
}
