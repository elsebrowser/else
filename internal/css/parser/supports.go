package parser

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

// Evaluate a feature query. A malformed condition is reported apart from an
// unsupported one, so that "not" cannot turn a syntax error into a match.
func supports(query string, depth int, spaces map[string]string) (bool, bool) {
	tokens := syntax.Words(query)
	if depth >= syntax.MaxDepth || len(tokens) == 0 {
		return false, false
	}
	if strings.EqualFold(tokens[0], "not") {
		if len(tokens) != 2 {
			return false, false
		}
		match, ok := supportsGroup(tokens[1], depth, spaces)
		return !match && ok, ok
	}
	result, ok := supportsGroup(tokens[0], depth, spaces)
	if !ok || len(tokens)%2 == 0 {
		return false, false
	}
	for i := 1; i < len(tokens); i += 2 {
		op := syntax.ASCIILower(tokens[i])
		match, ok := supportsGroup(tokens[i+1], depth, spaces)
		if !ok || op != "and" && op != "or" || op != syntax.ASCIILower(tokens[1]) {
			return false, false
		}
		if op == "and" {
			result = result && match
		} else {
			result = result || match
		}
	}
	return result, true
}

// Supports evaluates a feature query as CSS.supports() does: the condition
// may omit the parentheses around a single declaration.
func Supports(condition string) bool {
	if match, ok := supports(condition, 0, nil); ok {
		return match
	}
	match, _ := supports("("+condition+")", 0, nil)
	return match
}

// A group or function with no known meaning is valid but unsupported.
func supportsGroup(token string, depth int, spaces map[string]string) (match, ok bool) {
	open := strings.IndexByte(token, '(')
	if open < 0 || !strings.HasSuffix(token, ")") {
		return false, false
	}
	arg := strings.TrimSpace(token[open+1 : len(token)-1])
	switch name := syntax.ASCIILower(token[:open]); name {
	case "":
	case "selector":
		return SupportsSelector != nil && SupportsSelector(arg, spaces), true
	case "font-format":
		switch syntax.ASCIILower(arg) {
		case "opentype", "truetype", "woff", "woff2":
			return true, true
		}
		return false, true
	case "named-feature":
		switch syntax.ASCIILower(arg) {
		case "anchor-position-follows-transforms", "single-axis-scroll-container":
			return true, true
		}
		return false, true
	case "font-tech":
		switch syntax.ASCIILower(arg) {
		case "features-opentype", "color-colrv0":
			return true, true
		}
		return false, true
	case "at-rule":
		return atRules[syntax.ASCIILower(syntax.UnescapeNames(arg))], true
	default:
		if n, rest := syntax.ConditionName(name); n == "" || rest != "" || name == "and" || name == "or" || name == "not" {
			return false, false
		}
		return false, true
	}
	inner := syntax.Words(arg)
	if len(inner) > 0 && (strings.HasPrefix(inner[0], "(") || strings.EqualFold(inner[0], "not") || strings.HasSuffix(inner[0], ")") && !strings.Contains(inner[0][:strings.IndexAny(inner[0], "(:")+1], ":")) {
		if match, ok := supports(arg, depth+1, spaces); ok {
			return match, true
		}
		return false, true
	}
	name, value, found := strings.Cut(arg, ":")
	name = syntax.ASCIILower(strings.TrimSpace(name))
	value = strings.TrimSpace(value)
	custom := strings.HasPrefix(name, "--")
	if n, rest := syntax.ConditionName(name); !found || n == "" || rest != "" && !(custom && strings.Contains(rest, "\\") && !strings.ContainsAny(rest, " \t\n")) {
		return false, true
	}
	if v, important := strings.CutSuffix(syntax.ASCIILower(value), "important"); important && strings.HasSuffix(strings.TrimSpace(v), "!") {
		value = strings.TrimSpace(value[:strings.LastIndexByte(value, '!')])
	}
	if strings.HasPrefix(value, "attr(") {
		prefix, tail := syntax.Identifier(strings.TrimSpace(value[5:]))
		if prefix != "" && strings.HasPrefix(tail, "|") {
			if _, declared := spaces[prefix]; !declared {
				return false, true
			}
		}
	}
	if !validValue(value) {
		return false, true
	}
	switch {
	case custom:
		return len(name) > 2, true
	case value == "":
		return false, true
	case SupportsDeclaration != nil:
		return SupportsDeclaration(name, value), true
	}
	return supportedValue(name, syntax.ASCIILower(value)), true
}

// validValue reports whether a declaration value has balanced blocks and no
// ';' or '!' at its top level, or at the top level of a var() function.
func validValue(value string) bool {
	closed, ok := syntax.CloseValue(value)
	return ok && closed == value
}

// SupportsSelector is set by the style engine to its selector parser.
var SupportsSelector func(selector string, spaces map[string]string) bool

// SupportsDeclaration is set by the style engine, which knows the values
// it can apply. Without it only a few features are advertised.
var SupportsDeclaration func(name, value string) bool

// Advertise only features implemented by this renderer.
func supportedValue(name, value string) bool {
	switch name {
	case "display":
		switch value {
		case "block", "inline", "inline-block", "flex", "inline-flex", "grid", "inline-grid", "grid-lanes", "inline-grid-lanes", "none", "contents":
			return true
		}
	case "-webkit-font-smoothing":
		return value == "auto" || value == "antialiased" || value == "subpixel-antialiased"
	case "position":
		return value == "static" || value == "relative" || value == "absolute" || value == "fixed"
	case "mask-image":
		return value == "none" || strings.HasPrefix(value, "url(") && strings.HasSuffix(value, ")")
	case "white-space":
		return value == "normal" || value == "nowrap" || value == "pre" || value == "pre-wrap"
	case "text-wrap":
		return value == "nowrap" || value == "wrap" || value == "balance" || value == "pretty" || value == "stable"
	case "gap", "column-gap", "row-gap":
		_, ok := cssvalue.ParseLength(value, 16, 16, 800)
		return ok
	}
	return strings.HasPrefix(name, "--") && len(name) > 2
}

var atRules = map[string]bool{"@media": true, "@supports": true, "@import": true, "@font-face": true, "@keyframes": true,
	"@layer": true, "@namespace": true, "@container": true, "@property": true, "@swash": true, "@counter-style": true, "@font-palette-values": true, "@starting-style": true}
