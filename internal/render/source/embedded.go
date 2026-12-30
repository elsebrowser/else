package source

import (
	"bytes"
	"regexp"
	"strings"
)

// Script elements can also contain data or templates. Only colour code in
// recognised language blocks, independent of the HTML formatting mode.
func sourceLanguage(tag, media string) string {
	media, _, _ = strings.Cut(media, ";")
	switch strings.ToLower(strings.TrimSpace(media)) {
	case "":
		return tag
	case "text/css":
		if tag == "style" {
			return tag
		}
	case "module", "text/javascript", "application/javascript", "text/ecmascript", "application/ecmascript":
		if tag == "script" {
			return tag
		}
	}
	return ""
}

// Consume quoted strings and comments as units so their contents never
// change the CSS declaration state or introduce spurious keywords.
const codeQuoted = `(?s:/\*.*?(?:\*/|\z)|"(?:\\.|[^"\\])*(?:"|\z)|'(?:\\.|[^'\\])*(?:'|\z))`
const codeNumber = `(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?`

var cssTokens = regexp.MustCompile(codeQuoted + `|[{};]|#[\w-]+|[+-]?` + codeNumber + `[a-zA-Z%]*|[.@]?[a-zA-Z_-][\w-]*`)
var jsTokens = regexp.MustCompile(codeQuoted + `|//[^\r\n]*|(?s:\x60(?:\\.|[^\x60\\])*(?:\x60|\z))|[$\pL_][$\pL\pN_]*|0[xX][a-fA-F0-9]+|` + codeNumber)

func writeEmbedded(raw []byte, language string, write func([]byte, string)) {
	depth := 0
	tokens := jsTokens
	if language == "style" || language == "declarations" {
		tokens = cssTokens
		if language == "declarations" {
			depth = 1
		}
	}
	value := false
	for len(raw) > 0 {
		match := tokens.FindIndex(raw)
		if match == nil {
			break
		}
		write(raw[:match[0]], "")
		word := raw[match[0]:match[1]]
		raw = raw[match[1]:]
		next := bytes.TrimLeft(raw, " \r\n\t\f")
		kind := ""
		switch word[0] {
		case '/':
			kind = "comment"
		case '"', '\'', '`':
			kind = "value"
		case '{':
			depth++
			value = false
		case '}':
			if depth > 0 {
				depth--
			}
			value = false
		case ';':
			value = false
		default:
			switch {
			case language == "script":
				kind = jsKind(word, next)
			case word[0] == '@':
				kind = "keyword"
			case depth > 0 && !value && len(next) > 0 && next[0] == ':':
				kind = "property"
				value = true
			case len(next) > 0 && next[0] == '(':
				kind = "function"
			case value:
				kind = "literal"
			default:
				kind = "selector"
			}
		}
		write(word, kind)
	}
	write(raw, "")
}

func jsKind(word, next []byte) string {
	switch string(word) {
	case "as", "async", "await", "break", "case", "catch", "class", "const", "continue", "debugger", "default",
		"delete", "do", "else", "export", "extends", "finally", "for", "from", "function", "if", "import", "in",
		"instanceof", "let", "new", "of", "return", "static", "super", "switch", "this", "throw", "try", "typeof",
		"var", "void", "while", "with", "yield":
		return "keyword"
	case "true", "false", "null", "undefined", "NaN", "Infinity":
		return "literal"
	}
	if word[0] == '.' || word[0] >= '0' && word[0] <= '9' {
		return "literal"
	}
	if len(next) > 0 && next[0] == '(' {
		return "function"
	}
	return ""
}
