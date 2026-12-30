package style

import (
	"crypto/sha256"
	"encoding/binary"
	"maps"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	counters "github.com/elsebrowser/else/internal/css/style/counter"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/lib/memo"

	"golang.org/x/net/html"
)

// Keep logical state tests after a generated pseudo-element with its
// selector. Never move a class or other element test onto the originating
// element. The selector parser validates the argument lists and specificity.
func generatedSelector(part string) string {
	if !strings.Contains(part, "::") {
		return part
	}
	i := strings.LastIndex(part, "::")
	name, rest := syntax.IdentPrefix(part[i+2:])
	if rest == "" || !strings.HasPrefix(rest, ":") {
		return part
	}
	switch syntax.ASCIILower(name) {
	case "before", "after", "marker":
	default:
		return part
	}
	if len(syntax.SplitValues(rest, false)) != 1 {
		return part
	}
	for tail := rest; tail != ""; {
		switch tail[0] {
		case '(', ')', ',', ' ', '\t', '\n', '\r', '\f':
			tail = tail[1:]
		case ':':
			var token string
			token, tail = syntax.IdentPrefix(tail[1:])
			switch syntax.ASCIILower(token) {
			case "not", "is", "where", "hover", "focus", "active", "focus-visible", "focus-within":
			default:
				return part
			}
		default:
			return part
		}
	}
	return part[:i] + rest + "::" + name
}

type parsedSheet struct {
	rules      []parser.Rule
	namespaces map[string]string
	tries      map[string]parser.PositionTry
	frames     map[string]parser.Frames
}

// sheet adds the rules of a stylesheet, which can be an import of its owner.
func (a *resolver) sheet(n, owner *html.Node, src string, tree *selector.Tree, cache *parser.SheetCache) {
	entry, known := a.parsed[src]
	var hint string
	var mask []byte
	if !known && len(src) > a.bytes {
		return
	}
	if !known {
		entry.namespaces = parser.Namespaces(src)
	}
	namespaces := entry.namespaces
	if len(namespaces) > 0 {
		if a.namespaces == nil {
			a.namespaces = make(map[*html.Node]map[string]string)
		}
		a.namespaces[n] = namespaces
	}
	keyed := a.highlight == nil && len(namespaces) == 0
	if !known {
		a.bytes -= len(src)
		if cache == nil {
			cache = a.cache
		}
		if a.scopes != nil {
			a.sheetState.Frames = nil
		}
		previous := a.sheetState.ViewTransition
		entry.rules, hint = a.parseRules(parser.Source{Text: src, Namespaces: namespaces}, cache, keyed)
		if tree.ShadowRoot() != nil {
			a.sheetState.ViewTransition = previous
		}
		if a.scopes != nil {
			entry.tries, a.sheetState.PositionTries = a.sheetState.PositionTries, nil
			entry.frames, a.sheetState.Frames = a.sheetState.Frames, nil
		}
	}
	a.bindSheetEffects(owner, entry)
	parsed := entry.rules
	var shared *selector.Shared
	limit, depth := maxRules, 0
	if tree.ShadowRoot() != nil {
		if a.parsed == nil {
			a.parsed = map[string]parsedSheet{}
		}
		a.parsed[src] = entry
		limit, depth = maxShadowRules, tree.Depth
		if keyed {
			shared = &a.selectors
		}
	}
	scopes := map[*parser.Scope]*selector.Scope{}
	sheet := selector.NewSheet(tree, namespaces, &a.matches, a.missingKey, shared)
	// Scripts see every link as unvisited.
	sheet.Unvisited = a.record || a.highlight != nil && a.highlight.authored == nil && !a.highlight.painted
	for _, r := range parsed {
		if r.Selector == "" {
			continue
		}
		needsLayout := r.Container != "" && measured(r.Container)
		if needsLayout && a.metrics == nil {
			if a.probe == nil {
				continue
			}
			// A conditional at-rule can affect the entire page.
			if strings.HasPrefix(r.Selector, "@") {
				a.probe.full = true
				continue
			}
		}
		if strings.EqualFold(r.Selector, "@font-face") {
			if len(a.fonts) < 128 {
				a.fonts = append(a.fonts, FontRule{Node: n, Descriptors: r.Declarations, Layer: r.Layer})
			}
			continue
		}
		if a.paletteRule(r, owner) {
			continue
		}
		const counterPrefix = "@counter-style"
		if len(r.Selector) >= len(counterPrefix) && strings.EqualFold(r.Selector[:len(counterPrefix)], counterPrefix) {
			name := strings.TrimSpace(r.Selector[len(counterPrefix):])
			if ident, ok := CounterStyleName(name); ok {
				if s := counters.Parse(r.Declarations, descriptor, wholeNumber); s != nil {
					s.Tree = a.scopes[owner]
					if a.counterTrees == nil {
						a.counterTrees = make(map[*html.Node]map[string]*counters.Style)
					}
					rules := a.counterTrees[s.Tree]
					if rules == nil {
						rules = map[string]*counters.Style{}
						a.counterTrees[s.Tree] = rules
					}
					if old := rules[ident]; old == nil || a.sheetState.CompareLayers(r.Layer, old.Layer) >= 0 {
						s.Layer = r.Layer
						rules[ident] = s
					}
				}
			}
			continue
		}
		scope := scopes[r.Scope]
		if r.Scope != nil && scope == nil {
			if _, invalid := scopes[r.Scope]; invalid {
				continue
			}
			scope = sheet.Scope(r.Scope, owner)
			if scopes[r.Scope] = scope; scope == nil {
				continue
			}
			a.scopeRules = append(a.scopeRules, scope)
		}
		if keyed && a.lacks(a.cache.Keys[r.Selector]) {
			if hint != "" {
				mask = exclude(mask, r.Block, len(parsed))
			}
			continue
		}
		start := len(a.rules)
		var keys [][]string
		whole := keyed
	selectors:
		for _, part := range syntax.SelectorList(r.Selector) {
			var pseudo string
			part = generatedSelector(part)
			var classes []string
			onlyChild := false
			if prefix, ok := strings.CutSuffix(part, ":only-child"); ok {
				if pos := strings.LastIndex(prefix, "::"); pos >= 0 {
					if key, _, valid := selector.TransitionSelector(prefix[pos:]); valid && key != "view-transition" {
						part, onlyChild = prefix, true
					}
				}
			}
			if pos := strings.LastIndexByte(part, ':'); pos >= 0 {
				double := pos > 0 && part[pos-1] == ':'
				name := syntax.ASCIILower(part[pos+1:])
				switch name {
				case "after", "before", "first-letter", "first-line":
					pseudo = name
				case "details-content", "column", "marker", "file-selector-button", "picker-icon", "checkmark", "placeholder", "backdrop":
					if double {
						pseudo = name
					}
				case "-webkit-input-placeholder":
					if double {
						pseudo = "placeholder"
					}
				default:
					if double {
						if key, filters, ok := selector.TransitionSelector(part[pos-1:]); ok {
							pseudo, classes = key, filters
						} else if a.highlight != nil {
							if key, ok := selector.HighlightName(part[pos-1:]); ok && (key == a.highlight.name || key == "highlight(*)" && strings.HasPrefix(a.highlight.name, "highlight(")) {
								pseudo = key
							}
						}
					}
				}
				if name == "hover" && strings.HasSuffix(part[:pos], "::details-content") {
					part = strings.TrimSuffix(part[:pos], "::details-content") + ":hover"
					pseudo = "details-content:hover"
				} else if pseudo != "" {
					part = strings.TrimSuffix(part[:pos], ":")
					if pseudo == "marker" && (strings.HasSuffix(part, "::before") || strings.HasSuffix(part, "::after")) {
						i := strings.LastIndex(part, "::")
						pseudo = part[i+2:] + "::marker"
						part = part[:i]
					}
					if strings.HasSuffix(part, "::details-content") {
						part = strings.TrimSuffix(part, "::details-content")
						pseudo = "details-content::" + pseudo
					}
					if part == "" || strings.ContainsAny(part[len(part)-1:], " >+~") {
						part += "*"
					}
				}
			}
			sel, ok := sheet.Parse(part, scope)
			// Do not spend the retained rule budget on selectors that cannot
			// match this document. Still validate the entire selector group.
			var ancestor *cascade.Bucket
			if ok {
				if sheet.Unvisited {
					sel.HideVisited()
				}
				if sel.Inactive() {
					whole = false
					continue
				}
				if whole {
					keys = append(keys, sel.Keys())
				}
				if a.missingKey(sel.SubjectKey()) {
					continue
				}
				// Reject impossible descendant matches without searching the
				// full ancestor chain for every element with a common class.
				// Use the rarest mandatory ancestor.
				for key := range sel.AncestorKeys() {
					b := a.index[key]
					if b == nil {
						a.missing[key] = true
						continue selectors
					}
					if ancestor == nil || b.Occurrences < ancestor.Occurrences {
						ancestor = b
					}
				}
			}
			if a.probe != nil && len(a.rules) >= limit {
				a.probe.limited = true
			}
			if !ok || len(a.rules) >= limit {
				// An unsupported selector invalidates its group.
				a.rules = a.rules[:start]
				whole = false
				break
			}
			// A name or one or more classes outranks the bare wildcard.
			if strings.HasPrefix(pseudo, "view-transition-") && (len(classes) > 0 || !strings.HasSuffix(pseudo, "(*)")) {
				sel.AddPseudoElement()
			}
			if len(classes) > 0 {
				pseudo += "\x00" + strings.Join(classes, "\x00")
			}
			if onlyChild {
				pseudo += ":only-child"
				sel.AddPseudoClass()
			}
			sheet.Retain(&sel)
			added := cascade.Rule{
				Layer: r.Layer, Query: r.Container, Measured: needsLayout,
				SelectorText: r.Selector, Line: r.Line, Sheet: n, Pseudo: pseudo,
				Bound: sel, Declarations: r.Declarations, Ancestor: ancestor, Depth: depth, Starting: r.Starting,
			}
			if sel.Visited() {
				added.Declarations = visitedColours(r.Declarations)
			}
			a.starts = a.starts || r.Starting
			a.rules = append(a.rules, added)
		}
		if hint != "" && whole && len(a.rules) == start && len(keys) > 0 {
			mask = exclude(mask, r.Block, len(parsed))
		}
		if whole && len(a.cache.Keys) < maxRules {
			if a.cache.Keys == nil {
				a.cache.Keys = map[string][][]string{}
			}
			a.cache.Keys[r.Selector] = keys
		}
	}
	if len(mask) > 0 {
		a.probe.hints.Put(hint, mask, memo.MaxHints)
	}
}

// visitedColours are the only declarations that a link gets for having been
// visited, so that a page cannot measure which ones were.
func visitedColours(list []parser.Declaration) (kept []parser.Declaration) {
	colours := []string{
		"color", "background-color", "border-top-color", "border-right-color", "border-bottom-color", "border-left-color",
		"outline-color", "column-rule-color", "text-decoration-color", "text-emphasis-color", "caret-color", "fill", "stroke",
	}
	for _, d := range list {
		if d.Name == "all" {
			for _, name := range colours {
				kept = append(kept, parser.Declaration{Name: name, Value: d.Value, Important: d.Important})
			}
			continue
		}
		if strings.HasPrefix(d.Name, "--") {
			kept = append(kept, d)
			continue
		}
		for _, part := range split(d.Name, d.Value, d.Important) {
			if slices.Contains(colours, part.Name) {
				kept = append(kept, part)
			}
		}
	}
	return kept
}

// missingKey records a failed lookup so adding a class can bring back
// a discarded rule or an option of a functional pseudo-class.
func (a *resolver) missingKey(key string) bool {
	if a.index[key] != nil {
		return false
	}
	a.missing[key] = true
	return true
}

// lacks is whether the page is missing a name that each selector needs. It
// notes them, as a class that is added later can bring the rule back.
func (a *resolver) lacks(selectors [][]string) bool {
	for _, keys := range selectors {
		if !slices.ContainsFunc(keys, func(key string) bool { return a.index[key] == nil }) {
			return false
		}
	}
	for _, keys := range selectors {
		a.missing[keys[slices.IndexFunc(keys, func(key string) bool { return a.index[key] == nil })]] = true
	}
	return len(selectors) > 0
}

func (a *resolver) bindSheetEffects(owner *html.Node, entry parsedSheet) {
	if tries := entry.tries; tries != nil {
		if a.tryTrees == nil {
			a.tryTrees = make(map[*html.Node]map[string]parser.PositionTry)
		}
		root := a.scopes[owner]
		if a.tryTrees[root] == nil {
			a.tryTrees[root] = make(map[string]parser.PositionTry)
		}
		for name, rule := range tries {
			if prior, ok := a.tryTrees[root][name]; !ok || a.sheetState.CompareLayers(rule.Layer, prior.Layer) >= 0 {
				a.tryTrees[root][name] = rule
			}
		}
	}
	if frames := entry.frames; frames != nil {
		if a.framed == nil {
			a.framed = map[*html.Node]map[string]parser.Frames{}
		}
		root := a.scopes[owner]
		if a.framed[root] == nil {
			a.framed[root] = map[string]parser.Frames{}
		}
		maps.Copy(a.framed[root], frames)
	}
}

// A rule can be skipped when every selector needs a tag, ID or class
// missing from the document. Only that set of names matters, not which
// element has each one. Length prefixes keep arbitrary class names distinct.
func (a *resolver) inventory() [32]byte {
	var data []byte
	data = binary.BigEndian.AppendUint64(data, uint64(a.width))
	data = binary.BigEndian.AppendUint64(data, uint64(a.height))
	if media.ReducedMotion() {
		data = append(data, 1)
	} else {
		data = append(data, 0)
	}
	for _, k := range slices.Sorted(maps.Keys(a.index)) {
		data = binary.AppendUvarint(data, uint64(len(k)))
		data = append(data, k...)
	}
	return sha256.Sum256(data)
}

// Only ordinary, validated selector groups participate. An empty slot is
// harmless on the next load, which will check the rule normally.
func (a *resolver) parseRules(src parser.Source, cache *parser.SheetCache, keyed bool) ([]parser.Rule, string) {
	p := a.probe
	if !keyed || p == nil || p.hints == nil || a.scopes != nil || len(src.Text) < 512 {
		return cache.Parse(src, a.width, &a.sheetState), ""
	}
	if p.inventory == ([32]byte{}) {
		p.inventory = a.inventory()
	}
	key := memo.Key("css/exclude", p.inventory, src.Text)
	if mask := (*p.hints)[key]; len(mask) > 0 {
		a.excluded = true
		return src.ParseExcluding(a.width, &a.sheetState, mask), ""
	}
	return cache.Parse(src, a.width, &a.sheetState), key
}

func exclude(mask []byte, block, rules int) []byte {
	i := block - 1
	if i < 0 || i/8 >= memo.MaxHintBytes {
		return mask
	}
	if mask == nil {
		mask = make([]byte, 0, min((rules+7)/8, memo.MaxHintBytes))
	}
	for len(mask) <= i/8 {
		mask = append(mask, 0)
	}
	mask[i/8] |= 1 << (i % 8)
	return mask
}
