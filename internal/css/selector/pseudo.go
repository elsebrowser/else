package selector

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

// HighlightName reads a pseudo-element such as ::selection or ::highlight(x).
func HighlightName(text string) (string, bool) {
	name, ok := strings.CutPrefix(text, "::")
	if !ok {
		return "", false
	}
	switch lower := syntax.ASCIILower(name); lower {
	case "selection", "target-text", "search-text", "spelling-error", "grammar-error":
		return lower, true
	}
	const function = "highlight"
	if len(name) < len(function) || !strings.EqualFold(name[:len(function)], function) {
		return "", false
	}
	args, rest, ok := syntax.FunctionArgs(name[len(function):])
	if !ok {
		// The end of the text closes what is open.
		args, rest, ok = syntax.FunctionArgs(name[len(function):] + ")")
	}
	if ok && rest == "" && syntax.TrimSelector(args) == "*" {
		return "highlight(*)", true
	}
	ident, tail := syntax.Identifier(syntax.TrimSelector(args))
	if ident == "*" {
		ident = `\*`
	}
	if !ok || rest != "" || ident == "" || tail != "" {
		return "", false
	}
	return function + "(" + ident + ")", true
}

// PseudoElement reports whether scripts can ask for a pseudo-element's style.
func PseudoElement(text string) bool {
	if name, ok := strings.CutPrefix(text, "::"); ok {
		name = syntax.ASCIILower(name)
		_, highlighted := HighlightName(text)
		if key, transition := TransitionPseudo(text); transition {
			// A wildcard can select multiple boxes in a stylesheet. A
			// computed style read must identify one named pseudo-element.
			return !strings.HasSuffix(key, "(*)")
		}
		return name == "before::marker" || name == "after::marker" || highlighted || pseudoElements[name] || webkitPseudo(name) && name != "-webkit-file-upload-button"
	}
	switch syntax.ASCIILower(text) {
	case ":before", ":after", ":first-line", ":first-letter":
		return true
	}
	return false
}

func transitionFunction(name string) bool {
	switch name {
	case "view-transition-group", "view-transition-group-children", "view-transition-image-pair", "view-transition-old", "view-transition-new":
		return true
	}
	return false
}

func transitionArgument(args string) (string, []string, bool) {
	args = syntax.TrimSelector(args)
	id := "*"
	if strings.HasPrefix(args, "*") {
		args = args[1:]
	} else if !strings.HasPrefix(args, ".") {
		ident, rest := syntax.Identifier(args)
		switch syntax.ASCIILower(ident) {
		case "", "initial", "inherit", "unset", "revert", "revert-layer", "default":
			return "", nil, false
		}
		id, args = args[:len(args)-len(rest)], rest
	}
	var classes []string
	for strings.HasPrefix(args, ".") {
		class, rest := syntax.Identifier(args[1:])
		if class == "" {
			return "", nil, false
		}
		classes = append(classes, class)
		args = rest
	}
	return id, classes, args == ""
}

// TransitionSelector separates the name from the class filters. An escaped
// star is an identifier, distinct from the wildcard.
func TransitionSelector(text string) (string, []string, bool) {
	name, ok := strings.CutPrefix(text, "::")
	if !ok {
		return "", nil, false
	}
	fn, _, found := strings.Cut(name, "(")
	fn = syntax.ASCIILower(fn)
	if !found {
		return fn, nil, fn == "view-transition"
	}
	if !transitionFunction(fn) {
		return "", nil, false
	}
	args, tail, ok := syntax.FunctionArgs(name[len(fn):])
	id, classes, valid := transitionArgument(args)
	if !ok || tail != "" || !valid {
		return "", nil, false
	}
	return fn + "(" + id + ")", classes, true
}

// TransitionPseudo preserves the case of the transition name.
func TransitionPseudo(text string) (string, bool) {
	key, classes, ok := TransitionSelector(text)
	return key, ok && len(classes) == 0
}
