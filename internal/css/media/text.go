package media

import (
	"math"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

// Text lists the queries of a media query list in the form scripts read
// back. One that is not valid reads as "not all".
func Text(list string) []string {
	if strings.TrimSpace(list) == "" {
		return nil
	}
	var out []string
	for _, option := range syntax.SelectorList(list) {
		if strings.Contains(option, "\\") {
			// Escapes stay as they were written.
			out = append(out, strings.Join(strings.Fields(option), " "))
			continue
		}
		// EOF closes any remaining parenthesized groups.
		if closed, ok := syntax.CloseValue(option); ok {
			option = closed
		}
		words := syntax.Words(syntax.ASCIILower(option))
		if (media{unsized: true}).query(words) == mediaInvalid {
			out = append(out, "not all")
			continue
		}
		// Custom names keep their case and escapes.
		if strings.Contains(option, "--") {
			words = syntax.Words(option)
		}
		if len(words) > 2 && words[0] == "all" {
			words = words[2:]
		}
		for i, word := range words {
			words[i] = mediaGroupText(word)
		}
		out = append(out, strings.Join(words, " "))
	}
	return out
}

func mediaGroupText(word string) string {
	if !enclosed(word) {
		return word
	}
	inner := syntax.Words(word[1 : len(word)-1])
	if len(inner) > 0 && (enclosed(inner[0]) || inner[0] == "not") {
		for i, word := range inner {
			inner[i] = mediaGroupText(word)
		}
		return "(" + strings.Join(inner, " ") + ")"
	}
	text := strings.Join(inner, " ")
	if name, value, ok := strings.Cut(text, ":"); ok {
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		switch mediaRanges[strings.TrimPrefix(strings.TrimPrefix(name, "min-"), "max-")] {
		case '/':
			if a, b, ok := cutTop(value, '/'); ok {
				value = strings.TrimSpace(a) + " / " + strings.TrimSpace(b)
			}
		case cssvalue.KindResolution:
			if strings.HasPrefix(value, "calc(") {
				if v, kind, ok := cssvalue.ResolveDimension(value, nil); ok && kind == cssvalue.KindResolution && !math.IsInf(v, 0) && !math.IsNaN(v) {
					value = "calc(" + strconv.FormatFloat(v, 'f', -1, 64) + "dppx)"
				}
			}
		}
		return "(" + name + ": " + value + ")"
	}
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if strings.IndexByte("<>=", text[i]) < 0 {
			b.WriteByte(text[i])
			continue
		}
		op := text[i : i+1]
		if text[i] != '=' && i+1 < len(text) && text[i+1] == '=' {
			op = text[i : i+2]
			i++
		}
		b.WriteString(" " + op + " ")
	}
	return "(" + strings.Join(strings.Fields(b.String()), " ") + ")"
}
