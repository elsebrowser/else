package grammar

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

// A Rule matches a property or descriptor and writes its standard value.
// Rules can share subtrees, so modifiers copy the node they change.
type Rule struct {
	kind    grammarKind
	text    string
	written *string
	parts   []*Rule
	low, up int
	comma   bool // repeats are separated by commas
	short   bool // repeated sides are left out
	read    func(tokens []syntax.Token, i int) (int, string)
}

type matcher struct {
	tokens []syntax.Token
	steps  int
}

// Values that take longer to match are taken as written.
const maxGrammarSteps = 50_000

type next func(i int, out []string) bool

func (m *matcher) match(g *Rule, i int, out []string, then next) bool {
	if m.steps++; m.steps > maxGrammarSteps {
		return false
	}
	if g.written != nil {
		plain := *g
		plain.written = nil
		return m.match(&plain, i, nil, func(j int, _ []string) bool {
			if *g.written == "" {
				return then(j, out)
			}
			return then(j, add(out, *g.written))
		})
	}
	switch g.kind {
	case ruleKeyword:
		return i < len(m.tokens) && !m.tokens[i].Function && m.tokens[i].Folded == g.text && then(i+1, add(out, g.text))
	case ruleLiteral:
		return then(i, add(out, g.text))
	case ruleType:
		j, text := g.read(m.tokens, i)
		return j > i && then(j, add(out, text))
	case ruleFunction:
		if i >= len(m.tokens) || !m.tokens[i].Function || m.tokens[i].Folded != g.text {
			return false
		}
		inner := matcher{tokens: m.tokens[i].Args, steps: m.steps}
		text, ok := inner.whole(g.parts[0])
		m.steps = inner.steps
		name := g.text
		if ok && strings.HasSuffix(name, "-gradient") {
			text = gradientDefaults(text, m.tokens[i].Args)
		}
		if camel := transformNames[name]; camel != "" {
			name = camel
		}
		return ok && then(i+1, add(out, name+"("+text+")"))
	case ruleSequence:
		return m.sequence(g.parts, i, out, then)
	case ruleChoice:
		for _, p := range g.parts {
			if m.match(p, i, out, then) {
				return true
			}
		}
		return false
	case ruleAllOf, ruleAnyOf:
		return m.unordered(g, i, make([][]string, len(g.parts)), 0, func(j int, own []string) bool {
			return then(j, add(out, own...))
		})
	}
	return m.repeat(g, i, 0, nil, func(j int, own []string) bool {
		if half := len(own) / 2; g.short && g.up == 2 {
			if len(own)%2 == 0 && slices.Equal(own[:half], own[half:]) {
				own = own[:half]
			}
		} else if g.short {
			own = ShortSides(own)
		}
		return then(j, add(out, own...))
	})
}

// The functions that are written back with a capital letter.
var transformNames = map[string]string{
	"translatex": "translateX", "translatey": "translateY", "translatez": "translateZ",
	"rotatex": "rotateX", "rotatey": "rotateY", "rotatez": "rotateZ",
	"scalex": "scaleX", "scaley": "scaleY", "scalez": "scaleZ",
	"skewx": "skewX", "skewy": "skewY",
}

// add never shares its result with another branch of the match.
func add(out []string, more ...string) []string { return append(out[:len(out):len(out)], more...) }

func (m *matcher) sequence(parts []*Rule, i int, out []string, then next) bool {
	if len(parts) == 0 {
		return then(i, out)
	}
	return m.match(parts[0], i, out, func(j int, out []string) bool { return m.sequence(parts[1:], j, out, then) })
}

func (m *matcher) unordered(g *Rule, i int, slots [][]string, used uint, then next) bool {
	for n, p := range g.parts {
		if used&(1<<n) != 0 {
			continue
		}
		if m.match(p, i, nil, func(j int, own []string) bool {
			if j == i && g.kind == ruleAnyOf {
				return false
			}
			slots[n] = own
			return m.unordered(g, j, slots, used|1<<n, then)
		}) {
			return true
		}
		slots[n] = nil
	}
	if used == 0 || g.kind == ruleAllOf && used != 1<<len(g.parts)-1 {
		return false
	}
	var out []string
	for n, own := range slots {
		if used&(1<<n) != 0 {
			out = append(out, own...)
		}
	}
	return then(i, out)
}

func (m *matcher) repeat(g *Rule, i, count int, out []string, then next) bool {
	if count < g.up {
		at := i
		if g.comma && count > 0 {
			if i >= len(m.tokens) || m.tokens[i].Text != "," {
				return count >= g.low && then(i, out)
			}
			at++
		}
		if m.match(g.parts[0], at, nil, func(j int, own []string) bool {
			if j == at {
				return false
			}
			if g.comma {
				if len(own) == 0 {
					own = add(own, g.parts[0].fallback())
				}
				if count > 0 {
					own = append([]string{","}, own...)
				}
			}
			return m.repeat(g, j, count+1, add(out, own...), then)
		}) {
			return true
		}
	}
	return count >= g.low && then(i, out)
}

// whole matches every token, and joins what is to be written.
func (m *matcher) whole(g *Rule) (string, bool) {
	var text string
	ok := m.match(g, 0, nil, func(i int, out []string) bool {
		if i != len(m.tokens) {
			return false
		}
		text = Join(out)
		if text == "" && i > 0 {
			text = g.fallback()
		}
		return true
	})
	return text, ok
}

func Join(parts []string) string {
	var b strings.Builder
	for _, p := range parts {
		if p == "" || p == "," && b.Len() == 0 {
			continue
		}
		if p != "," && b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(p)
	}
	return b.String()
}

// fallback is what to write when every part of a value was left out.
func (g *Rule) fallback() string {
	if g.written != nil && *g.written == "" && g.kind == ruleKeyword {
		return g.text
	}
	for _, p := range g.parts {
		if text := p.fallback(); text != "" {
			return text
		}
	}
	return ""
}

// ShortSides drops the sides that repeat the opposite one.
func ShortSides(v []string) []string {
	if len(v) == 4 && v[3] == v[1] {
		v = v[:3]
	}
	if len(v) == 3 && v[2] == v[0] {
		v = v[:2]
	}
	if len(v) == 2 && v[1] == v[0] {
		v = v[:1]
	}
	return v
}

// Match reports the standard value, whether it matched and whether the
// matcher stayed within its work limit.
func (g *Rule) Match(tokens []syntax.Token) (string, bool, bool) {
	m := matcher{tokens: tokens}
	text, ok := m.whole(g)
	return text, ok, m.steps <= maxGrammarSteps
}

// Complete checks that every branch is initialized.
func (g *Rule) Complete() bool {
	seen := map[*Rule]bool{}
	var visit func(*Rule) bool
	visit = func(p *Rule) bool {
		if p == nil || p.kind == 0 || p.kind == ruleType && p.read == nil {
			return false
		}
		if seen[p] {
			return true
		}
		seen[p] = true
		for _, part := range p.parts {
			if !visit(part) {
				return false
			}
		}
		return true
	}
	return visit(g)
}

// The default interpolation space depends on the colour notation of the
// stops. A hint between stops has no colour of its own.
func gradientDefaults(text string, args []syntax.Token) string {
	head, tail, ok := strings.Cut(text, ", ")
	if !ok || !(strings.HasSuffix(head, "in srgb") || strings.HasSuffix(head, "in oklab")) {
		return text
	}
	space := "srgb"
	for _, arg := range args {
		if arg.Function && ModernStop(arg.Folded) {
			space = "oklab"
			break
		}
	}
	if before, found := strings.CutSuffix(head, "in "+space); found {
		if before == "" {
			return tail
		}
		return strings.TrimSpace(before) + ", " + tail
	}
	return text
}

func ModernStop(name string) bool {
	switch name {
	case "color", "color-mix", "lab", "lch", "oklab", "oklch", "light-dark":
		return true
	}
	return false
}

// TokenText joins tokens with the spacing used for property values.
func TokenText(t []syntax.Token) string {
	var parts []string
	for _, t := range t {
		parts = append(parts, t.Text)
	}
	return Join(parts)
}
