package value

import (
	"math"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

const maxMathDepth = 128

type mathParser struct {
	s        string
	depth    int
	nodes    int
	integers bool // only accept integer number tokens
	anchor   func(string) (string, bool)
	names    func(name string) *Math // channels of a relative colour, or nil
}

// IntegerMath reports whether a calculation uses integer operands.
// A decimal or exponent denotes a number even when its value is integral.
func IntegerMath(s string) bool {
	p := mathParser{s: s, nodes: 2048, integers: true}
	_, ok := p.primary()
	p.space()
	return ok && p.s == ""
}

// ParseMath reads one math function and reports the kind of its result.
// Percentages count as lengths when asLength is set.
func ParseMath(s string, asLength bool) (*Math, int, bool) {
	return parseMath(s, asLength, nil)
}

func parseMath(s string, asLength bool, names func(string) *Math) (*Math, int, bool) {
	p := mathParser{s: s, nodes: 2048, names: names}
	if asLength {
		return p.parse(KindLength)
	}
	return p.parse(KindPercent)
}

// AnglePercentage reads a conic stop calculation. Its percentages
// are fractions of one turn, but stay separate in specified values.
func AnglePercentage(s string, specified bool) (string, bool) {
	p := mathParser{s: s, nodes: 2048}
	m, kind, ok := p.parse(KindAngle)
	if !ok || kind != KindAngle {
		return "", false
	}
	m = m.Simplify(nil)
	if specified {
		return m.Text(), true
	}
	return FormatNumber(m.evaluate(360)) + "deg", true
}

// AnchorMath preserves layout-dependent lengths while simplifying surrounding
// arithmetic. The property's grammar validates each embedded function.
func AnchorMath(text string, anchor func(string) (string, bool)) (string, bool) {
	p := mathParser{s: text, nodes: 2048, anchor: anchor}
	m, kind, ok := p.parse(KindLength)
	if !ok || kind != KindLength {
		return "", false
	}
	return m.Simplify(nil).Text(), true
}

func (p *mathParser) parse(percentKind int) (*Math, int, bool) {
	s := p.s
	m, ok := p.primary()
	if p.space(); !ok || p.s != "" || m.op == "" && !strings.Contains(s, "(") {
		return nil, 0, false
	}
	t, ok := m.typed(percentKind)
	if !ok {
		return nil, 0, false
	}
	// A bare percentage keeps its own kind where a length would also do.
	kind, ok := t.kind()
	return m, kind, ok
}

func (p *mathParser) space() bool {
	found := false
	for p.s != "" {
		if mathSpace(p.s[0]) {
			p.s, found = p.s[1:], true
		} else if strings.HasPrefix(p.s, "/*") {
			_, p.s, _ = strings.Cut(p.s[2:], "*/")
		} else {
			break
		}
	}
	return found
}

func (p *mathParser) sum() (*Math, bool) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxMathDepth {
		return nil, false
	}
	first, ok := p.product()
	if !ok {
		return nil, false
	}
	args := []*Math{first}
	for {
		before := p.space()
		if p.s == "" || p.s[0] != '+' && p.s[0] != '-' {
			break
		}
		minus := p.s[0] == '-'
		p.s = p.s[1:]
		if !p.space() || !before {
			return nil, false
		}
		next, ok := p.product()
		if !ok {
			return nil, false
		}
		if minus {
			next = &Math{op: "neg", args: []*Math{next}}
		}
		args = append(args, next)
	}
	if len(args) == 1 {
		return first, true
	}
	return &Math{op: "+", args: args}, true
}

func (p *mathParser) product() (*Math, bool) {
	first, ok := p.primary()
	if !ok {
		return nil, false
	}
	args := []*Math{first}
	for {
		rest := *p
		p.space()
		if p.s == "" || p.s[0] != '*' && p.s[0] != '/' {
			*p = rest
			break
		}
		divide := p.s[0] == '/'
		p.s = p.s[1:]
		next, ok := p.primary()
		if !ok {
			return nil, false
		}
		if divide {
			next = &Math{op: "inv", args: []*Math{next}}
		}
		args = append(args, next)
	}
	if len(args) == 1 {
		return first, true
	}
	return &Math{op: "*", args: args}, true
}

// scanNumber gives the length of the number that s starts with.
func scanNumber(s string) int {
	i, digits := 0, 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	for ; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
		digits++
	}
	if i+1 < len(s) && s[i] == '.' && s[i+1] >= '0' && s[i+1] <= '9' {
		for i++; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
			digits++
		}
	}
	if digits == 0 {
		return 0
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		if j < len(s) && s[j] >= '0' && s[j] <= '9' {
			for i = j; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
			}
		}
	}
	return i
}

func scanName(s string) int {
	i := 0
	for i < len(s) && (s[i] == '-' || s[i] == '_' || s[i] >= 0x80 || s[i] >= '0' && s[i] <= '9' || s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z') {
		i++
	}
	return i
}

func (p *mathParser) primary() (*Math, bool) {
	p.nodes--
	if p.space(); p.s == "" || p.nodes < 0 {
		return nil, false
	}
	if p.s[0] == '(' {
		p.s = p.s[1:]
		m, ok := p.sum()
		return m, ok && p.close()
	}
	if n := scanNumber(p.s); n > 0 {
		if p.integers && strings.ContainsAny(p.s[:n], ".eE") {
			return nil, false
		}
		value, err := strconv.ParseFloat(p.s[:n], 64)
		if err != nil && !math.IsInf(value, 0) {
			return nil, false
		}
		p.s = p.s[n:]
		size := scanName(p.s)
		if strings.HasPrefix(p.s, "%") {
			size = 1
		}
		unit := syntax.ASCIILower(p.s[:size])
		p.s = p.s[size:]
		if _, known := mathUnits[unit]; !known && unit != "" {
			return nil, false
		}
		return &Math{value: value, unit: unit}, true
	}
	size := scanName(p.s)
	name := syntax.ASCIILower(p.s[:size])
	p.s = p.s[size:]
	if !strings.HasPrefix(p.s, "(") {
		switch name {
		case "e":
			return &Math{value: math.E}, true
		case "pi":
			return &Math{value: math.Pi}, true
		case "infinity":
			return &Math{value: math.Inf(1)}, true
		case "-infinity":
			return &Math{value: math.Inf(-1)}, true
		case "nan":
			return &Math{value: math.NaN()}, true
		}
		if p.names != nil {
			m := p.names(name)
			return m, m != nil
		}
		return nil, false
	}
	if p.anchor != nil && (name == "anchor" || name == "anchor-size") {
		body, rest, ok := syntax.FunctionArgs(p.s)
		if !ok {
			return nil, false
		}
		text, valid := p.anchor(name + "(" + body + ")")
		p.s = rest
		return &Math{op: "anchor", mode: text}, valid
	}
	least, most, known := mathArity(name)
	if !known {
		return nil, false
	}
	p.s = p.s[1:]
	if name == "env" {
		body, rest, _ := strings.Cut(p.s, ")")
		p.s = rest
		// A rectangular viewport has no unsafe edges.
		switch strings.TrimSpace(body) {
		case "safe-area-inset-left", "safe-area-inset-right", "safe-area-inset-top", "safe-area-inset-bottom":
			return &Math{unit: "px"}, true
		}
		return nil, false
	}
	m := &Math{op: name}
	if most == 0 {
		return m, p.close()
	}
	if name == "progress" {
		p.space()
		if size := scanName(p.s); syntax.ASCIILower(p.s[:size]) == "no-clamp" {
			m.mode, p.s = "no-clamp", p.s[size:]
		}
	}
	if name == "round" {
		p.space()
		size := scanName(p.s)
		switch mode := syntax.ASCIILower(p.s[:size]); mode {
		case "nearest", "up", "down", "to-zero":
			m.mode, p.s = mode, p.s[size:]
			if p.space(); !strings.HasPrefix(p.s, ",") {
				return nil, false
			}
			p.s = p.s[1:]
		}
	}
	for {
		p.space()
		if size := scanName(p.s); name == "clamp" && len(m.args) != 1 && syntax.ASCIILower(p.s[:size]) == "none" {
			p.s = p.s[size:]
			m.args = append(m.args, &Math{op: "none"})
		} else {
			arg, ok := p.sum()
			if !ok {
				return nil, false
			}
			m.args = append(m.args, arg)
		}
		if p.space(); !strings.HasPrefix(p.s, ",") {
			break
		}
		p.s = p.s[1:]
	}
	if len(m.args) < least || len(m.args) > most || !p.close() {
		return nil, false
	}
	if name == "calc" {
		return m.args[0], true
	}
	return m, true
}

// The end of a style sheet closes any functions left open.
func (p *mathParser) close() bool {
	if p.space(); p.s == "" {
		return true
	}
	if p.s[0] != ')' {
		return false
	}
	p.s = p.s[1:]
	return true
}

// IsMathFunction reports whether the lower-case name starts a calculation.
func IsMathFunction(name string) bool {
	_, _, ok := mathArity(name)
	return ok
}

// mathArity gives how many arguments a math function takes.
func mathArity(name string) (least, most int, known bool) {
	switch name {
	case "calc", "sin", "cos", "tan", "asin", "acos", "atan", "sqrt", "exp", "abs", "sign", "env":
		return 1, 1, true
	case "min", "max", "hypot":
		return 1, 1024, true
	case "round", "log":
		return 1, 2, true
	case "mod", "rem", "atan2", "pow":
		return 2, 2, true
	case "clamp", "progress":
		return 3, 3, true
	case "sibling-index", "sibling-count":
		return 0, 0, true
	}
	return 0, 0, false
}
