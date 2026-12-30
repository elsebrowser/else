package parser

import (
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

// Registration is what an @property rule says of a custom property.
type Registration struct {
	Syntax, Initial string
	Inherits        bool
	// Scripted is one that a script made. No rule can replace it, and its
	// initial value can be missing.
	Scripted bool
	layer    int
}

const scriptedRule = "@-else-registered "

// ScriptedRule is the text of a rule that holds a script's registration.
func ScriptedRule(name string, r Registration) string {
	data, _ := json.Marshal([]any{name, r.Syntax, r.Initial, r.Inherits})
	return scriptedRule + hex.EncodeToString(data) + "{}\n"
}

func (s *SheetState) registerScripted(text string) {
	data, err := hex.DecodeString(text)
	r := Registration{Scripted: true}
	var name string
	if err != nil || json.Unmarshal(data, &[]any{&name, &r.Syntax, &r.Initial, &r.Inherits}) != nil || len(s.Registered) >= maxRules {
		return
	}
	if s.Registered == nil {
		s.Registered = make(map[string]Registration)
	}
	s.Registered[name] = r
}

// register leaves the syntax and the initial value for the cascade to check.
func (s *SheetState) register(name string, layer int, declarations []Declaration) {
	if !strings.HasPrefix(name, "--") || len(name) <= 2 || strings.ContainsAny(name, " \t\r\n") || len(s.Registered) >= maxRules {
		return
	}
	r := Registration{layer: layer, Syntax: "*", Inherits: true}
	for _, d := range declarations {
		if d.Important {
			continue
		}
		switch d.Name {
		case "syntax":
			if v, rest, ok := syntax.Quoted(d.Value); ok && rest == "" {
				r.Syntax = v
			}
		case "inherits":
			if strings.EqualFold(d.Value, "true") || strings.EqualFold(d.Value, "false") {
				r.Inherits = strings.EqualFold(d.Value, "true")
			}
		case "initial-value":
			r.Initial = d.Value
			if r.Initial == "" {
				r.Initial = " "
			}
		}
	}
	if Substitutes(r.Initial) {
		return
	}
	if s.Registered == nil {
		s.Registered = make(map[string]Registration)
	}
	if old, known := s.Registered[name]; !known || !old.Scripted && s.CompareLayers(layer, old.layer) >= 0 {
		s.Registered[name] = r
	}
}

// PropertyStatement expands a statement-form @property into the descriptors
// used by both stylesheet parsing and CSSOM. A colon may introduce an empty value.
func PropertyStatement(rest string) (string, []Declaration, bool) {
	name, tail := syntax.Identifier(strings.TrimSpace(rest))
	if !strings.HasPrefix(name, "--") || len(name) <= 2 {
		return "", nil, false
	}
	spec, initial, has := strings.Cut(tail, ":")
	spec = strings.TrimSpace(spec)
	switch {
	case spec == "":
		spec = "*"
	case strings.HasPrefix(spec, "type("):
		body, after, ok := syntax.FunctionArgs(spec[4:])
		if !ok || after != "" {
			return "", nil, false
		}
		spec = strings.TrimSpace(body)
	case strings.HasPrefix(spec, "<") && strings.HasSuffix(spec, ">") && strings.Count(spec, "<") == 1:
	default:
		return "", nil, false
	}
	ds := []Declaration{{Name: "syntax", Value: syntax.StringText(spec)}}
	if has {
		scan := syntax.Scanner{Rest: initial}
		if _, sep := scan.Take("!"); sep != 0 {
			return "", nil, false
		}
		ds = append(ds, Declaration{Name: "initial-value", Value: strings.TrimSpace(initial)})
	}
	return name, ds, true
}

// A brace in a statement's initial value belongs to the value itself.
func propertyPrelude(s *syntax.Scanner, start, prelude string, sep byte) (string, byte) {
	if sep == '{' && strings.HasPrefix(prelude, "@property ") && strings.Contains(prelude, ":") {
		s.Rest = start
		return s.Take(";")
	}
	return prelude, sep
}
