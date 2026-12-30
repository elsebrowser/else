package value

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Text serializes a simplified calculation as CSSOM does.
func (m *Math) Text() string {
	// Once a resolution is fully reduced, serialize it at CSSOM precision.
	// Keep full precision for terms nested in unresolved calculations.
	if m.op == "" && m.unit == "dppx" && math.Abs(m.value) >= 0.0000005 && !math.IsInf(m.value, 0) {
		return "calc(" + FormatNumber(m.value) + m.unit + ")"
	}
	switch m.op {
	case "", "+", "*", "neg", "inv", "channel", "pow":
		return "calc(" + m.inner() + ")"
	}
	return m.inner()
}

// FormatNumber writes a number to six decimal places, as scripts read it.
func FormatNumber(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "infinity"
	case math.IsInf(v, -1):
		return "-infinity"
	}
	if math.Abs(v) < 1e15 {
		v = math.Round(v*1e6) / 1e6
	}
	if v == 0 {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func (m *Math) inner() string {
	nested := func(m *Math) string {
		switch m.op {
		case "+", "*", "neg", "inv":
			return "(" + m.inner() + ")"
		}
		return m.inner()
	}
	switch m.op {
	case "":
		if m.unit != "" && (math.IsNaN(m.value) || math.IsInf(m.value, 0)) {
			return FormatNumber(m.value) + " * 1" + m.unit
		}
		// A tiny factor can cancel a large one once relative units
		// are known. Rounding it to zero here changes the calculation.
		// Likewise converting dpi to dppx often produces a recurring
		// decimal. Keep the precision while other terms remain unresolved.
		if m.unit == "dppx" || m.value != 0 && math.Abs(m.value) < 0.0000005 {
			return strconv.FormatFloat(m.value, 'g', -1, 64) + m.unit
		}
		return FormatNumber(m.value) + m.unit
	case "none":
		return "none"
	case "channel", "anchor":
		return m.mode
	case "neg":
		return "-1 * " + nested(m.args[0])
	case "inv":
		return "1 / " + nested(m.args[0])
	case "+":
		terms := slices.Clone(m.args)
		rank := func(m *Math) int {
			switch {
			case m.op != "":
				return 3
			case m.unit == "":
				return 0
			case m.unit == "%":
				return 1
			}
			return 2
		}
		slices.SortStableFunc(terms, func(a, b *Math) int {
			return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.unit, b.unit))
		})
		var out strings.Builder
		for i, term := range terms {
			switch {
			case i > 0 && term.op == "neg":
				out.WriteString(" - " + nested(term.args[0]))
			case i > 0 && term.op == "" && term.value < 0:
				out.WriteString(" - " + (&Math{value: -term.value, unit: term.unit}).inner())
			case i > 0:
				out.WriteString(" + " + nested(term))
			default:
				out.WriteString(nested(term))
			}
		}
		return out.String()
	case "*":
		var out strings.Builder
		for i, factor := range m.args {
			switch {
			case factor.op == "inv" && i > 0:
				out.WriteString(" / " + nested(factor.args[0]))
			case i > 0:
				out.WriteString(" * " + nested(factor))
			default:
				out.WriteString(nested(factor))
			}
		}
		return out.String()
	}
	var args []string
	if m.op == "round" && m.mode != "" && m.mode != "nearest" {
		args = append(args, m.mode)
	}
	for _, arg := range m.args {
		args = append(args, arg.inner())
	}
	if m.mode == "no-clamp" {
		args[0] = m.mode + " " + args[0]
	}
	return m.op + "(" + strings.Join(args, ", ") + ")"
}
