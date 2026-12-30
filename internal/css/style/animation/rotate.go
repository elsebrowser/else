package animation

import (
	"math"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/style/transform"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

type axisAngle struct {
	axis    [3]float64
	radians float64
}

func readRotation(text string) (axisAngle, bool) {
	r := axisAngle{axis: [3]float64{0, 0, 1}}
	if text == "none" {
		return r, true
	}
	parts := syntax.SplitValues(text, false)
	if len(parts) == 0 {
		return r, false
	}
	if _, ok := value.Radians(parts[0]); ok && parts[0] != "0" {
		parts = append(parts[1:], parts[0])
	}
	turn, ok := value.Radians(parts[len(parts)-1])
	if !ok {
		return r, false
	}
	r.radians = turn
	switch len(parts) {
	case 1:
	case 2:
		i := strings.Index("xyz", parts[0])
		if len(parts[0]) != 1 || i < 0 {
			return r, false
		}
		r.axis = [3]float64{}
		r.axis[i] = 1
	case 4:
		for i := range r.axis {
			v, err := value.Number(parts[i])
			if err != nil {
				return r, false
			}
			r.axis[i] = v
		}
		length := math.Hypot(math.Hypot(r.axis[0], r.axis[1]), r.axis[2])
		if length == 0 {
			return axisAngle{axis: [3]float64{0, 0, 1}}, true
		}
		for i := range r.axis {
			r.axis[i] /= length
		}
	default:
		return r, false
	}
	return r, true
}

func (r axisAngle) text() string {
	return value.Plain(r.axis[0]) + " " + value.Plain(r.axis[1]) + " " + value.Plain(r.axis[2]) + " " + value.Plain(r.radians*180/math.Pi) + "deg"
}

func (r axisAngle) quaternion() [4]float64 {
	s, c := math.Sincos(r.radians / 2)
	return [4]float64{r.axis[0] * s, r.axis[1] * s, r.axis[2] * s, c}
}

// Rotations around a common axis retain whole revolutions. For different
// axes use a quaternion product for addition and spherical interpolation
// along the shorter arc for animation.
func (a axisAngle) with(b axisAngle, part float64, add bool) (out axisAngle, turned bool) {
	if a.radians == 0 {
		a.axis = b.axis
	}
	if b.radians == 0 {
		b.axis = a.axis
	}
	if a.axis == b.axis {
		if add {
			a.radians += b.radians
		} else {
			a.radians += (b.radians - a.radians) * part
		}
		return a, false
	}
	x, y := a.quaternion(), b.quaternion()
	var q [4]float64
	if add {
		q = transform.Product(x, y)
	} else {
		q = transform.Slerp(x, y, part)
	}
	length := math.Hypot(math.Hypot(q[0], q[1]), q[2])
	if length < 1e-12 {
		return axisAngle{axis: [3]float64{0, 0, 1}}, true
	}
	for i := range a.axis {
		a.axis[i] = math.Round(q[i]/length*1e14) / 1e14
	}
	a.radians = 2 * math.Atan2(length, q[3])
	return a, true
}

// Rotate mixes or adds two values of the rotate property.
func Rotate(from, to string, part float64, add bool) (string, bool) {
	a, okA := readRotation(from)
	b, okB := readRotation(to)
	if !okA || !okB {
		return "", false
	}
	a, turned := a.with(b, part, add)
	switch {
	case !turned:
		return a.text(), true
	case a.radians == 0:
		return "0deg", true
	}
	// Serialize the resulting angle to six significant digits.
	angle := strconv.FormatFloat(a.radians*180/math.Pi, 'g', 6, 64)
	return value.Plain(a.axis[0]) + " " + value.Plain(a.axis[1]) + " " + value.Plain(a.axis[2]) + " " + angle + "deg", true
}
