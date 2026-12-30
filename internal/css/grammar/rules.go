package grammar

type grammarKind uint8

const (
	ruleKeyword grammarKind = iota + 1
	ruleLiteral
	ruleType
	ruleFunction
	ruleSequence
	ruleChoice
	ruleAllOf
	ruleAnyOf
	ruleRepeat
)

func Keyword(text string) *Rule {
	return &Rule{kind: ruleKeyword, text: text}
}

func Choice(parts ...*Rule) *Rule {
	return &Rule{kind: ruleChoice, parts: parts}
}

func Keywords(words ...string) *Rule {
	parts := make([]*Rule, len(words))
	for i, word := range words {
		parts[i] = Keyword(word)
	}
	return Choice(parts...)
}

func Sequence(parts ...*Rule) *Rule {
	return &Rule{kind: ruleSequence, parts: parts}
}

// AnyOf accepts one or more parts, in any order.
func AnyOf(parts ...*Rule) *Rule {
	return &Rule{kind: ruleAnyOf, parts: parts}
}

// AllOf requires every part, in any order.
func AllOf(parts ...*Rule) *Rule {
	return &Rule{kind: ruleAllOf, parts: parts}
}

func Repeated(part *Rule, low, high int) *Rule {
	return &Rule{kind: ruleRepeat, parts: []*Rule{part}, low: low, up: high}
}

func Optional(part *Rule) *Rule   { return Repeated(part, 0, 1) }
func OneOrMore(part *Rule) *Rule  { return Repeated(part, 1, 1<<30) }
func ZeroOrMore(part *Rule) *Rule { return Repeated(part, 0, 1<<30) }

func CommaList(part *Rule) *Rule {
	g := OneOrMore(part)
	g.comma = true
	return g
}

// ShortList omits repeated values when writing pairs or four sides.
func ShortList(part *Rule, max int) *Rule {
	return ShortRange(part, 1, max)
}

func ShortRange(part *Rule, low, high int) *Rule {
	g := Repeated(part, low, high)
	g.short = true
	return g
}

func Omit(part *Rule) *Rule { return WriteAs(part, "") }

// WriteAs leaves the shared rule intact for other uses.
func WriteAs(part *Rule, text string) *Rule {
	g := *part
	g.written = &text
	return &g
}

func Literal(text string) *Rule { return &Rule{kind: ruleLiteral, text: text} }

func Function(name string, args *Rule, rest ...*Rule) *Rule {
	if len(rest) > 0 {
		args = Sequence(append([]*Rule{args}, rest...)...)
	}
	return &Rule{kind: ruleFunction, text: name, parts: []*Rule{args}}
}
