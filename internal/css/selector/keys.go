package selector

import (
	"iter"
	"slices"

	"github.com/elsebrowser/else/internal/css/syntax"
)

func (p compound) indexKey() string {
	switch {
	case p.id != "":
		return "#" + p.id
	case len(p.classes) > 0:
		return "." + p.classes[len(p.classes)-1]
	default:
		return syntax.ASCIILower(p.tag)
	}
}

func (s selector) SubjectKey() string {
	p := &s.parts[len(s.parts)-1]
	if key := p.indexKey(); key != "" {
		return key
	}
	// :is(.button:active, .button.active) requires .button on the
	// subject in every alternative. Check just one candidate class.
functions:
	for _, fn := range p.functions {
		if (fn.name != "is" && fn.name != "where") || len(fn.options) == 0 {
			continue
		}
		var class string
		for _, opt := range fn.options {
			classes := opt.parts[len(opt.parts)-1].classes
			if len(classes) == 0 || class != "" && !slices.Contains(classes, class) {
				continue functions
			}
			if class == "" {
				class = classes[0]
			}
		}
		return "." + class
	}
	return ""
}

// FilterKey only narrows candidates at match time. An attribute absent
// during compilation can be added later without recompiling.
func (s selector) FilterKey() (key string, attribute bool) {
	p := &s.parts[len(s.parts)-1]
	switch {
	case p.root:
		return ":root", false
	case len(p.attributes) > 0:
		return "[" + p.attributes[0].name, true
	}
	return "", false
}

// AncestorKeys yields mandatory ancestor keys nearest first. A sibling
// need not be an ancestor, so skip sibling steps.
func (s selector) AncestorKeys() iter.Seq[string] {
	return func(yield func(string) bool) {
		for i := len(s.parts) - 1; i > 0; i-- {
			if s.parts[i].relation == '>' || s.parts[i].relation == 0 {
				if key := s.parts[i-1].indexKey(); key != "" && !yield(key) {
					return
				}
			}
		}
	}
}

// Keys follows the order used to check a sheet against the document index.
func (s selector) Keys() []string {
	return slices.AppendSeq([]string{s.SubjectKey()}, s.AncestorKeys())
}
