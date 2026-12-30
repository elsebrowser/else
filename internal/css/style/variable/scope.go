// Package variable resolves CSS custom properties, substitutions and registered types.
package variable

import (
	"maps"
	"net/url"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/lib/weburl"

	"golang.org/x/net/html"
)

// Resolve inherited variables in their defining scope so a descendant
// cannot change the meaning of its parent's aliases.
type Scope struct {
	Registered  map[string]*Registration
	bases       map[string]*url.URL
	Parent      *Scope
	Values      map[string]string
	Shared      *Shared         // which values override
	Element     *html.Node      // whose attributes attr() reads
	tainted     map[string]bool // values that came from attributes
	Width       int             // of the viewport, for if(media())
	Height      int
	XMLDocument bool
	Prefers     bool                        // whether the page prefers dark, for if(media())
	Dark        bool                        // the scheme that light-dark() follows
	Numbers     func(string) (string, bool) // resolves lengths during the cascade
	Circular    func(string) bool           // whether a value needs the font size being computed
	Still       map[string]Given            // what values that are moving would be otherwise
	Moving      map[string]func()           // sets a value that is moving when it is first needed
}

// Shared holds those of the first rule of an element. A rule for every
// element can set over a hundred, so all of its elements use the same map.
type Shared struct {
	Plain   bool // only normal custom properties, with no rollback keywords
	Values  map[string]string
	settles []string         // the names that settle has to look at
	Givens  map[string]Given // what customTransitions keeps for an element with only these
}

// Own gives the value that this element sets, before substitution.
func (v *Scope) Own(name string) (string, bool) {
	raw, ok := v.Values[name]
	if !ok && v.Shared != nil {
		raw, ok = v.Shared.Values[name]
	}
	return raw, ok
}

// Set gives the element a value of its own.
func (v *Scope) Set(name, value string, tainted bool) {
	if v.Values == nil {
		v.Values = map[string]string{}
	}
	v.Values[name] = value
	if tainted {
		if v.tainted == nil {
			v.tainted = map[string]bool{}
		}
		v.tainted[name] = true
	}
}

// Move gives the element a value that is only for this moment.
func (v *Scope) Move(name, value string, tainted bool) {
	if _, again := v.Still[name]; !again {
		raw, ok := v.Own(name)
		if !ok {
			raw = "unset"
		}
		if v.Still == nil {
			v.Still = map[string]Given{}
		}
		v.Still[name] = Given{raw, v.tainted[name]}
	}
	if value == Missing {
		value = "initial"
	}
	if !tainted {
		delete(v.tainted, name)
	}
	v.Set(name, value, tainted)
}

func (v *Scope) Expand(value string) string { return v.ExpandAt(value, false) }

// ExpandAt expands a value, with nothing on the move if still is set.
func (v *Scope) ExpandAt(value string, still bool) string {
	return v.ExpandFrom(value, "", still, nil, nil)
}
func (v *Scope) ExpandFrom(value, property string, still bool, origin *html.Node, namespaces map[string]string) string {
	if !parser.Substitutes(value) {
		return value
	}
	st := NewSubstitution()
	st.Still = still
	st.origin, st.namespaces = origin, namespaces
	st.property = property
	out, _ := v.substitute(value, st, nil)
	// A page must not be able to fetch an address that an attribute chose,
	// as that would let a style sheet send private attributes elsewhere. An
	// address the sheet wrote out in full beside an attribute is its own.
	if st.Tainted && fetches(out, false) > fetches(value, true) {
		return ""
	}
	return out
}

// fetches counts the functions in a value that fetch an address, or with
// written set only those the sheet wrote out in full: with nothing to
// substitute among their arguments, and outside any function that is
// substituted, which could choose between them.
func fetches(value string, written bool) int {
	found, chosen := 0, 0 // chosen is where the last function to be substituted ends
	EachFunction(value, func(name string, at int) bool {
		args, _, ok := syntax.FunctionArgs(value[at+len(name):])
		switch name {
		case "image-set", "-webkit-image-set":
			if !written || ok && at >= chosen && staticImageOptions(args) {
				found++
			}
		case "url", "src", "image", "cross-fade":
			if !written || ok && at >= chosen && !parser.Substitutes(args) {
				found++
			}
		default:
			if written && at >= chosen && parser.Substitutes(name+"(") {
				chosen = at + len(name) + len(args) + 2
				if !ok {
					chosen = len(value)
				}
			}
		}
		return true
	})
	return found
}

// A substitution inside a gradient cannot select a resource. The
// resolution and type descriptors, and all URLs, still need checking.
func staticImageOptions(args string) bool {
	if !parser.Substitutes(args) {
		return true
	}
	for _, option := range syntax.SplitTop(args, ',') {
		if !parser.Substitutes(option) {
			continue
		}
		name, rest := syntax.Identifier(strings.TrimSpace(option))
		if !strings.HasSuffix(syntax.ASCIILower(name), "-gradient") {
			return false
		}
		_, tail, ok := syntax.FunctionArgs(rest)
		if !ok || parser.Substitutes(tail) {
			return false
		}
	}
	return true
}

// EachFunction calls yield with each function outside strings, until it
// returns false.
func EachFunction(s string, yield func(name string, at int) bool) {
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == '"' || c == '\'':
			for i++; i < len(s) && s[i] != c; i++ {
				if s[i] == '\\' {
					i++
				}
			}
			i++
		case c == '\\':
			i += 2
		case c == '-' || c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80:
			start := i
			for i < len(s) && (s[i] == '-' || s[i] == '_' || s[i] >= '0' && s[i] <= '9' || s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z' || s[i] >= 0x80) {
				i++
			}
			if i >= len(s) || s[i] != '(' {
				break
			}
			name := syntax.ASCIILower(s[start:i])
			if !yield(name, start) {
				return
			}
			if name == "url" && !strings.HasPrefix(strings.TrimLeft(s[i+1:], " \t\r\n\f"), "\"") && !strings.HasPrefix(strings.TrimLeft(s[i+1:], " \t\r\n\f"), "'") {
				// A bare address holds no functions.
				for i < len(s) && s[i] != ')' {
					if s[i] == '\\' {
						i++
					}
					i++
				}
			}
		default:
			i++
		}
	}
}

// Resolve also reports whether every reference had a value.
func (v *Scope) Resolve(value string) (string, bool) {
	return v.substitute(value, NewSubstitution(), nil)
}

// ident joins its arguments into one identifier.
func (v *Scope) ident(args string, st *Substitution, active []binding) (string, bool) {
	args, ok := v.substitute(args, st, active)
	if ok && v != nil && v.Numbers != nil {
		args, ok = v.Numbers(args)
	}
	if !ok {
		return "", false
	}
	var name strings.Builder
	for args = strings.TrimSpace(args); args != ""; args = strings.TrimSpace(args) {
		if args[0] == '"' || args[0] == '\'' {
			text, rest, ok := syntax.Quoted(args)
			if !ok {
				return "", false
			}
			name.WriteString(text)
			args = rest
			continue
		}
		text, rest := syntax.Identifier(args)
		if text == "" {
			end := 1
			for end < len(args) && args[end] >= '0' && args[end] <= '9' {
				end++
			}
			n, err := value.WholeNumber(args[:end])
			if err != nil || end < len(args) && args[end] != ' ' && args[end] != '"' {
				return "", false
			}
			text, rest = strconv.Itoa(n), args[end:]
		}
		name.WriteString(text)
		args = rest
	}
	if name.Len() == 0 {
		return "", false
	}
	return syntax.IdentText(name.String()), true
}

// settles reports whether a value depends on more than other variables.
func settles(r *Registration, raw string) bool {
	return !syntax.WideKeyword(raw) && (r != nil && r.Syntax != nil || strings.Contains(raw, "attr(") || strings.Contains(raw, "if(") || strings.Contains(raw, "inherit(") || strings.Contains(raw, "ident(") || strings.Contains(raw, "random("))
}

func (v *Scope) SetBase(name string, base *url.URL) {
	r := v.Registered[name]
	if r == nil {
		return
	}
	for _, part := range r.Syntax {
		if part.Name == "<url>" || part.Name == "<image>" {
			if base == nil {
				delete(v.bases, name)
				return
			}
			if v.bases == nil {
				v.bases = map[string]*url.URL{}
			}
			v.bases[name] = base
			return
		}
	}
}

// typedValue resolves URLs after substitution, at the declaration that
// first gives them a registered URL or image type.
func (v *Scope) typedValue(name, raw string) (string, bool) {
	r := v.Registered[name]
	text, ok := r.Computed(raw, v.Numbers, v.Dark)
	base := v.bases[name]
	if !ok || base == nil || !strings.Contains(text, "(") {
		return text, ok
	}
	part, items, valid := r.Syntax.Items(text)
	if !valid || part.Name != "<url>" && part.Name != "<image>" {
		return text, true
	}
	for i, item := range items {
		if len(item) < 4 || !strings.EqualFold(item[:4], "url(") {
			continue
		}
		if ref, valid := syntax.Address(item); valid && ref != "" && ref[0] != '#' {
			if u := weburl.Resolve(base, ref); u != nil {
				items[i] = "url(" + syntax.StringText(u.String()) + ")"
			}
		}
	}
	return part.Join(items), true
}

// Settle computes the element's own values that depend on more than other
// variables, while its attributes and font are at hand.
func (v *Scope) Settle(accent func() string) {
	settled := map[string]string{}
	settle := func(name, raw string, still bool) Given {
		r := v.Registered[name]
		typed := r != nil && r.Syntax != nil
		st := NewSubstitution()
		st.settling = true
		st.property = name
		st.Still = still
		value, ok := v.substitute(raw, st, []binding{{v, name}})
		// Replacing the typed members breaks the cycle. Preserve the invalid
		// value of its unregistered members before that happens.
		for _, key := range st.cyclic {
			if key.scope == v && v.Registered[key.name] == nil {
				settled[key.name] = "initial"
			}
		}
		keyword := syntax.ASCIILower(strings.TrimSpace(value))
		switch {
		case ok && syntax.WideKeyword(keyword):
			value = keyword
		case ok && typed && st.Tainted && fetches(value, false) > fetches(raw, true):
			ok = false
		case ok && typed:
			if keyword == "accentcolor" && len(r.Syntax) == 1 && r.Syntax[0].Name == "<color>" {
				if ink := accent(); ink != "" && ink != "auto" {
					value = ink
				}
			}
			value, ok = v.typedValue(name, value)
		}
		if !ok {
			value = "initial"
			if typed {
				value = "unset"
			}
		}
		if st.Tainted && !still {
			if v.tainted == nil {
				v.tainted = map[string]bool{}
			}
			v.tainted[name] = true
		}
		return Given{value, st.Tainted}
	}
	for name, raw := range v.Still {
		if settles(v.Registered[name], raw.Value) {
			next := settle(name, raw.Value, true)
			next.Tainted = next.Tainted || raw.Tainted
			v.Still[name] = next
		}
	}
	for name, raw := range v.Values {
		if settles(v.Registered[name], raw) {
			settled[name] = settle(name, raw, false).Value
		}
	}
	if v.Shared != nil {
		for _, name := range v.Shared.settles {
			if _, overridden := v.Values[name]; !overridden {
				settled[name] = settle(name, v.Shared.Values[name], false).Value
			}
		}
	}
	if len(settled) == 0 {
		return
	}
	if v.Values == nil {
		v.Values = settled
		return
	}
	maps.Copy(v.Values, settled)
}

func Share(declarations []parser.Declaration, registered map[string]*Registration) *Shared {
	s := &Shared{Plain: true, Values: map[string]string{}}
	for _, d := range declarations {
		if name := Name(d.Name); !d.Important && strings.HasPrefix(name, "--") {
			s.Values[name] = d.Value
			if strings.Contains(syntax.ASCIILower(d.Value), "revert-") {
				s.Plain = false
			}
		} else {
			s.Plain = false
		}
	}
	for name, raw := range s.Values {
		if settles(registered[name], raw) {
			s.settles = append(s.settles, name)
		}
	}
	return s
}
