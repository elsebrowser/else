package parser

import (
	"cmp"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

type Declaration struct {
	Name, Value string
	Important   bool
}

// ScriptValue reads a value that a script gives a custom property by itself,
// which can leave its strings and blocks open. It is false for a value that a
// declaration could not hold, or that ends one.
func ScriptValue(value string) (string, bool) {
	s := syntax.Scanner{Rest: value}
	if _, end := s.Take(";"); end != 0 {
		return "", false
	}
	value, ok := syntax.CloseValue(value)
	return variableCase(strings.TrimSpace(value)), ok
}

var substitutions = []string{"var(", "env(", "attr(", "if(", "inherit(", "ident(", "random-item(", "random("}

// Substitutes reports whether a value may use a function that is replaced by
// other tokens before the property reads it.
func Substitutes(value string) bool {
	if !strings.Contains(value, "(") {
		return false
	}
	for _, name := range substitutions {
		if strings.Contains(value, name) {
			return true
		}
	}
	return false
}

// variableCase writes the names of those functions in lower case.
func variableCase(value string) string {
	low := syntax.ASCIILower(value)
	if low == value || !Substitutes(low) {
		return value
	}
	out := []byte(value)
	for _, name := range substitutions {
		for i := 0; ; i += len(name) {
			at := strings.Index(low[i:], name)
			if at < 0 {
				break
			}
			i += at
			copy(out[i:], name[:len(name)-1])
		}
	}
	return string(out)
}

func Declarations(src string) []Declaration { return declarations(src, false, false) }

// ScriptDeclarations keeps the original spelling of pending substitutions,
// including comments between tokens and functions left open at EOF.
func ScriptDeclarations(src string) []Declaration { return declarations(src, true, false) }

// PropertyDescriptors retains an explicitly empty initial-value.
func PropertyDescriptors(src string) []Declaration { return declarations(src, false, true) }

func declarations(src string, script, property bool) []Declaration {
	if len(src) > MaxBytes {
		return nil
	}
	s := syntax.Scanner{Rest: src}
	var decl []Declaration
	for s.Rest != "" {
		// An at-rule ends with its block. It is not known in a style.
		if strings.HasPrefix(syntax.TrimSelector(s.Rest), "@") {
			if _, end := s.Take("{;"); end == '{' {
				s.Take("}")
			}
			continue
		}
		start := s.Rest
		pair, end := s.Take(";")
		name, value, ok := strings.Cut(pair, ":")
		name = strings.TrimSpace(name)
		if !strings.HasPrefix(name, "--") {
			if strings.Contains(name, "\\") {
				name = syntax.UnescapeNames(name)
			}
			name = strings.ToLower(name)
			if strings.HasPrefix(name, "-webkit-") {
				value = OldValue(name, value)
				name = cmp.Or(OldNames[name], name)
			}
		}
		tail := ""
		if strings.HasSuffix(value, "\n") {
			tail = "\n"
		}
		value = strings.TrimSpace(value)
		if !ok || value == "" && !(property && name == "initial-value") && !strings.HasPrefix(name, "--") || name == "" {
			continue
		}
		important := false
		if i := strings.LastIndexByte(value, '!'); i >= 0 && strings.EqualFold(strings.TrimSpace(value[i+1:]), "important") {
			important = true
			value = strings.TrimSpace(value[:i])
		}
		original := value
		if !strings.HasPrefix(name, "--") && s.Rest == "" && tail == "" && strings.ContainsAny(value, "\"'([") {
			// The end of the sheet ends what is still open.
			if closed, ok := syntax.CloseValue(value); ok {
				value = closed
			}
		}
		if !strings.HasPrefix(name, "--") && strings.Contains(value, "\\") {
			value = syntax.UnescapeNames(value)
		}
		if strings.HasPrefix(name, "--") || strings.Contains(value, "(") && strings.Contains(syntax.ASCIILower(value), "var(") {
			closed, valid := syntax.CloseValue(value + tail)
			if name == "--" || !valid {
				continue
			}
			value = variableCase(strings.TrimSpace(closed))
			if script && !strings.HasPrefix(name, "--") && strings.Contains(original, "var(") {
				value = original
				raw := start[:len(start)-len(s.Rest)]
				if end != 0 {
					raw = raw[:len(raw)-1]
				}
				if strings.Contains(raw, "/*") {
					scan := syntax.Scanner{Rest: raw}
					scan.Take(":")
					raw = scan.Rest
					if important {
						if _, sep := scan.Take("!"); sep != 0 {
							raw = raw[:len(raw)-len(scan.Rest)-1]
						}
					}
					value = trimComments(raw)
				}
			}
		}
		if decl == nil && s.Rest != "" {
			// Delimiters inside strings and functions can overestimate.
			decl = make([]Declaration, 0, min(2+strings.Count(s.Rest, ";"), 16))
		}
		decl = append(decl, Declaration{name, value, important})
	}
	return decl
}

// declaration returns the declaration that begins at start in a nested block,
// where a property can hold a block, which no selector starts with. It is
// false for a rule, whose prelude has been taken.
func declaration(s *syntax.Scanner, start, prelude string, sep byte) (string, bool) {
	if sep != '{' {
		return prelude, true
	}
	if !customLike(prelude) && !blockValue(prelude) {
		return "", false
	}
	s.Rest = start
	text, _ := s.Take(";")
	return text, true
}

// blockValue reports whether the text before a brace is a property name and
// its colon, as in "color: {", and so begins a declaration and not a rule.
func blockValue(prefix string) bool {
	name, ok := strings.CutSuffix(prefix, ":")
	name = strings.TrimSpace(name)
	for i := 0; i < len(name); i++ {
		if c := name[i]; c != '-' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return ok && name != ""
}

// A Block is one rule of a sheet or of another rule, unparsed: its prelude and
// the text between its braces. A statement such as @import has no braces. A
// run of declarations between nested rules is a body with neither.
type Block struct {
	Prelude, Body string
	Braces        bool
}

// Blocks splits a sheet into its top-level rules, for scripts that list them.
func Blocks(src string) []Block { return blocks(src, false) }

// NestedBlocks splits the contents of a style rule, or of a group inside one.
func NestedBlocks(src string) []Block { return blocks(src, true) }

func blocks(src string, nested bool) []Block {
	s := syntax.Scanner{Rest: strings.TrimPrefix(src, byteOrderMark)}
	var blocks []Block
	run := false // the last block is a run of declarations
	for s.Rest != "" && len(blocks) < maxRules {
		start := s.Rest
		prelude, sep := s.Take("{;")
		prelude, sep = propertyPrelude(&s, start, prelude, sep)
		if nested {
			if text, ok := declaration(&s, start, prelude, sep); ok {
				if !run {
					blocks = append(blocks, Block{})
				}
				run = true
				blocks[len(blocks)-1].Body += text + ";"
				continue
			}
			run = false
		}
		block := Block{Prelude: prelude, Braces: sep == '{'}
		if block.Braces {
			block.Body, _ = s.Take("}")
		}
		if (prelude != "" || block.Braces) && !(!nested && block.Braces && customLike(prelude)) {
			blocks = append(blocks, block)
		}
	}
	return blocks
}

// customLike reports whether what comes before a block starts as a custom
// property does. Outside a style rule that is no rule at all, so that a
// declaration is never taken for one.
func customLike(prelude string) bool {
	name, _, found := strings.Cut(strings.TrimLeft(prelude, " \t\r\n\f"), ":")
	name = strings.TrimRight(name, " \t\r\n\f")
	return found && len(name) > 2 && strings.HasPrefix(name, "--") && !strings.ContainsAny(name, " \t\r\n\f,>+~.#[(*|")
}

// trimComments leaves comments between tokens intact.
func trimComments(raw string) string {
	raw = strings.TrimSpace(raw)
	for strings.HasPrefix(raw, "/*") {
		_, tail, ok := strings.Cut(raw[2:], "*/")
		if !ok {
			return ""
		}
		raw = strings.TrimSpace(tail)
	}
	for strings.HasSuffix(raw, "*/") {
		i := strings.LastIndex(raw, "/*")
		if i < 0 {
			break
		}
		raw = strings.TrimSpace(raw[:i])
	}
	return raw
}
