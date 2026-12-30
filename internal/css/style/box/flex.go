package box

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

type FlexStyle struct {
	AlignSelf, JustifySelf             string
	Order, FlexLineCount               int
	FlexBalance                        bool
	Column, Reverse, Wrap, WrapReverse bool
	Grow, Shrink                       float64
	Basis, MinWidth, RowGap, ColumnGap value.Length
	Justify, AlignItems, AlignContent  string
	JustifyItems                       string
	// JustifyLegacy is set when justify-items has the legacy keyword with a
	// side, which the children take unless they state their own.
	JustifyLegacy bool
	JustifyStated bool
}

// Copy applies a CSS-wide keyword using the chosen initial or inherited values.
func (c *FlexStyle) Copy(name string, from *FlexStyle, inherited bool) bool {
	switch name {
	case "order":
		c.Order = from.Order
	case "flex-grow":
		c.Grow = from.Grow
	case "flex-shrink":
		c.Shrink = from.Shrink
	case "flex-basis":
		c.Basis = from.Basis
	case "flex":
		c.Grow, c.Shrink, c.Basis = from.Grow, from.Shrink, from.Basis
	case "flex-direction":
		c.Column, c.Reverse = from.Column, from.Reverse
	case "flex-line-count":
		c.FlexLineCount = from.FlexLineCount
	case "flex-wrap":
		c.FlexBalance = from.FlexBalance
		c.Wrap, c.WrapReverse = from.Wrap, from.WrapReverse
	case "flex-flow":
		c.FlexBalance = from.FlexBalance
		c.Column, c.Reverse, c.Wrap, c.WrapReverse = from.Column, from.Reverse, from.Wrap, from.WrapReverse
	case "align-items":
		c.AlignItems = from.AlignItems
	case "align-content":
		c.AlignContent = from.AlignContent
	case "align-self":
		c.AlignSelf = from.AlignSelf
	case "justify-items", "place-items":
		if name == "place-items" {
			c.AlignItems = from.AlignItems
		}
		// The initial legacy keyword takes the parent's legacy alignment.
		c.JustifyItems, c.JustifyLegacy = from.JustifyItems, from.JustifyLegacy
		c.JustifyStated = inherited || from.JustifyStated
	case "justify-content":
		c.Justify = from.Justify
	case "justify-self":
		c.JustifySelf = from.JustifySelf
	case "place-content":
		c.AlignContent, c.Justify = from.AlignContent, from.Justify
	case "place-self":
		c.AlignSelf, c.JustifySelf = from.AlignSelf, from.JustifySelf

	default:
		return false
	}
	return true
}

func flexDirection(v string) bool {
	return v == "row" || v == "row-reverse" || v == "column" || v == "column-reverse"
}

func (c *FlexStyle) Apply(name, v string, em, root float64, viewport int, specified func(string, string) (string, bool)) {
	dim := func(x string) (value.Length, bool) { return value.ParseLength(x, em, root, viewport) }
	switch name {
	case "flex-line-count":
		if count, err := value.WholeNumber(v); err == nil {
			c.FlexLineCount = max(1, count)
		}
	case "order":
		if order, err := value.WholeNumber(v); err == nil {
			c.Order = order
		}
	case "flex-flow":
		direction := "row"
		parts := strings.Fields(v)
		if len(parts) > 0 && flexDirection(parts[0]) {
			direction, parts = parts[0], parts[1:]
		} else if len(parts) > 0 && flexDirection(parts[len(parts)-1]) {
			direction, parts = parts[len(parts)-1], parts[:len(parts)-1]
		}
		if c.setWrap(strings.Join(parts, " ")) {
			c.Column, c.Reverse = strings.HasPrefix(direction, "column"), strings.HasSuffix(direction, "-reverse")
		}
	case "flex-direction":
		if flexDirection(v) {
			c.Column, c.Reverse = strings.HasPrefix(v, "column"), strings.HasSuffix(v, "-reverse")
		}
	case "flex-wrap":
		c.setWrap(v)
	case "align-self", "justify-self":
		if place, ok := placement(name, v, specified); ok {
			if name == "align-self" {
				c.AlignSelf = place
			} else {
				c.JustifySelf = place
			}
		}
	case "justify-content", "align-content":
		if place, ok := placement(name, v, specified); ok {
			if place == "normal" || place == "stretch" {
				place = ""
			}
			if name == "align-content" {
				c.AlignContent = place
			} else {
				c.Justify = place
			}
		}
	case "align-items", "justify-items":
		if place, ok := placement(name, v, specified); ok {
			if place == "normal" {
				place = ""
			}
			if name == "align-items" {
				c.AlignItems = place
			} else {
				legacy := slices.Contains(strings.Fields(v), "legacy")
				c.JustifyItems, c.JustifyLegacy, c.JustifyStated = place, legacy && place != "", !legacy || place != ""
			}
		}
	case "gap", "row-gap", "column-gap", "grid-gap", "grid-row-gap", "grid-column-gap":
		name = strings.TrimPrefix(name, "grid-")
		parts := syntax.SplitValues(v, false)
		if len(parts) < 1 || len(parts) > 2 || name != "gap" && len(parts) > 1 {
			return
		}
		var size [2]value.Length
		for i := range size {
			var ok bool
			if v := parts[i%len(parts)]; v == "normal" {
				continue
			} else if size[i], ok = dim(v); !ok {
				return
			}
		}
		if name != "column-gap" {
			c.RowGap = size[0]
		}
		if name != "row-gap" {
			c.ColumnGap = size[1]
		}
	case "flex-shrink", "flex-grow":
		if x, ok := value.Factor(v); ok {
			if name == "flex-grow" {
				c.Grow = x
			} else {
				c.Shrink = x
			}
		}
	case "flex-basis":
		if d, ok := basisLength(v, dim); ok {
			c.Basis = d
		}
	case "flex":
		switch v {
		case "none":
			v = "0 0 auto"
		case "auto":
			v = "1 1 auto"
		case "initial", "unset":
			v = "0 1 auto"
		}
		fields := syntax.SplitValues(strings.TrimSpace(v), false)
		if len(fields) == 0 || len(fields) > 3 {
			return
		}
		// The basis can precede the pair of flex factors. A bare zero
		// in first position is always a factor.
		if _, number := value.Factor(fields[0]); !number && len(fields) > 1 {
			first := fields[0]
			copy(fields, fields[1:])
			fields[len(fields)-1] = first
		}
		grow, shrink, basis := 1., 1., value.Length{Set: true, Percent: true}
		if x, ok := value.Factor(fields[0]); ok {
			grow = x
			fields = fields[1:]
			if len(fields) > 0 {
				if y, ok := value.Factor(fields[0]); ok {
					shrink = y
					fields = fields[1:]
				}
			}
		}
		if len(fields) > 1 {
			return
		}
		if len(fields) == 1 {
			var ok bool
			if basis, ok = basisLength(fields[0], dim); !ok {
				return
			}
		}
		c.Grow, c.Shrink, c.Basis = grow, shrink, basis
	}
}

func basisLength(v string, dim func(string) (value.Length, bool)) (value.Length, bool) {
	switch v {
	case "auto":
		return value.Length{Auto: true, Set: true}, true
	case "content":
		return value.Length{Auto: true, Set: true, Keyword: value.Content}, true
	}
	if d, ok := SizeKeyword(v, dim); ok {
		return d, true
	}
	return dim(v)
}

// placement reads the value of an alignment property. Text runs from left to
// right, so some keywords are the same. Safe alignment keeps its keyword, for
// when there turns out to be no room.
func placement(name, v string, specified func(string, string) (string, bool)) (string, bool) {
	if v == "initial" || v == "unset" {
		if strings.HasSuffix(name, "-self") {
			return "", true
		}
		return "normal", true
	}
	v, ok := specified(name, v)
	if !ok {
		return "", false
	}
	safe := ""
	if rest, ok := strings.CutPrefix(v, "unsafe "); ok {
		// Only blocks and positioned boxes are safe unless told otherwise.
		if v = rest; name == "align-content" || name == "justify-self" || name == "align-self" {
			safe = "unsafe "
		}
	}
	if rest, ok := strings.CutPrefix(v, "safe "); ok {
		v, safe = rest, "safe "
	}
	v = strings.TrimSpace(strings.TrimPrefix(v, "legacy"))
	switch v {
	case "":
		return "normal", true
	case "auto":
		return "", true
	case "normal":
		if strings.HasSuffix(name, "-self") {
			return safe + v, true
		}
		return v, true
	case "stretch":
		return v, true
	case "flow-start":
		v = "flex-start"
	case "flow-end":
		v = "flex-end"
	case "self-start", "self-end":
		if !strings.HasSuffix(name, "-self") && !strings.HasSuffix(name, "-items") {
			v = strings.TrimPrefix(v, "self-")
		}
	case "anchor-center":
		v = "center"
	case "first baseline":
		v = "baseline"
	}
	if v == "baseline" && safe == "unsafe " {
		safe = ""
	}
	return safe + v, true
}

func (c *FlexStyle) setWrap(v string) bool {
	switch v {
	case "", "initial", "nowrap", "wrap", "wrap-reverse", "balance", "wrap balance", "balance wrap", "wrap-reverse balance", "balance wrap-reverse":
		c.FlexBalance = strings.Contains(v, "balance")
		c.WrapReverse = strings.Contains(v, "wrap-reverse")
		c.Wrap = c.FlexBalance || c.WrapReverse || v == "wrap"
		return true
	}
	return false
}

// SizeKeyword reads a size that isn't a length. Older names stand for the
// standard ones.
func SizeKeyword(v string, length func(string) (value.Length, bool)) (value.Length, bool) {
	name := strings.TrimPrefix(strings.TrimPrefix(v, "-webkit-"), "-moz-")
	var keyword value.SizeKeyword
	// Unwrap identity calculations without losing the sizing basis.
	for depth := 0; strings.HasPrefix(name, "calc-size("); depth++ {
		if depth >= 32 {
			return value.Length{}, false
		}
		args, rest, ok := syntax.FunctionArgs(name[len("calc-size"):])
		parts := syntax.SelectorList(args)
		if !ok || rest != "" || len(parts) != 2 {
			return value.Length{}, false
		}
		if parts[1] != "size" {
			l, ok := length("calc(" + parts[1] + ")")
			l.CalcSize = true
			return l, ok
		}
		name = parts[0]
	}
	if strings.HasPrefix(v, "calc-size(") {
		l, ok := SizeKeyword(name, length)
		if name == "auto" {
			l, ok = value.Length{Set: true, Auto: true}, true
		} else if !ok {
			l, ok = length(name)
		}
		l.CalcSize = true
		return l, ok
	}
	switch name {
	case "intrinsic":
		keyword = value.FitContent
	case "min-intrinsic":
		keyword = value.MinContent
	case "fill-available", "available", "stretch":
		keyword = value.Stretch
	case "min-content":
		keyword = value.MinContent
	case "max-content":
		keyword = value.MaxContent
	case "fit-content":
		keyword = value.FitContent
	default:
		name, arg, ok := strings.Cut(strings.TrimSuffix(v, ")"), "(")
		if !ok || name != "fit-content" && name != "stretch" {
			return value.Length{}, false
		}
		l, ok := length(strings.TrimSpace(arg))
		l.Keyword, l.Auto = value.FitContentFunc, true
		if name == "stretch" {
			l.Keyword = value.StretchFunc
		}
		return l, ok
	}
	return value.Length{Set: true, Auto: true, Keyword: keyword}, true
}
