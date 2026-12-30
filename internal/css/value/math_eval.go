package value

import (
	"math"
	"slices"
)

func compute(op, mode string, v []float64) float64 {
	a, b := v[0], 1.
	if len(v) > 1 {
		b = v[1]
	}
	const degree = math.Pi / 180
	switch op {
	case "min":
		for _, x := range v[1:] {
			a = min(a, x)
		}
		return a
	case "max":
		for _, x := range v[1:] {
			a = max(a, x)
		}
		return a
	case "clamp":
		return max(a, min(b, v[2]))
	case "progress":
		// Equal ends would divide by zero, so step between them.
		x := (a - b) / (v[2] - b)
		if b == v[2] {
			x = 0
			if a != b {
				x = math.Copysign(math.Inf(1), a-b)
			}
			if mode == "" {
				return 0
			}
		}
		if mode == "" {
			x = max(0, min(1, x))
		}
		return x
	case "round":
		return roundTo(mode, a, b)
	case "mod":
		if math.IsInf(b, 0) && !math.IsInf(a, 0) {
			if math.Signbit(a) != math.Signbit(b) {
				return math.NaN()
			}
			return a
		}
		r := math.Mod(a, b)
		if r == 0 {
			return math.Copysign(0, b)
		}
		if math.Signbit(r) != math.Signbit(b) {
			r += b
		}
		return r
	case "rem":
		return math.Mod(a, b)
	case "hypot":
		if len(v) == 1 {
			return math.Abs(a)
		}
		for _, x := range v[1:] {
			if math.IsNaN(a) || math.IsNaN(x) {
				return math.NaN()
			}
			a = math.Hypot(a, x)
		}
		return a
	case "abs":
		return math.Abs(a)
	case "sign":
		if a > 0 {
			return 1
		} else if a < 0 {
			return -1
		}
		return a
	case "sin", "cos", "tan":
		if mode == "deg" {
			// Quarter turns are exact.
			if turn := math.Mod(a, 360); a != 0 && math.Mod(turn, 90) == 0 {
				quarter := (int(turn)/90 + 4) % 4
				sin, cos := [4]float64{0, 1, 0, -1}[quarter], [4]float64{1, 0, -1, 0}[quarter]
				switch op {
				case "sin":
					return sin
				case "cos":
					return cos
				}
				if cos == 0 {
					return math.Inf(int(sin))
				}
				return 0
			}
			a *= degree
		}
		switch op {
		case "sin":
			return math.Sin(a)
		case "cos":
			return math.Cos(a)
		}
		return math.Tan(a)
	case "asin":
		return math.Asin(a) / degree
	case "acos":
		return math.Acos(a) / degree
	case "atan":
		return math.Atan(a) / degree
	case "atan2":
		return math.Atan2(a, b) / degree
	case "pow":
		if math.IsNaN(a) || math.IsNaN(b) || math.Abs(a) == 1 && math.IsInf(b, 0) {
			return math.NaN()
		}
		return math.Pow(a, b)
	case "sqrt":
		return math.Sqrt(a)
	case "exp":
		return math.Exp(a)
	case "log":
		if len(v) == 1 {
			return math.Log(a)
		}
		switch b {
		case 1:
			return math.NaN()
		}
		if a == 1 && !math.IsNaN(b) {
			return 0
		}
		switch b {
		case 2:
			return math.Log2(a)
		case 10:
			return math.Log10(a)
		}
		return math.Log(a) / math.Log(b)
	}
	return math.NaN()
}

func roundTo(mode string, a, step float64) float64 {
	step = math.Abs(step)
	switch {
	case math.IsNaN(a) || math.IsNaN(step) || step == 0 || math.IsInf(a, 0) && math.IsInf(step, 0):
		return math.NaN()
	case math.IsInf(a, 0) || a == 0:
		return a
	case math.IsInf(step, 0):
		if mode == "up" && a > 0 || mode == "down" && a < 0 {
			return a * step
		}
		return math.Copysign(0, a)
	}
	low, high := math.Floor(a/step)*step, math.Ceil(a/step)*step
	if low == high {
		return a
	}
	if high == 0 {
		high = math.Copysign(0, -1)
	}
	switch mode {
	case "up":
		return high
	case "down":
		return low
	case "to-zero":
		if a > 0 {
			return low
		}
		return high
	}
	if high-a <= a-low {
		return high
	}
	return low
}

// evaluate gives the pixels of a simplified calculation.
func (m *Math) evaluate(base float64) float64 {
	switch m.op {
	case "":
		if m.unit == "%" {
			return m.value * base / 100
		}
		return m.value
	case "neg":
		return -m.args[0].evaluate(base)
	case "inv":
		return 1 / m.args[0].evaluate(base)
	}
	var buffer [4]float64
	values := buffer[:0]
	for _, arg := range m.args {
		values = append(values, arg.evaluate(base))
	}
	if len(values) == 0 {
		return math.NaN()
	}
	switch m.op {
	case "+":
		for _, v := range values[1:] {
			values[0] += v
		}
		return values[0]
	case "*":
		for _, v := range values[1:] {
			values[0] *= v
		}
		return values[0]
	}
	return compute(m.op, m.mode, values)
}

func (m *Math) hasPercent() bool {
	return m.unit == "%" || slices.ContainsFunc(m.args, (*Math).hasPercent)
}
