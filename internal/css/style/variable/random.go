package variable

import (
	"hash/maphash"
	"math"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"

	"golang.org/x/net/html"
)

// A name identifies a random fraction, not a particular range. Hashing
// the key keeps it stable across style reads without retaining DOM nodes.
func (v *Scope) randomNumber(args string, st *Substitution, active []binding) (string, bool) {
	property := st.property
	for i := len(active) - 1; i >= 0; i-- {
		if strings.HasPrefix(active[i].name, "--") {
			property = active[i].name
			break
		}
	}
	phase, prefix := 0, "ua-"
	if st.early {
		phase, prefix = 1, "ua-early-"
	}
	st.indices[phase]++
	index := st.indices[phase]
	args, ok := v.substitute(args, st, active)
	if !ok {
		return "", false
	}
	fields := syntax.SplitTop(args, ',')
	if len(fields) < 2 {
		return "", false
	}
	key := "auto"
	if first := strings.TrimSpace(fields[0]); len(fields) > 2 && (first == "auto" || strings.HasPrefix(first, "ua-") || strings.HasPrefix(first, "--") || strings.HasPrefix(first, "element-scoped") || strings.HasPrefix(first, "property-")) {
		key = first
		fields = fields[1:]
	}
	if len(fields) < 2 || len(fields) > 3 {
		return "", false
	}
	var element *html.Node
	if v != nil && (key == "auto" || strings.Contains(key, "element-scoped")) {
		element = v.Element
	}
	name := ""
	for part := range strings.FieldsSeq(key) {
		switch part {
		case "element-scoped":
			continue
		case "auto", "property-index-scoped":
			part = prefix + property + "-" + strconv.Itoa(index)
		case "property-scoped":
			part = prefix + property
		default:
			if !strings.HasPrefix(part, "ua-") && !strings.HasPrefix(part, "--") {
				return "", false
			}
		}
		if name != "" {
			return "", false
		}
		name = part
	}
	var numbers [3]float64
	unit := ""
	for i, field := range fields {
		field = strings.TrimSpace(field)
		if v != nil && v.Numbers != nil {
			if field, ok = v.Numbers(field); !ok {
				return "", false
			}
		}
		n, u, valid := value.Dimension(field)
		if !valid || i > 0 && u != unit {
			return "", false
		}
		if _, _, _, valid = value.ReadNumber(field, false); !valid {
			return "", false
		}
		unit, numbers[i] = u, n
	}
	hash := maphash.Comparable(choiceSeed, struct {
		element *html.Node
		name    string
	}{element, name})
	fraction := float64(hash>>11) / (1 << 53)
	lo, hi, step := numbers[0], numbers[1], numbers[2]
	span := max(0, hi-lo)
	result := lo + span*fraction
	if step > 0 && !math.IsInf(span/step, 0) {
		result = lo + step*math.Floor(fraction*(math.Floor(span/step)+1))
	}
	if unit == "" && (st.ident || strings.HasPrefix(property, "grid-")) {
		result = math.Floor(result + .5)
	}
	return value.FormatNumber(result) + unit, true
}
