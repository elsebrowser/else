package selector

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	dom "github.com/elsebrowser/else/internal/dom/state"
)

type selectorParser struct {
	remaining  int
	namespaces map[string]string // from prefix to URL
	strict     bool              // no list is forgiving, as for @supports
	depth      int               // inside a functional pseudo-class
	simple     bool              // only a compound will do, however deep
	partOnly   bool              // only what may follow ::part() will do
	inHas      bool              // inside :has(), which cannot nest, when serializing
}

// Supports parses selector() in @supports with strict list validation.
func Supports(s string, namespaces map[string]string) bool {
	p := selectorParser{remaining: maxComponents, strict: true, namespaces: namespaces}
	_, ok := p.parts(s, false, false, nil)
	return ok
}

// argument parses a selector inside a pseudo-class or pseudo-element.
func (p *selectorParser) argument(s string, inHas, inMatches bool) (selector, bool) {
	p.depth++
	sel, ok := p.parts(s, inHas, inMatches, nil)
	p.depth--
	return sel, ok
}

// compound parses an argument that allows no combinators.
func (p *selectorParser) compound(s string, inHas bool) (selector, bool) {
	simple := p.simple
	p.simple = true
	sel, ok := p.argument(s, inHas, false)
	p.simple = simple
	return sel, ok && len(sel.parts) == 1
}

// pseudoElements have no box of their own here, or one that the cascade
// makes. Neither can match an element.
var pseudoElements = map[string]bool{"before": true, "after": true, "first-line": true, "first-letter": true, "selection": true,
	"view-transition": true, "marker": true, "column": true, "checkmark": true, "picker-icon": true, "scroll-marker": true, "scroll-marker-group": true, "placeholder": true, "file-selector-button": true, "backdrop": true, "target-text": true, "search-text": true,
	"spelling-error": true, "grammar-error": true, "cue": true, "details-content": true}

func webkitPseudo(name string) bool {
	return strings.HasPrefix(name, "-webkit-") && len(name) > len("-webkit-")
}

// follows reports whether a pseudo-class can come after a pseudo-element.
func follows(element, name string) bool {
	if transitionFunction(element) {
		return name == "only-child"
	}
	switch element {
	case "view-transition", "selection", "target-text", "spelling-error", "grammar-error", "highlight":
		return false
	case "search-text":
		return name == "current"
	case "details-content":
		if name == "lang" || name == "dir" {
			return true
		}
	}
	switch name {
	case "is", "where":
		return element == "part" || element == "slotted"
	case "hover", "active", "focus", "focus-visible", "focus-within":
		return element != "slotted"
	case "root", "scope", "empty", "has", "host", "host-context", "has-slotted":
		return false
	}
	return element == "part" && !strings.Contains(name, "-child") && !strings.Contains(name, "-of-type")
}

func (p *selectorParser) namespace(prefix string) (*string, bool) {
	address, ok := p.namespaces[prefix]
	if !ok {
		return nil, false
	}
	name := dom.NamespaceName(address)
	return &name, true
}

// prefix consumes an explicit namespace such as svg| or *|.
func (p *selectorParser) prefix(s string) (space *string, rest string, explicit, ok bool) {
	if tail, any := strings.CutPrefix(s, "*|"); any && !strings.HasPrefix(tail, "=") {
		return nil, tail, true, true
	}
	name, tail := syntax.Identifier(s)
	if !strings.HasPrefix(tail, "|") || strings.HasPrefix(tail, "|=") {
		return nil, s, false, true
	}
	if name == "" {
		none := unknownNamespace
		return &none, tail[1:], true, true
	}
	space, ok = p.namespace(name)
	return space, tail[1:], true, ok
}

func (p *selectorParser) attribute(s string) (attribute, string, bool) {
	var a attribute
	space, s, explicit, ok := p.prefix(strings.TrimSpace(s))
	if !ok {
		return attribute{}, "", false
	}
	// An attribute without a prefix, or with an empty one, has no namespace.
	if a.namespace = space; !explicit || space != nil && *space == unknownNamespace {
		a.namespace = new(string)
	}
	a.name, s = syntax.Identifier(s)
	if a.name == "" {
		return attribute{}, "", false
	}
	a.name, a.written = syntax.ASCIILower(a.name), a.name
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "=") {
		a.operator = "="
	} else if len(s) >= 2 && s[1] == '=' && strings.ContainsAny(s[:1], "~|^$*") {
		a.operator = s[:2]
	}
	if a.operator != "" {
		s = strings.TrimSpace(s[len(a.operator):])
		if len(s) > 0 && (s[0] == '"' || s[0] == '\'') {
			var ok bool
			a.value, s, ok = syntax.Quoted(s)
			if !ok {
				return attribute{}, "", false
			}
		} else {
			a.value, s = syntax.Identifier(s)
			if a.value == "" {
				return attribute{}, "", false
			}
		}
		s = strings.TrimSpace(s)
		if flag, rest := syntax.Identifier(s); flag != "" {
			a.fold, a.strict = syntax.ASCIILower(flag) == "i", syntax.ASCIILower(flag) == "s"
			if !a.fold && !a.strict {
				return attribute{}, "", false
			}
			s = rest
		}
	}
	rest, ok := strings.CutPrefix(strings.TrimSpace(s), "]")
	return a, rest, ok
}

// Supported selectors have at most this many components, so each specificity
// category fits into one byte without carrying into the next.
const maxComponents = 128

func parseSelector(s string, namespaces map[string]string) (selector, bool) {
	return selectorBuffer{}.parse(s, namespaces)
}

// A selectorBuffer reuses the top-level compounds while filtering a sheet.
// Its zero value produces independent selectors, as needed for shared rules.
type selectorBuffer struct {
	parts []compound
}

func newSelectorBuffer() selectorBuffer {
	return selectorBuffer{parts: make([]compound, 8)}
}

// Retain detaches a selector before the next parse. Longer selectors already
// grew their own slice, and nested arguments always use independent storage.
func (b selectorBuffer) retain(s selector) selector {
	if len(s.parts) > 0 && len(b.parts) > 0 && &s.parts[0] == &b.parts[0] {
		s.parts = slices.Clone(s.parts)
	}
	return s
}

func (b selectorBuffer) parse(s string, namespaces map[string]string) (selector, bool) {
	s = strings.ReplaceAll(s, "\x00", "\ufffd")
	p := selectorParser{remaining: maxComponents, namespaces: namespaces}
	return p.parts(s, false, false, b.parts[:0])
}

// The default namespace also covers a compound without a type, except for the
// subject of a selector within :is(), :where() or :not().
func (p *selectorParser) parts(s string, inHas, inMatches bool, scratch []compound) (selector, bool) {
	sel := selector{parts: scratch}
	var relation byte
	implied := false
	element := "" // the pseudo-element that the compound has reached
	if p.partOnly {
		element = "part"
	}

	s = syntax.TrimSelector(s)
	for s != "" {
		part := compound{relation: relation}
		start := s
		space, rest, explicit, ok := p.prefix(s)
		if !ok || rest == "" {
			return selector{}, false
		}
		s = rest
		if part.namespace = space; !explicit {
			part.namespace, _ = p.namespace("")
		}
		implied = false
		if s[0] == '*' {
			part.universal = true
			s = s[1:]
		} else {
			part.tag, s = syntax.Identifier(s)
			if part.tag != "" {
				sel.specificity++
			} else if explicit {
				return selector{}, false
			} else {
				implied = true
			}
		}
		if p.partOnly && (!implied || len(sel.parts) > 0) || p.simple && len(sel.parts) > 0 {
			return selector{}, false
		}
		p.remaining--
		for s != "" && (s[0] == '#' || s[0] == '.' || s[0] == '[' || s[0] == ':' || s[0] == '&') {
			if p.remaining <= 0 {
				return selector{}, false
			}
			// An ampersand outside a nested rule is a scope with no specificity.
			if s[0] == '&' {
				part.scoped = true
				p.remaining--
				s = s[1:]
				continue
			}
			if element != "" && s[0] != ':' {
				return selector{}, false
			}
			if s[0] == ':' {
				name, rest := syntax.Identifier(strings.TrimPrefix(s[1:], ":"))
				name = syntax.ASCIILower(name)
				legacy := name == "before" || name == "after" || name == "first-line" || name == "first-letter"
				if strings.HasPrefix(s, "::") || legacy {
					allowed := element == "" || element == "part" && name != "part" && name != "slotted" || element == "details-content" && legacy ||
						(element == "before" || element == "after") && name == "marker"
					if element == "slotted" {
						switch name {
						case "before", "after", "details-content", "file-selector-button", "placeholder", "marker", "picker", "picker-icon", "scroll-marker-group", "scroll-marker", "scroll-button":
							allowed = true
						}
					}
					// A sheet may style the markers and buttons of a scroller, but
					// none show, so a page that asks is told to make its own.
					if p.depth > 0 || !allowed || p.strict && strings.HasPrefix(name, "scroll-") {
						return selector{}, false
					}
					switch {
					case name == "part" || name == "slotted":
						args, tail, ok := syntax.FunctionArgs(rest)
						if !ok {
							return selector{}, false
						}
						next := compound{relation: name[0]}
						if name == "part" {
							for args = syntax.TrimSelector(args); args != ""; args = syntax.TrimSelector(args) {
								var ident string
								if ident, args = syntax.Identifier(args); ident == "" {
									return selector{}, false
								}
								next.names = append(next.names, ident)
							}
							if next.names == nil {
								return selector{}, false
							}
						} else {
							opt, ok := p.compound(args, inHas)
							if !ok {
								return selector{}, false
							}
							next = opt.parts[0]
							next.relation = 's'
							sel.specificity += opt.specificity
						}
						sel.parts = append(sel.parts, part)
						part, rest = next, tail
						implied = false
					case pseudoElements[name] || !p.strict && webkitPseudo(name):
						part.inactive = true
					case name == "scroll-button":
						arg, tail, ok := syntax.FunctionArgs(rest)
						if !ok {
							return selector{}, false
						}
						switch strings.TrimSpace(arg) {
						case "up", "down", "left", "right", "block-start", "block-end", "inline-start", "inline-end", "*":
						default:
							return selector{}, false
						}
						part.inactive, rest = true, tail
					case name == "picker":
						arg, tail, ok := syntax.FunctionArgs(rest)
						if !ok || !strings.EqualFold(strings.TrimSpace(arg), "select") {
							return selector{}, false
						}
						part.inactive, rest = true, tail
					case transitionFunction(name):
						args, tail, ok := syntax.FunctionArgs(rest)
						if _, _, valid := transitionArgument(args); !ok || !valid {
							return selector{}, false
						}
						part.inactive, rest = true, tail
					case name == "highlight":
						args, tail, ok := syntax.FunctionArgs(rest)
						if _, valid := HighlightName("::highlight(" + args + ")"); !ok || !valid {
							return selector{}, false
						}
						part.inactive, rest = true, tail
					default:
						return selector{}, false
					}
					element = name
					sel.specificity++
					p.remaining--
					s = rest
					continue
				}
				if element != "" && !follows(element, name) {
					return selector{}, false
				}
				switch name {
				case "scope":
					part.scoped = true
				case "root":
					part.root = true
				case "first-child", "last-child", "first-of-type", "last-of-type", "only-child", "only-of-type", "nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type":
					test := positionTest{step: 0, base: 1, reverse: strings.Contains(name, "last"), ofType: strings.HasSuffix(name, "of-type")}
					if strings.HasPrefix(name, "nth-") {
						args, tail, ok := syntax.FunctionArgs(rest)
						formula, list, filtered := nthList(args)
						if !ok || !test.parse(formula) {
							return selector{}, false
						}
						if filtered {
							if test.ofType {
								return selector{}, false
							}
							strongest := 0
							for _, q := range syntax.SelectorList(list) {
								opt, ok := p.argument(q, inHas, false)
								if !ok {
									return selector{}, false
								}
								test.of = append(test.of, opt)
								strongest = max(strongest, opt.specificity)
							}
							sel.specificity += strongest
						}
						rest = tail
					}
					part.positions = append(part.positions, test)
					if strings.HasPrefix(name, "only-") {
						test.reverse = true
						part.positions = append(part.positions, test)
					}
				case "has-slotted":
					if !strings.HasPrefix(rest, "(") {
						part.states = append(part.states, name)
						break
					}
					args, tail, ok := syntax.FunctionArgs(rest)
					if !ok {
						return selector{}, false
					}
					fn := selectorFunction{name: name}
					for _, q := range syntax.SelectorList(args) {
						opt, ok := p.argument(q, inHas, false)
						if !ok || slices.ContainsFunc(opt.parts[1:], func(c compound) bool { return c.relation != '+' && c.relation != '~' }) {
							return selector{}, false
						}
						fn.options = append(fn.options, opt)
					}
					part.functions = append(part.functions, fn)
					rest = tail
				case "active-view-transition-type":
					args, tail, ok := syntax.FunctionArgs(rest)
					if !ok {
						return selector{}, false
					}
					names := syntax.SelectorList(args)
					for i, arg := range names {
						name, extra := syntax.Identifier(syntax.TrimSelector(arg))
						if name == "" || extra != "" {
							return selector{}, false
						}
						names[i] = name
					}
					part.states = append(part.states, "active-view-transition-type:"+strings.Join(names, "\x00"))
					rest = tail
				case "state":
					args, tail, ok := syntax.FunctionArgs(rest)
					state, extra := syntax.Identifier(syntax.TrimSelector(args))
					if !ok || state == "" || extra != "" {
						return selector{}, false
					}
					part.states = append(part.states, "state-"+state)
					rest = tail
				case "has", "is", "where", "not":
					if element == "slotted" && p.strict {
						return selector{}, false
					}
					partOnly := p.partOnly
					p.partOnly = element == "part"
					fn, tail, specificity, ok := p.function(name, rest, inHas)
					p.partOnly = partOnly
					if !ok {
						return selector{}, false
					}
					sel.specificity += specificity
					// A forgiving list with no supported alternatives cannot match.
					if (name == "is" || name == "where") && len(fn.options) == 0 {
						part.inactive = true
					}
					if element == "slotted" {
						fn.options = nil
					}
					part.functions = append(part.functions, fn)
					p.remaining--
					s = tail
					continue
				case "empty", "enabled", "disabled", "optional", "required", "open":
					part.states = append(part.states, name)
				case "checked":
					part.checked = true
				case "lang":
					ranges, tail, ok := languageRanges(rest)
					if !ok {
						return selector{}, false
					}
					part.languages = append(part.languages, ranges)
					rest = tail
				case "dir":
					args, tail, ok := syntax.FunctionArgs(rest)
					dir, extra := syntax.Identifier(args)
					if !ok || dir == "" || extra != "" {
						return selector{}, false
					}
					part.directions = append(part.directions, syntax.ASCIILower(dir))
					rest = tail
				case "heading":
					var levels []int
					if strings.HasPrefix(rest, "(") {
						args, tail, ok := syntax.FunctionArgs(rest)
						if !ok {
							return selector{}, false
						}
						for _, arg := range syntax.SelectorList(args) {
							level, err := value.WholeNumber(arg)
							if err != nil || strings.ContainsAny(arg, "+") {
								return selector{}, false
							}
							levels = append(levels, level)
						}
						rest = tail
					}
					part.headings = append(part.headings, levels)
				case "any-link":
					part.link = true
				// Visited links look unvisited from inside :has().
				case "link":
					part.link = part.link || inHas
					part.unvisited = part.unvisited || !inHas
				case "visited":
					part.visited = part.visited || !inHas
					part.inactive = part.inactive || inHas
				case "host", "host-context":
					test := hostTest{context: name == "host-context"}
					if strings.HasPrefix(rest, "(") {
						args, tail, ok := syntax.FunctionArgs(rest)
						opt, valid := p.compound(args, inHas)
						if !ok || !valid {
							return selector{}, false
						}
						test.arg = &opt
						sel.specificity += opt.specificity
						rest = tail
					} else if test.context {
						return selector{}, false
					}
					part.hosts = append(part.hosts, test)
				case "focus", "focus-within", "focus-visible", "hover", "active", "valid", "invalid", "user-valid", "user-invalid",
					"in-range", "out-of-range", "placeholder-shown", "read-write", "read-only", "indeterminate", "default",
					"modal", "popover-open", "active-view-transition", "defined", "target", "playing", "paused", "seeking", "buffering", "stalled",
					"muted", "volume-locked", "fullscreen", "autofill", "picture-in-picture", "future", "past", "xr-overlay":
					part.states = append(part.states, name)
				default:
					return selector{}, false
				}
				sel.specificity += 1 << 8
				p.remaining--
				s = rest
				continue
			}
			if s[0] == '[' {
				a, rest, ok := p.attribute(s[1:])
				if !ok {
					return selector{}, false
				}
				part.attributes = append(part.attributes, a)
				sel.specificity += 1 << 8
				p.remaining--
				s = rest
				continue
			}
			prefix := s[0]
			name, rest := syntax.Identifier(s[1:])
			if name == "" {
				return selector{}, false
			}
			p.remaining--
			if prefix == '#' {
				if part.id != "" && part.id != name {
					return selector{}, false
				}
				part.id = name
				sel.specificity += 1 << 16
			} else if strings.HasSuffix(name, "-") && strings.HasPrefix(rest, "*") {
				part.prefixes = append(part.prefixes, name)
				sel.specificity += 1 << 8
				rest = rest[1:]
			} else {
				part.classes = append(part.classes, name)
				sel.specificity += 1 << 8
			}
			s = rest
		}
		if s == start || p.remaining < 0 {
			return selector{}, false
		}
		// A compound is large. When another one follows, avoid growing
		// and copying the slice for each of the first few combinators.
		if cap(sel.parts) == 0 && s != "" {
			sel.parts = make([]compound, 0, 2)
		}
		sel.parts = append(sel.parts, part)
		if s == "" {
			break
		}
		// Nothing is inside or beside a pseudo-element.
		if element != "" {
			return selector{}, false
		}
		rest = syntax.TrimSelector(s)
		relation = 0
		if strings.HasPrefix(rest, ">") || strings.HasPrefix(rest, "+") || strings.HasPrefix(rest, "~") {
			relation = rest[0]
			rest = syntax.TrimSelector(rest[1:])
		} else if rest == s {
			return selector{}, false
		}
		if rest == "" {
			return selector{}, false
		}
		s = rest
	}
	if implied && inMatches {
		sel.parts[len(sel.parts)-1].namespace = nil
	}
	return sel, len(sel.parts) > 0
}

func languageRanges(s string) ([]string, string, bool) {
	args, tail, ok := syntax.FunctionArgs(s)
	var ranges []string
	for _, arg := range syntax.SelectorList(args) {
		var name, extra string
		valid := true
		if arg != "" && (arg[0] == '"' || arg[0] == '\'') {
			name, extra, valid = syntax.Quoted(arg)
		} else {
			name, extra = syntax.Identifier(arg)
			valid = name != ""
		}
		if !valid || extra != "" {
			return nil, "", false
		}
		ranges = append(ranges, name)
	}
	return ranges, tail, ok
}

// All branches share the component limit. Only :is and :where ignore
// unsupported branches. Specificity uses the strongest valid alternative.
func (p *selectorParser) function(name, rest string, inHas bool) (selectorFunction, string, int, bool) {
	args, tail, ok := syntax.FunctionArgs(rest)
	if !ok || name == "has" && inHas {
		return selectorFunction{}, "", 0, false
	}
	fn := selectorFunction{name: name}
	specificity := 0
	for _, arg := range syntax.SelectorList(args) {
		var rel byte
		if name == "has" && len(arg) > 0 && strings.ContainsAny(arg[:1], ">+~") {
			rel = arg[0]
			arg = arg[1:]
		}
		option, valid := p.argument(arg, inHas || name == "has", name != "has")
		if p.remaining < 0 {
			return selectorFunction{}, "", 0, false
		}
		if !valid {
			if !p.strict && (name == "is" || name == "where") {
				continue
			}
			return selectorFunction{}, "", 0, false
		}
		option.parts[0].relation = rel
		fn.options = append(fn.options, option)
		specificity = max(specificity, option.specificity)
	}
	if name == "where" {
		specificity = 0
	}
	return fn, tail, specificity, true
}

// closeSelector ends what is still open at the end of a selector, as the end
// of a stylesheet does.
func closeSelector(s string) (string, bool) {
	var open []byte
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\':
			i++
		case len(open) > 0 && (open[len(open)-1] == '"' || open[len(open)-1] == '\''):
			if c == open[len(open)-1] {
				open = open[:len(open)-1]
			}
		case c == '"' || c == '\'':
			open = append(open, c)
		case c == '(':
			open = append(open, ')')
		case c == '[':
			open = append(open, ']')
		case len(open) > 0 && c == open[len(open)-1]:
			open = open[:len(open)-1]
		case c == ')' || c == ']':
			return "", false
		}
	}
	slices.Reverse(open)
	return s + string(open), true
}

// ValidList reports whether every selector in a list parses.
func ValidList(src string) bool {
	for _, s := range syntax.SelectorList(src) {
		if _, ok := parseSelector(s, nil); !ok {
			return false
		}
	}
	return true
}
