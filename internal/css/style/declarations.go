package style

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	short "github.com/elsebrowser/else/internal/css/style/shorthand"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

// Style is the declarations of a rule or of a style attribute, with the
// shorthands split. A shorthand whose value is not known yet stays whole.
type Style []parser.Declaration

// ReadStyle leaves out the declarations that are not valid.
func ReadStyle(src string) Style { return ReadRule("", src) }

// ReadRule reads the declarations of an at-rule, such as "@font-face", which
// has descriptors of its own. A style rule has no name.
func ReadRule(rule, src string) Style { return readRule(rule, src, false) }

// StoredRule keeps units that a Typed OM read needs even when traditional
// CSSOM serializes the same value as a plain number.
func StoredRule(rule, src string) Style { return readRule(rule, src, true) }

func readRule(rule, src string, stored bool) Style {
	var s Style
	important := false // whether any is so far
	for _, d := range parser.ScriptDeclarations(src) {
		list, ok := readDeclaration(rule, d.Name, d.Value, d.Important, stored)
		if !ok {
			continue
		}
		for _, d := range list {
			if important && !d.Important && (s.important(d.Name) || cascade.AffectedByAll(d.Name) && s.important("all")) {
				continue
			}
			important = important || d.Important
			// Most set only themselves. A style can have hundreds, each of
			// which is held against those before it.
			alone := d.Name != "all" && shorthandNames[d.Name] == nil
			s = append(slices.DeleteFunc(s, func(old parser.Declaration) bool {
				return (old.Name == d.Name || !alone && covers(d.Name, old.Name)) && (d.Important || !old.Important)
			}), d)
		}
	}
	return s.withinAll()
}

// withinAll leaves out what "all" already says.
func (s Style) withinAll() Style {
	i := s.index("all")
	if i < 0 {
		return s
	}
	all := s[i]
	return slices.DeleteFunc(slices.Clone(s), func(d parser.Declaration) bool {
		return cascade.AffectedByAll(d.Name) && d.Value == all.Value && d.Important == all.Important
	})
}

func (s Style) important(name string) bool {
	return slices.ContainsFunc(s, func(d parser.Declaration) bool { return d.Important && covers(d.Name, name) })
}

func standardName(name string) string {
	if strings.HasPrefix(name, "--") {
		if plain, rest := syntax.Identifier(name); rest == "" && strings.Contains(name, "\\") {
			return syntax.IdentText(plain)
		}
		return name
	}
	name = syntax.ASCIILower(name)
	if now := parser.OldNames[name]; now != "" {
		return now
	}
	return name
}

func split(name, value string, important bool) []parser.Declaration {
	list, ok := longhands(name, value)
	if !ok {
		list = []parser.Declaration{{Name: name, Value: value}}
	}
	for i := range list {
		list[i].Important = important
	}
	return list
}

func (s Style) index(name string) int {
	return slices.IndexFunc(s, func(d parser.Declaration) bool { return d.Name == name })
}

// covers is whether setting one property also sets another.
func covers(name, other string) bool {
	if name == other {
		return true
	}
	if name == "all" {
		return cascade.AffectedByAll(other)
	}
	s := shorthandNames[name]
	if s == nil {
		return false
	}
	if o := shorthandNames[other]; o != nil {
		return !slices.ContainsFunc(o.Sets, func(n string) bool { return !covers(name, n) })
	}
	return slices.Contains(s.Sets, other) || slices.Contains(s.Reset, other)
}

func (s Style) without(name string) Style {
	return slices.DeleteFunc(slices.Clone(s), func(d parser.Declaration) bool { return covers(name, d.Name) })
}

// clash is whether the order of two declarations matters, as when one names a
// side by its direction and the other by its place in the text.
func clash(a, b string) bool {
	if a == b {
		return false
	}
	if left, right := shorthandNames[a], shorthandNames[b]; left != nil && right != nil {
		if slices.ContainsFunc(left.Sets, func(part string) bool { return covers(b, part) }) {
			return true
		}
	}
	if covers(a, b) || covers(b, a) {
		return true
	}
	group := func(name string) (string, bool) {
		flow := strings.Contains(name, "block") || strings.Contains(name, "inline") || strings.Contains(name, "-start") || strings.Contains(name, "-end")
		first, _, _ := strings.Cut(name, "-")
		switch first {
		case "top", "right", "bottom", "left":
			first = "inset"
		case "width", "height", "min", "max", "block", "inline":
			first = "size"
		}
		return first, flow
	}
	first, flow := group(a)
	other, flows := group(b)
	if first != other {
		return false
	}
	if flow != flows {
		return true
	}
	// A logical shorthand cannot move its end across a declaration
	// from the other axis of the same property group.
	return flow && (strings.Contains(a, "-inline-") && strings.Contains(b, "-block-") ||
		strings.Contains(a, "-block-") && strings.Contains(b, "-inline-"))
}

// Set changes one property, or removes it when the value is empty. It is
// false for a value that is not valid.
func (s Style) Set(rule, name, value string, important bool) (Style, bool) {
	value = parser.OldValue(syntax.ASCIILower(name), value)
	name = standardName(name)
	if value == "" {
		return s.without(name), true
	}
	list, ok := readDeclaration(rule, name, value, important, true)
	if _, rest := syntax.IdentPrefix(name); !ok || rest != "" && !strings.HasPrefix(name, "--") {
		return s, false
	}
	s = slices.DeleteFunc(slices.Clone(s), func(d parser.Declaration) bool {
		return covers(name, d.Name) && !slices.ContainsFunc(list, func(n parser.Declaration) bool { return n.Name == d.Name })
	})
	for _, d := range list {
		i := s.index(d.Name)
		if i >= 0 && !slices.ContainsFunc(s[i+1:], func(after parser.Declaration) bool { return clash(d.Name, after.Name) }) {
			s[i] = d
			continue
		}
		if i >= 0 {
			s = slices.Delete(s, i, i+1)
		}
		s = append(s, d)
	}
	return s.withinAll(), true
}

// Get reads a property, putting a shorthand back together. The value is empty
// when one of its properties is missing or it cannot say what they all are.
func (s Style) Get(name string) (value string, important bool) {
	name = standardName(name)
	if i := s.index(name); i >= 0 {
		if slices.ContainsFunc(s, func(d parser.Declaration) bool { return d.Name != name && covers(name, d.Name) }) {
			return "", false
		}
		return s[i].Value, s[i].Important
	}
	sh := shorthandNames[name]
	if i := s.index("all"); i >= 0 && cascade.AffectedByAll(name) {
		if sh == nil {
			if !knownProperty(name) {
				return "", false
			}
			return s[i].Value, s[i].Important
		}
		for _, part := range slices.Concat(sh.Sets, sh.Reset) {
			if s.index(part) < 0 {
				s = append(slices.Clone(s), parser.Declaration{Name: part, Value: s[i].Value, Important: s[i].Important})
			}
		}
	}
	if sh != nil {
		if value, at := s.combine(sh); value != "" {
			return value, s[at[0]].Important
		}
	}
	return "", false
}

// backgroundAxes folds later axis declarations into a single-layer
// position. An edge offset needs an explicit edge on the other axis.
func (s Style) backgroundAxes(i int, at []int) (string, []int, bool) {
	x, y := s.index("background-position-x"), s.index("background-position-y")
	value := s[i].Value
	if x <= i && y <= i {
		return value, at, true
	}
	pair := syntax.SplitValues(value, false)
	if len(pair) != 2 || len(syntax.SplitValues(value, true)) != 1 {
		return "", nil, false
	}
	if pair[0] == "top" || pair[0] == "bottom" || pair[1] == "left" || pair[1] == "right" {
		pair[0], pair[1] = pair[1], pair[0]
	}
	edge := false
	for axis, j := range []int{x, y} {
		if j <= i {
			continue
		}
		d := s[j]
		if d.Important != s[i].Important || undetermined(d.Value) || len(syntax.SplitValues(d.Value, true)) != 1 {
			return "", nil, false
		}
		pair[axis] = d.Value
		edge = edge || len(syntax.SplitValues(d.Value, false)) == 2
		at = append(at, j)
	}
	if edge {
		for axis, v := range pair {
			if len(syntax.SplitValues(v, false)) == 1 && (strings.Contains(v, "(") || strings.ContainsAny(v, "0123456789")) {
				pair[axis] = []string{"left ", "top "}[axis] + v
			}
		}
	}
	return strings.Join(pair, " "), at, true
}

// combine writes a shorthand, and says which declarations it stands for.
func (s Style) combine(sh *short.Property) (string, []int) {
	var at []int
	var values []string
	for _, name := range slices.Concat(sh.Sets, sh.Reset) {
		i := s.index(name)
		if i < 0 && sh.Name == "font-variant" && s.index("font") >= 0 {
			// The font of the system, which stays as it is written, resets it.
			values = append(values, properties[name].First)
			continue
		}
		if i < 0 || len(at) > 0 && s[i].Important != s[at[0]].Important || undetermined(s[i].Value) {
			return "", nil
		}
		value := s[i].Value
		if name == "background-position" {
			var ok bool
			value, at, ok = s.backgroundAxes(i, at)
			if !ok {
				return "", nil
			}
		}
		if sh.Name == "font" && name == "font-width" {
			// The shorthand takes no percentage.
			if value = cssvalue.FontWidthKeyword(value); strings.Contains(value, "(") {
				return "", nil
			}
		}
		at, values = append(at, i), append(values, value)
	}
	if len(at) == 0 {
		return "", nil
	}
	if v := values[0]; syntax.WideKeyword(v) {
		if slices.ContainsFunc(values, func(other string) bool { return other != v }) {
			return "", nil
		}
		return v, at
	}
	for _, all := range []bool{false, true} {
		value := sh.Join(values[:len(sh.Sets)], all)
		if value == "" {
			value = sh.Empty
		}
		value, ok := Specified(sh.Name, value)
		if !ok {
			continue
		}
		// Only a value that sets the same properties again will do.
		list, ok := longhands(sh.Name, value)
		if ok && slices.EqualFunc(list, values, func(d parser.Declaration, v string) bool {
			return d.Value == v || sh.Name == "animation-range" && d.Name == "animation-range-end" && d.Value == "normal" && v == "100%"
		}) {
			return value, at
		}
	}
	return "", nil
}

// CSSText serializes the visible declarations. A partially overridden
// shorthand awaiting substitution has no serializable longhand values.
// Keep the original shorthand in String so edits can still be applied.
func (s Style) CSSText() string {
	var visible Style
	for i, d := range s {
		sh := shorthandNames[d.Name]
		if sh == nil || !undetermined(d.Value) || !slices.ContainsFunc(s[i+1:], func(later parser.Declaration) bool { return covers(d.Name, later.Name) }) {
			visible = append(visible, d)
			continue
		}
		for _, part := range slices.Concat(sh.Sets, sh.Reset) {
			if !slices.ContainsFunc(s[i+1:], func(later parser.Declaration) bool { return covers(later.Name, part) }) {
				visible = append(visible, parser.Declaration{Name: part, Important: d.Important})
			}
		}
	}
	return visible.String()
}

// String writes the declarations, using shorthands where they say the same.
func (s Style) String() string {
	var out []string
	done := make([]bool, len(s))
	write := func(name, value string, important bool) {
		if important {
			value += " !important"
		}
		out = append(out, name+": "+value+";")
	}
rows:
	for i, d := range s {
		if done[i] {
			continue
		}
		for n := range shorthands {
			sh := &shorthands[n]
			if sh.Unwritten || !slices.Contains(sh.Sets, d.Name) && !slices.Contains(sh.Reset, d.Name) {
				continue
			}
			value, at := s.combine(sh)
			if sh.Name == "font" && value != "" && strings.Contains(s[s.index("font-width")].Value, "%") {
				continue // it would come back as a keyword
			}
			if value == "" || slices.ContainsFunc(at, func(i int) bool { return done[i] }) {
				continue
			}
			// The later ones move up to here, so nothing they clash with can be between.
			moved := slices.ContainsFunc(at, func(j int) bool {
				for k := i + 1; k < j; k++ {
					if !slices.Contains(at, k) && clash(s[k].Name, s[j].Name) {
						return true
					}
				}
				return false
			})
			if moved {
				continue
			}
			for _, j := range at {
				done[j] = true
			}
			write(sh.Name, value, d.Important)
			continue rows
		}
		done[i] = true
		write(d.Name, d.Value, d.Important)
	}
	return strings.Join(out, " ")
}

// PlainName is the name of a property without the escapes that it has in a
// style sheet.
func PlainName(name string) string {
	if plain, rest := syntax.Identifier(name); rest == "" && strings.HasPrefix(name, "--") {
		return plain
	}
	return name
}
