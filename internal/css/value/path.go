package value

import (
	"math"
	"regexp"
	"strings"
)

var pathNumber = regexp.MustCompile(`^[+-]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[Ee][+-]?[0-9]+)?`)

// PathNumbers reads the numbers that follow a command of an SVG path, up to a
// limit.
func PathNumbers(s string, limit int, arc bool) ([]float64, bool) {
	return pathNumbers(s, limit, arc, 1e6)
}

// ViewBoxNumbers reads viewport coordinates independently of the path
// coordinate limit. A large viewBox does not allocate a large raster.
func ViewBoxNumbers(s string) ([]float64, bool) { return pathNumbers(s, 4, false, math.MaxInt32) }

func pathNumbers(s string, limit int, arc bool, bound float64) ([]float64, bool) {
	var values []float64
	for s = strings.TrimLeft(s, " ,\n\r\t"); s != ""; s = strings.TrimLeft(s, " ,\n\r\t") {
		if len(values) >= limit {
			return nil, false
		}
		// Each arc flag occupies exactly one character. The next flag
		// or coordinate may follow without whitespace or a comma.
		if arc && (len(values)%7 == 3 || len(values)%7 == 4) {
			if s[0] != '0' && s[0] != '1' {
				return nil, false
			}
			values = append(values, float64(s[0]-'0'))
			s = s[1:]
			continue
		}
		token := pathNumber.FindString(s)
		x, err := Number(token)
		if err != nil || math.Abs(x) > bound {
			return nil, false
		}
		values = append(values, x)
		s = s[len(token):]
	}
	return values, true
}
