package sheet

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/lib/content"
)

// Import is what follows @import. Layer, Scope and Supports are nil when
// absent, and a layer without a name is empty.
type Import struct {
	Address         string
	Layer, Supports *string
	Scope           *string // the prelude of @scope
	Media           []string
}

func ReadImport(src string) (Import, bool) {
	words := syntax.Words(src)
	if len(words) == 0 {
		return Import{}, false
	}
	var in Import
	var ok bool
	if in.Address, ok = address(words[0]); !ok {
		return in, false
	}
	words = words[1:]
	if len(words) > 0 {
		t, _ := syntax.Tokens(words[0])
		if len(t) == 1 && t[0].Folded == "layer" {
			name := ""
			ok := true
			if t[0].Function {
				name, ok = layerName(t[0].Text[len("layer(") : len(t[0].Text)-1])
			}
			if ok {
				in.Layer = &name
				words = words[1:]
			}
		}
	}
	if len(words) > 0 && strings.HasPrefix(syntax.ASCIILower(words[0]), "supports(") {
		condition := strings.TrimSpace(words[0][len("supports(") : len(words[0])-1])
		in.Supports = &condition
		words = words[1:]
	}
	if len(words) > 0 && strings.HasPrefix(syntax.ASCIILower(words[0]), "scope(") {
		prelude := strings.TrimSpace(words[0][len("scope(") : len(words[0])-1])
		if _, _, ok := parser.ScopePrelude("@scope " + prelude); !ok {
			prelude = "(" + prelude + ")"
		}
		in.Scope = &prelude
		words = words[1:]
	}
	in.Media = media.Text(strings.Join(words, " "))
	return in, true
}

// wrap puts an imported sheet inside what its import says to.
func (in Import) wrap(doc *content.Document) *content.Document {
	var before, after string
	add := func(rule string) { before, after = before+rule+"{", after+"}" }
	if len(in.Media) > 0 {
		add("@media " + strings.Join(in.Media, ", "))
	}
	if in.Supports != nil {
		add("@supports (" + *in.Supports + ")")
	}
	if in.Layer != nil {
		add("@layer " + *in.Layer)
	}
	if in.Scope != nil {
		add("@scope " + *in.Scope)
	}
	if before == "" {
		return doc
	}
	wrapped := *doc
	wrapped.Body = []byte(before + string(doc.Body) + "\n" + after)
	return &wrapped
}

// address reads a string or a url().
func address(src string) (string, bool) {
	t, ok := syntax.Tokens(src)
	if !ok || len(t) != 1 {
		return "", false
	}
	if c := src[0]; c == '"' || c == '\'' {
		text, _, ok := syntax.Quoted(t[0].Text)
		return text, ok
	}
	if !t[0].Function || t[0].Folded != "url" {
		return "", false
	}
	inner := strings.TrimSpace(t[0].Text[len("url(") : len(t[0].Text)-1])
	if inner != "" && (inner[0] == '"' || inner[0] == '\'') {
		text, rest, ok := syntax.Quoted(inner)
		return text, ok && rest == ""
	}
	if strings.ContainsAny(inner, " \t\r\n\f\"'(") {
		return "", false
	}
	text, _, ok := syntax.Quoted(`"` + inner + `"`)
	return text, ok
}

func layerName(src string) (string, bool) {
	parts := strings.Split(strings.TrimSpace(src), ".")
	for i, part := range parts {
		name, rest := syntax.Identifier(part)
		if name == "" || rest != "" || syntax.WideKeyword(name) {
			return "", false
		}
		parts[i] = syntax.IdentText(name)
	}
	return strings.Join(parts, "."), true
}

// LayerNames reads the names that follow @layer.
func LayerNames(src string) ([]string, bool) {
	if strings.TrimSpace(src) == "" {
		return nil, true
	}
	names := syntax.SelectorList(src)
	for i, name := range names {
		var ok bool
		if names[i], ok = layerName(name); !ok {
			return nil, false
		}
	}
	return names, true
}

// ReadNamespace reads the prefix, if there is one, and the address that
// follow @namespace.
func ReadNamespace(src string) (prefix, uri string, ok bool) {
	t, ok := syntax.Tokens(src)
	if !ok || len(t) == 0 || len(t) > 2 {
		return "", "", false
	}
	if len(t) == 2 {
		var rest string
		if prefix, rest = syntax.Identifier(t[0].Text); t[0].Function || prefix == "" || rest != "" {
			return "", "", false
		}
	}
	uri, ok = address(t[len(t)-1].Text)
	return prefix, uri, ok
}
