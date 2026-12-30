package syntax

import (
	"slices"
	"strings"
)

type Token struct {
	Text, Folded string
	Args         []Token // of a function, whose folded text is its name
	Function     bool
}

// Tokens splits a value into words, strings, functions, bracketed names,
// commas and slashes.
func Tokens(s string) ([]Token, bool) { return tokens(s, 0) }

func tokens(s string, depth int) ([]Token, bool) {
	var out []Token
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case strings.IndexByte(" \t\n\r\f", c) >= 0:
			i++
		case strings.HasPrefix(s[i:], "/*"):
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return out, true
			}
			i += end + 4
		case c == ',' || c == '/':
			out = append(out, Token{Text: s[i : i+1], Folded: s[i : i+1]})
			i++
		case c == '"' || c == '\'':
			_, rest, ok := Quoted(s[i:])
			if !ok {
				return nil, false
			}
			out = append(out, Token{Text: s[i : len(s)-len(rest)]})
			i = len(s) - len(rest)
		case c == '[':
			end := strings.IndexByte(s[i:], ']')
			if end < 0 {
				return nil, false
			}
			out = append(out, Token{Text: s[i : i+end+1]})
			i += end + 1
		case strings.IndexByte("(){}];!", c) >= 0:
			return nil, false
		default:
			start := i
			for i < len(s) && strings.IndexByte(" \t\n\r\f,/\"'()[]{};!", s[i]) < 0 {
				if s[i] == '\\' {
					// The space after a number is part of the escape.
					if _, rest, ok := ConsumeEscape(s[i+1:]); ok {
						i = len(s) - len(rest)
						continue
					}
				}
				i++
			}
			t := Token{Text: s[start:i], Folded: ASCIILower(s[start:i])}
			if i < len(s) && s[i] == '(' {
				args, rest, ok := FunctionArgs(s[i:])
				if !ok || depth > 16 {
					return nil, false
				}
				t.Function = true
				i = len(s) - len(rest)
				t.Text = s[start:i]
				if t.Folded != "url" && t.Folded != "src" {
					// A function whose arguments are not plain values keeps none.
					t.Args, _ = tokens(args, depth+1)
				}
			}
			out = append(out, t)
		}
	}
	return out, true
}
func (t Token) Name() string {
	if name, _, ok := strings.Cut(t.Text, "("); ok {
		return name
	}
	return t.Folded
}

func CustomIdent(s string) bool {
	name, rest := Identifier(s)
	return name != "" && rest == "" && !WideKeyword(name) && !strings.EqualFold(name, "default")
}

// WideKeyword reports whether a value is one that every property takes.
func WideKeyword(s string) bool {
	return slices.Contains([]string{"inherit", "initial", "unset", "revert", "revert-layer", "revert-rule"}, ASCIILower(s))
}

// Words separates words and whole bracketed groups. A function keeps
// its name, and nil marks unbalanced brackets or ones nested too deeply.
func Words(s string) []string {
	var tokens []string
	var quote byte
	depth, start := 0, -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		space := c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
		if depth == 0 && space {
			if start >= 0 {
				tokens = append(tokens, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
		switch c {
		case '"', '\'':
			quote = c
		case '\\':
			i++
		case '(', '[', '{':
			// Each level is read again for the level inside it, so the work
			// grows with the square of the depth.
			if depth++; depth > MaxDepth {
				return nil
			}
		case ')', ']', '}':
			depth--
			if depth == 0 {
				tokens = append(tokens, s[start:i+1])
				start = -1
			}
			if depth < 0 {
				return nil
			}
		}
	}
	if depth != 0 || quote != 0 {
		return nil
	}
	if start >= 0 {
		tokens = append(tokens, s[start:])
	}
	return tokens
}

// ConditionName reads a name from a lowercased media or supports condition.
func ConditionName(s string) (string, string) {
	i := 0
	for i < len(s) && (s[i] == '-' || s[i] == '_' || s[i] >= 'a' && s[i] <= 'z' || i > 0 && s[i] >= '0' && s[i] <= '9' || s[i] > 127) {
		i++
	}
	return s[:i], s[i:]
}
