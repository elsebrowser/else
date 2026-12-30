// Package parser reads the supported stylesheet subset without DOM or network access.
package parser

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/syntax"
)

const (
	MaxBytes  = 4 << 20
	maxRules  = 12_288
	maxNested = 64 << 10 // bytes in a resolved selector list
	// nestedGrowth is how many times a sheet's own size all of its nested
	// selectors may come to. A sheet may write a long selector once and nest
	// thousands of rules in it, each of which holds a copy.
	nestedGrowth = 8
)

const byteOrderMark = "\ufeff"

type PositionTry struct {
	Declarations []Declaration
	Layer        int
}

// SheetState tracks layer order, property registrations and keyframes across author sheets.
type SheetState struct {
	// Ordinals count ordinary declaration blocks in this sheet, including
	// nested blocks. Exclusions never skip at-rules or alter rule budgets.
	ordinal        int
	excluded       []byte
	Registered     map[string]Registration // by @property name
	layers         []layerNode
	named          map[layerKey]int
	Frames         map[string]Frames
	framed         map[string]int // the layer that each of Frames is from
	PositionTries  map[string]PositionTry
	ViewTransition *Rule // winning @view-transition block, including empty rules
	// The numbers that @font-feature-values rules give to names.
	FeatureValues map[FeatureName]FeatureNumbers
	Height        int  // of the viewport, for media queries
	Dark          bool // preferred color scheme inherited by an embedded image
}

// atRule reports whether a statement starts with an at sign and a name.
func atRule(s string) bool {
	s, ok := strings.CutPrefix(s, "@")
	s = strings.TrimPrefix(s, "-")
	return ok && s != "" && (s[0] == '-' || s[0] == '\\' || syntax.NameStart(s[0]))
}

func counterStyle(selector string) bool {
	const name = "@counter-style"
	return len(selector) > len(name) && strings.EqualFold(selector[:len(name)], name) && strings.ContainsAny(selector[len(name):len(name)+1], " \t\r\n\f")
}

func fontPalette(selector string) bool {
	const name = "@font-palette-values"
	return len(selector) > len(name) && strings.EqualFold(selector[:len(name)], name) && strings.ContainsAny(selector[len(name):len(name)+1], " \t\r\n\f")
}

// uncommented drops the HTML comment marks that a sheet may have around rules.
func uncommented(s string) string {
	for {
		rest := strings.TrimPrefix(strings.TrimPrefix(s, "<!--"), "-->")
		if rest == s {
			return s
		}
		s = syntax.TrimSelector(rest)
	}
}

func (s *SheetState) height() int {
	if s == nil {
		return 0
	}
	return s.Height
}

type Rule struct {
	Block        int    // one-based ordinal, zero for a rule that cannot be excluded
	Layer        int    // see SheetState.LayerRanks
	Container    string // the queries around it, outermost first, with a null after each
	Line         int
	Selector     string
	Declarations []Declaration
	Scope        *Scope
	Starting     bool // from an @starting-style rule
}

func Parse(src string) []Rule { return ParseWidth(src, 0) }

func ParseWidth(src string, width int) []Rule {
	return ParseSheet(src, width, nil)
}

// Source keeps the namespace declarations available to both parser and selectors.
type Source struct {
	Text       string
	Namespaces map[string]string
}

func NewSource(src string) Source { return Source{src, Namespaces(src)} }

// ParseSheet retains conditional rules for the document cascade and
// records the ends of animations and cascade layer order.
func ParseSheet(src string, width int, state *SheetState) []Rule {
	return NewSource(src).parse(width, state)
}

type parser struct {
	width, room int
	state       *SheetState
	spaces      map[string]string
}

type nesting struct {
	depth, line int
	container   string
	layer       int
	parent      string
	scope       *Scope
}

func (src Source) parse(width int, state *SheetState) []Rule {
	if state != nil {
		state.ordinal = 0
	}
	p := parser{width: width, room: maxNested + nestedGrowth*len(src.Text), state: state, spaces: src.Namespaces}
	return p.rules(src.Text, nesting{line: 1})
}

// An unmatched closing brace is part of the next selector or statement.
// A nested block has a parent selector, and can hold declarations as well as rules.
// Each nested rule's selector holds its parent's, so room is the bytes of
// these that the sheet may still add.
func (p *parser) rules(src string, n nesting) []Rule {
	width, state := p.width, p.state
	depth, line, container, layer, parent, scope := n.depth, n.line, n.container, n.layer, n.parent, n.scope
	if depth >= syntax.MaxRuleDepth {
		return nil
	}
	if len(src) > MaxBytes {
		return nil
	}
	s := syntax.Scanner{Rest: strings.TrimPrefix(src, byteOrderMark)}
	var rules []Rule
	// Large sheets otherwise grow and copy thousands of rules repeatedly.
	// Only estimate at the top level, where nested rules count once.
	if depth == 0 && len(src) >= 4096 {
		if n := min(strings.Count(src, "{"), len(src)/32, maxRules); n > 0 {
			rules = make([]Rule, 0, n)
		}
	}
	broken := false
	var own []Declaration
	flush := func() {
		if len(own) > 0 && len(rules) < maxRules {
			rules = append(rules, Rule{0, layer, container, line, parent, own, scope, false})
			own = nil
		}
	}
	for s.Rest != "" && len(rules) < maxRules {
		start := s.Rest
		selector, sep := s.Take("{;")
		selector, sep = propertyPrelude(&s, start, selector, sep)
		if parent == "" {
			selector = uncommented(selector)
		}
		statement := sep == ';' && !broken && len(selector) > 7 && strings.EqualFold(selector[:7], "@layer ")
		if parent != "" && !statement {
			if text, ok := declaration(&s, start, selector, sep); ok {
				own = append(own, Declarations(text)...)
				line += strings.Count(start[:len(start)-len(s.Rest)], "\n")
				continue
			}
		}
		flush()
		prefix := start[:len(start)-len(s.Rest)]
		selectorLine := line
		for rest := prefix; len(rest) > 0; {
			trimmed := strings.TrimLeft(rest, " \r\n\t\f")
			selectorLine += strings.Count(rest[:len(rest)-len(trimmed)], "\n")
			if !strings.HasPrefix(trimmed, "/*") {
				break
			}
			comment, tail, _ := strings.Cut(trimmed, "*/")
			selectorLine += strings.Count(comment, "\n")
			rest = tail
		}
		line += strings.Count(prefix, "\n")
		if statement {
			for _, name := range syntax.SelectorList(selector[7:]) {
				state.layer(layer, name)
			}
		}
		if sep == ';' && !broken && state != nil && (parent == "" || parent == scopeRoot) && strings.HasPrefix(selector, "@property ") {
			if name, ds, ok := PropertyStatement(selector[len("@property "):]); ok {
				state.register(name, layer, ds)
			}
		}
		if sep != '{' {
			// Only an at-rule ends with a semicolon. Elsewhere it belongs to
			// the next selector, which makes that whole rule invalid.
			broken = sep == ';' && (broken || !atRule(selector))
			continue
		}
		raw := s.Rest
		body, end := s.Take("}")
		raw = raw[:len(raw)-len(s.Rest)]
		if broken || parent == "" && customLike(selector) {
			broken = false
			line += strings.Count(raw, "\n")
			continue
		}
		if end == '}' {
			raw = raw[:len(raw)-1]
		}
		bodyLine := line
		line += strings.Count(raw, "\n")
		active := width > 0 && len(selector) >= 6 && strings.EqualFold(selector[:6], "@media") && media.MatchScheme(selector[6:], width, state.height(), state != nil && state.Dark)
		if len(selector) > 9 && strings.EqualFold(selector[:9], "@supports") && strings.ContainsAny(selector[9:10], " (\t\r\n\f") {
			active, _ = supports(selector[9:], 0, p.spaces)
		}
		starting := strings.EqualFold(selector, "@starting-style")
		active = active || starting
		priority := layer
		if strings.EqualFold(selector, "@layer") || len(selector) > 6 && strings.EqualFold(selector[:6], "@layer") && strings.ContainsAny(selector[6:7], " \t\r\n\f") {
			active = true
			priority = state.layer(layer, strings.TrimSpace(selector[6:]))
		}
		if state != nil && parent == "" && container == "" && strings.EqualFold(selector, "@view-transition") {
			if old := state.ViewTransition; old == nil || state.CompareLayers(layer, old.Layer) >= 0 {
				state.ViewTransition = &Rule{Layer: layer, Declarations: Declarations(raw)}
			}
			continue
		}
		query := container
		if state != nil && (parent == "" || parent == scopeRoot) && strings.HasPrefix(selector, "@property ") {
			state.register(strings.TrimSpace(selector[len("@property "):]), layer, PropertyDescriptors(body))
			continue
		}
		if state != nil && strings.HasPrefix(selector, scriptedRule) {
			state.registerScripted(strings.TrimSpace(selector[len(scriptedRule):]))
			continue
		}
		if len(selector) > 20 && strings.EqualFold(selector[:20], "@font-feature-values") && strings.ContainsAny(selector[20:21], " \t\r\n\f\"'") {
			if state != nil && container == "" && parent == "" {
				state.featureValues(selector[20:], raw, layer)
			}
			continue
		}
		if state != nil && parent == "" && len(selector) > 13 && strings.EqualFold(selector[:13], "@position-try") && strings.ContainsAny(selector[13:14], " \t\r\n\f") {
			name, rest := syntax.Identifier(strings.TrimSpace(selector[13:]))
			if rest == "" && strings.HasPrefix(name, "--") && len(name) > 2 {
				if state.PositionTries == nil {
					state.PositionTries = make(map[string]PositionTry)
				}
				if old, found := state.PositionTries[name]; !found || state.CompareLayers(layer, old.Layer) >= 0 {
					state.PositionTries[name] = PositionTry{Declarations(raw), layer}
				}
			}
			continue
		}
		if name, ok := keyframes(selector); ok && state != nil {
			if state.Frames == nil {
				state.Frames = map[string]Frames{}
			}
			if _, known := state.Frames[name]; !known || state.CompareLayers(layer, state.framed[name]) >= 0 {
				state.Frames[name] = readFrames(raw)
				if state.framed == nil {
					state.framed = map[string]int{}
				}
				state.framed[name] = layer
			}
			continue
		}
		if state != nil && len(selector) > 10 && strings.EqualFold(selector[:10], "@container") && strings.ContainsAny(selector[10:11], " (\t\r\n\f") {
			query = container + strings.TrimSpace(selector[10:]) + "\x00"
			active = len(query) < 4096
		}
		if start, end, ok := ScopePrelude(selector); ok {
			nested := p.rules(raw, nesting{depth + 1, bodyLine, container, layer, scopeRoot, newScope(start, end, parent, scope)})
			rules = append(rules, nested[:min(len(nested), maxRules-len(rules))]...)
			continue
		}
		if active {
			nested := p.rules(raw, nesting{depth + 1, bodyLine, query, priority, parent, scope})
			for i := range nested {
				nested[i].Starting = nested[i].Starting || starting
			}
			rules = append(rules, nested[:min(len(nested), maxRules-len(rules))]...)
			continue
		}
		if selector == "" || strings.HasPrefix(selector, "@") && (parent != "" || !strings.EqualFold(selector, "@font-face") && !counterStyle(selector) && !fontPalette(selector)) {
			continue
		}
		if parent != "" {
			// With no room for the parent, skip the work of copying it.
			if len(parent) > p.room {
				continue
			}
			if selector = nest(parent, selector); selector == "" || len(selector) > p.room {
				continue
			}
			p.room -= len(selector)
		}
		if strings.Contains(body, "{") {
			nested := p.rules(raw, nesting{depth + 1, selectorLine, container, layer, selector, scope})
			rules = append(rules, nested[:min(len(nested), maxRules-len(rules))]...)
			continue
		}
		block := 0
		if state != nil && scope == nil && !strings.HasPrefix(selector, "@") {
			i := state.ordinal
			state.ordinal++
			block = i + 1
			if i/8 < len(state.excluded) && state.excluded[i/8]&(1<<(i%8)) != 0 {
				rules = append(rules, Rule{}) // still counts against maxRules
				continue
			}
		}
		if decl := Declarations(body); len(decl) > 0 {
			rules = append(rules, Rule{block, layer, container, selectorLine, selector, decl, scope, false})
		}
	}
	flush()
	if len(rules) == 0 {
		return nil
	}
	return rules
}

// nest resolves a nested selector list against its parent. A selector without
// an ampersand matches descendants of the parent.
func nest(parent, src string) string {
	// Neither form can stand for a pseudo-element, so leave those in :is().
	single := len(syntax.SelectorList(parent)) == 1 && !strings.Contains(parent, "::") &&
		!strings.HasSuffix(parent, ":before") && !strings.HasSuffix(parent, ":after")
	list := syntax.SelectorList(src)
	size := 0
	for i, part := range list {
		var out strings.Builder
		found := 0
		start := 0
		var quote byte
		for j := 0; j < len(part); j++ {
			switch c := part[j]; {
			case c == '\\':
				j++
			case quote != 0:
				if c == quote {
					quote = 0
				}
			case c == '"' || c == '\'':
				quote = c
			case c == '&':
				out.WriteString(part[start:j])
				start = j + 1
				found++
				// Avoid :is() where the parent can be written in place. This
				// lets the cascade index the selector by its class or ID.
				if single && j == 0 {
					out.WriteString(parent)
				} else {
					out.WriteString(":is(" + parent + ")")
				}
				if out.Len() > maxNested {
					return ""
				}
			}
		}
		out.WriteString(part[start:])
		// One in an @scope rule can name the root to match it.
		implied := parent != scopeRoot || !strings.Contains(strings.ToLower(part), ":scope") || strings.IndexByte(">+~", part[0]) >= 0
		if list[i] = out.String(); found == 0 && part != "" && implied {
			if single {
				list[i] = parent + " " + part
			} else {
				list[i] = ":is(" + parent + ") " + part
			}
		}
		if size += len(list[i]); size > maxNested {
			return ""
		}
	}
	return strings.Join(list, ",")
}

// Namespaces returns the URLs of leading @namespace statements by prefix.
// The default namespace has an empty prefix.
func Namespaces(src string) map[string]string {
	s := syntax.Scanner{Rest: strings.TrimPrefix(src, byteOrderMark)}
	var spaces map[string]string
	for len(spaces) < syntax.MaxListItems {
		statement, sep := s.Take("{;}")
		if sep != ';' {
			break
		}
		name, value, _ := strings.Cut(statement, " ")
		switch strings.ToLower(name) {
		case "@charset", "@import", "@layer":
			continue
		case "@namespace":
		default:
			return spaces
		}
		value = strings.TrimSpace(value)
		prefix := ""
		if i := strings.IndexAny(value, " \t\r\n\f\"'("); i > 0 && value[i] != '(' {
			prefix, value = value[:i], strings.TrimSpace(value[i:])
		}
		if url, ok := address(value); ok {
			if spaces == nil {
				spaces = map[string]string{}
			}
			spaces[prefix] = url
		}
	}
	return spaces
}
