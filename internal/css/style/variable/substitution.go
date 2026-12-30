package variable

import (
	"hash/maphash"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/syntax"

	"golang.org/x/net/html"
)

// A variable that refers to itself is invalid, as is every variable on the
// way round, so their fallbacks are not used.
type Substitution struct {
	property   string
	ident      bool
	early      bool
	indices    [2]int
	origin     *html.Node
	namespaces map[string]string
	settling   bool
	unitCycle  bool
	cyclic     []binding
	budget     int
	cycle      int // index in the active list where the cycle began, or -1
	Tainted    bool
	Still      bool // use the values that nothing has moved
	random     bool // a value called random() or random-item()
}

func NewSubstitution() *Substitution { return &Substitution{budget: 256, cycle: -1} }

// broken reports whether the value being resolved is part of a cycle. The
// first value outside one carries on.
func (st *Substitution) broken(active []binding) bool {
	if st.unitCycle || st.cycle >= 0 && st.cycle < len(active) {
		return true
	}
	st.cycle = -1
	return false
}

// enter notes that a value is being resolved, unless it already is.
func (st *Substitution) enter(key binding, active []binding) bool {
	at := slices.Index(active, key)
	if at >= 0 && (st.cycle < 0 || at < st.cycle) {
		st.cycle = at
		if st.settling {
			st.cyclic = append(st.cyclic, active[at:]...)
		}
	}
	return at < 0
}

// customName decodes escapes, so --\61 names the same property as --a.
func Name(name string) string {
	if strings.Contains(name, "\\") {
		if decoded, rest := syntax.Identifier(name); rest == "" && decoded != "" {
			return decoded
		}
	}
	return name
}

type binding struct {
	scope *Scope
	name  string
}

var choiceSeed = maphash.MakeSeed()

const maxSubstituted = 16384

func (v *Scope) substitute(value string, st *Substitution, active []binding) (string, bool) {
	var out strings.Builder
	for {
		at, name := len(value), ""
		EachFunction(value, func(function string, i int) bool {
			st.random = st.random || strings.HasPrefix(function, "random")
			switch function {
			case "var", "env", "attr", "if", "inherit", "ident", "random-item", "random":
				at, name = i, function
				return false
			}
			return true
		})
		if out.Len()+at > maxSubstituted {
			return "", false
		}
		if name == "" && out.Len() == 0 {
			return value, true
		}
		out.WriteString(value[:at])
		if name == "" {
			return out.String(), true
		}
		st.budget--
		if st.budget < 0 {
			return "", false
		}
		args, rest, ok := syntax.FunctionArgs(value[at+len(name):])
		if !ok {
			// The end of the value closes any open functions.
			args, rest = value[at+len(name)+1:], ""
		}
		var sub string
		valid := false
		switch name {
		case "env":
			// The viewport is rectangular. Unknown environment variables
			// substitute the fallback token sequence, including nested functions.
			key, fallback, has := strings.Cut(args, ",")
			switch strings.TrimSpace(key) {
			case "safe-area-inset-top", "safe-area-inset-bottom", "safe-area-inset-left", "safe-area-inset-right", "safe-area-max-inset-top", "safe-area-max-inset-bottom", "safe-area-max-inset-left", "safe-area-max-inset-right":
				sub, valid = "0px", true
			default:
				if has {
					sub, valid = v.substitute(strings.TrimSpace(fallback), st, active)
				}
			}
		case "random":
			sub, valid = v.randomNumber(args, st, active)
		case "random-item":
			// A named choice stays the same across repeated style reads.
			items := syntax.SplitTop(args, ',')
			if len(items) > 1 && strings.HasPrefix(strings.TrimSpace(items[0]), "--") {
				pick := maphash.String(choiceSeed, strings.TrimSpace(items[0])) % uint64(len(items)-1)
				sub, valid = v.substitute(Unbrace(strings.TrimSpace(items[1+pick])), st, active)
			}
		case "var":
			sub, valid = v.variable(args, st, active)
		case "attr":
			was := st.early
			st.early = true
			sub, valid = v.attribute(args, st, active)
			st.early = was
		case "inherit":
			sub, valid = v.inherited(args, st, active)
		case "if":
			sub, valid = v.choose(args, st, active)
		case "ident":
			wasIdent := st.ident
			st.ident = true
			was := st.early
			st.early = true
			sub, valid = v.ident(args, st, active)
			st.ident = wasIdent
			st.early = was
		}
		if st.broken(active) {
			// Later references may join this cycle to an earlier binding.
			if rest != "" {
				v.substitute(rest, st, active)
			}
			return "", false
		}
		if !valid || out.Len()+len(sub) > maxSubstituted {
			return "", false
		}
		// A single reference can use the resolved string directly.
		if rest == "" && out.Len() == 0 {
			return sub, true
		}
		out.WriteString(sub)
		value = rest
		// Substitution preserves token boundaries, e.g. var(--width)minmax(...)
		// and a hyphen that must not join the next identifier.
		if sub != "" && value != "" {
			last, next := sub[len(sub)-1], value[0]
			digit := func(b byte) bool { return b >= '0' && b <= '9' }
			letter := func(b byte) bool { return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' }
			joins := func(b byte) bool { return b == '-' || b == '_' || digit(b) }
			if letter(next) || next == '%' && digit(last) || joins(next) && (joins(last) || letter(last)) {
				out.WriteByte(' ')
			}
		}
	}
}

func Unbrace(s string) string {
	if len(s) >= 2 && s[0] == '{' && s[len(s)-1] == '}' {
		return strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

// reference splits arguments at the comma before a fallback, and substitutes
// in the first part.
func (v *Scope) reference(args string, st *Substitution, active []binding) (name, fallback string, hasFallback, ok bool) {
	// A plain name needs neither argument splitting nor substitution.
	if !strings.ContainsAny(args, ",(){}") {
		name = strings.TrimSpace(args)
		if len(name) > maxSubstituted {
			return "", "", false, false
		}
		return name, "", false, true
	}
	scan := syntax.Scanner{Rest: args}
	name, sep := scan.Take(",")
	fallback = Unbrace(strings.TrimSpace(scan.Rest))
	name, ok = v.substitute(Unbrace(strings.TrimSpace(name)), st, active)
	return strings.TrimSpace(name), fallback, sep == ',', ok
}

func (v *Scope) variable(args string, st *Substitution, active []binding) (string, bool) {
	name, fallback, hasFallback, ok := v.reference(args, st, active)
	if ident, rest := syntax.Identifier(name); ok && rest == "" && strings.HasPrefix(ident, "--") && len(ident) > 2 {
		if sub, valid := v.property(ident, st, active); valid || st.broken(active) {
			return sub, valid
		}
	}
	if st.broken(active) || !hasFallback {
		return "", false
	}
	return v.substitute(fallback, st, active)
}

// property gives the value of a custom property where v is in scope.
func (v *Scope) property(name string, st *Substitution, active []binding) (string, bool) {
	if v == nil {
		return "", false
	}
	r := v.Registered[name]
	for scope := v; scope != nil; scope = scope.Parent {
		if move := scope.Moving[name]; move != nil && !st.Still {
			delete(scope.Moving, name) // It may refer to itself.
			move()
		}
		raw, exists := scope.Own(name)
		tainted := scope.tainted[name]
		if st.Still {
			if value, moved := scope.Still[name]; moved {
				raw, exists, tainted = value.Value, true, value.Tainted
			}
		}
		unset := !exists || raw == "unset" || raw == "revert"
		if r != nil && (raw == "initial" || !r.Inherits && unset) {
			return r.initial, r.initial != ""
		}
		if unset || raw == "inherit" {
			continue
		}
		key := binding{scope, name}
		if !st.enter(key, active) || raw == "initial" {
			return "", false
		}
		st.Tainted = st.Tainted || tainted
		// Literal values cannot introduce another binding or a cycle.
		sub, valid := "", false
		if strings.Contains(raw, "(") {
			sub, valid = scope.substitute(raw, st, append(active, key))
		} else if len(raw) <= maxSubstituted {
			sub, valid = raw, true
		}
		// A fallback may supply a CSS-wide keyword for the property.
		if valid && parser.Substitutes(raw) {
			switch keyword := syntax.ASCIILower(strings.TrimSpace(sub)); keyword {
			case "inherit", "unset", "revert":
				if keyword == "inherit" || r == nil || r.Inherits {
					continue
				}
				return r.initial, r.initial != ""
			case "initial":
				if r != nil {
					return r.initial, r.initial != ""
				}
				return "", false
			}
		}
		if r != nil && r.Syntax != nil {
			if valid {
				if scope.Circular != nil && scope.Circular(sub) {
					// The font property is part of the cycle too, so a var()
					// fallback cannot repair it. Keep a dimension that simplifies
					// independently of font metrics (e.g. a ratio of em lengths).
					st.unitCycle = true
					if simplified, ok := r.Computed(sub, nil, scope.Dark); !ok || scope.Circular(simplified) {
						scope.Set(name, "unset", false)
						for _, b := range active {
							if b.scope == scope {
								invalid := "initial"
								if scope.Registered[b.name] != nil {
									invalid = "unset"
								}
								scope.Set(b.name, invalid, false)
							}
						}
					}
					return "", false
				}
				sub, valid = scope.typedValue(name, sub)
			}
			if !valid && !st.broken(active) {
				// An invalid typed value behaves as unset.
				if r.Inherits {
					continue
				}
				return r.initial, r.initial != ""
			}
		}
		return sub, valid
	}
	if r != nil {
		return r.initial, r.initial != ""
	}
	return "", false
}

// inherited gives the value that the parent has for a custom property.
func (v *Scope) inherited(args string, st *Substitution, active []binding) (string, bool) {
	name, fallback, hasFallback, ok := v.reference(args, st, active)
	if st.broken(active) || ok && !strings.HasPrefix(name, "--") {
		return "", false
	}
	if ok && v != nil {
		name = Name(name)
		sub, valid := v.Parent.property(name, st, active)
		if r := v.Registered[name]; !valid && r != nil && v.Parent == nil {
			sub, valid = r.initial, r.initial != ""
		}
		if valid || st.broken(active) {
			return sub, valid
		}
	}
	if !hasFallback {
		return "", false
	}
	return v.substitute(fallback, st, active)
}

func (v *Scope) Lookup(name string) (string, bool) { return v.property(name, NewSubstitution(), nil) }

func (v *Scope) Substitute(text string, st *Substitution) (string, bool) {
	return v.substitute(text, st, nil)
}

func (v *Scope) MatchStyle(query string, st *Substitution) (bool, bool) {
	return v.style(query, st, nil, true)
}
