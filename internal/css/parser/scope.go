package parser

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

// Scope is an @scope rule. The rules in it match only below an element that
// matches Start, or below the sheet's owner when that is empty, and above
// any that match End.
type Scope struct {
	Start, End string
	Parent     *Scope
}

// scopeRoot stands for an ampersand in an @scope rule.
const scopeRoot = ":where(:scope)"

func newScope(start, end, parent string, outer *Scope) *Scope {
	if start != "" && parent != "" {
		start = nest(parent, start)
	}
	if end != "" {
		end = nest(scopeRoot, end)
	}
	return &Scope{start, end, outer}
}

// ScopePrelude splits "@scope (start) to (end)". Either part can be left out.
func ScopePrelude(selector string) (start, end string, ok bool) {
	if len(selector) < 6 || !strings.EqualFold(selector[:6], "@scope") {
		return "", "", false
	}
	rest := selector[6:]
	if rest != "" && !strings.ContainsAny(rest[:1], " (\t\r\n\f") {
		return "", "", false
	}
	take := func() (string, bool) {
		arg, tail, ok := syntax.FunctionArgs(rest)
		rest = strings.TrimSpace(tail)
		arg = strings.TrimSpace(arg)
		return arg, ok && arg != ""
	}
	if rest = strings.TrimSpace(rest); strings.HasPrefix(rest, "(") {
		if start, ok = take(); !ok {
			return "", "", false
		}
	}
	if len(rest) > 2 && strings.EqualFold(rest[:2], "to") {
		if rest = strings.TrimSpace(rest[2:]); !strings.HasPrefix(rest, "(") {
			return "", "", false
		}
		if end, ok = take(); !ok {
			return "", "", false
		}
	}
	return start, end, rest == ""
}
