package variable

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"
)

// attribute resolves the arguments of attr().
func (v *Scope) attribute(args string, st *Substitution, active []binding) (string, bool) {
	name, fallback, hasFallback, ok := v.reference(args, st, active)
	if st.broken(active) {
		return "", false
	}
	key, kind := syntax.Identifier(strings.TrimPrefix(name, "|"))
	namespace := ""
	if rest, qualified := strings.CutPrefix(kind, "|"); qualified {
		uri, found := st.namespaces[key]
		namespace = state.NamespaceName(uri)
		ok = ok && found
		key, kind = syntax.Identifier(rest)
	}
	if ok && key != "" {
		if kind == "" || kind[0] == ' ' || kind[0] == '\t' || kind[0] == '\n' {
			st.Tainted = true
			sub, valid := v.typedAttribute(namespace, key, strings.TrimSpace(kind), hasFallback, st, active)
			if valid || st.broken(active) {
				return sub, valid
			}
		}
	}
	if !hasFallback {
		return "", false
	}
	return v.substitute(fallback, st, active)
}

func (v *Scope) typedAttribute(namespace, name, kind string, hasFallback bool, st *Substitution, active []binding) (string, bool) {
	var text string
	present := false
	if v != nil && v.Element != nil {
		element := v.Element
		if st.origin != nil {
			element = st.origin
		}
		if element.Namespace == "" && !v.XMLDocument {
			name = syntax.ASCIILower(name)
		}
		// An unqualified attr() only sees attributes in the null namespace.
		for _, a := range element.Attr {
			if a.Namespace == namespace && a.Key == name {
				text, present = a.Val, true
				break
			}
		}
	}
	// A raw read in a custom property is literal, even when another
	// property is expanding this attribute. Inside the attribute text
	// itself a reference back to an active attribute is still a cycle.
	key := binding{v, "attr " + namespace + "|" + name}
	raw := kind == "" || kind == "raw-string"
	inProperty := len(active) > 0 && strings.HasPrefix(active[len(active)-1].name, "--")
	if !(raw && inProperty) && !st.enter(key, active) {
		return "", false
	}
	if kind == "" && !present && !hasFallback {
		return `""`, true
	}
	if !present {
		return "", false
	}
	if raw {
		return syntax.StringText(text), true
	}
	if types, ok := strings.CutPrefix(kind, "type("); ok {
		types, rest, closed := syntax.FunctionArgs("(" + types)
		if !closed {
			types, rest = kind[len("type("):], ""
		}
		want, ok := parseSyntax(types)
		for _, part := range want {
			if part.Name == "<url>" {
				return "", false
			}
		}
		if !ok || rest != "" {
			return "", false
		}
		text, ok = v.substitute(text, st, append(active, key))
		if !ok {
			return "", false
		}
		return want.Match(text)
	}
	text = strings.TrimSpace(text)
	if _, err := value.Number(text); err != nil || strings.Trim(text, "0123456789+-.eE") != "" {
		return "", false
	}
	if kind == "number" {
		return text, true
	}
	text, _, _, ok := value.ReadNumber(text+kind, false)
	return text, ok && !strings.ContainsAny(kind, "0123456789(")
}
