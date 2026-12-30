package shorthand

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

// splitSpacing reads the text-spacing shorthand. Either part can be normal, and
// says nothing of which it is.
func splitSpacing(s *Property, t []syntax.Token) ([]string, bool) {
	if len(t) == 1 && t[0].Folded == "none" {
		return []string{"space-all", "no-autospace"}, true
	}
	if len(t) == 1 && t[0].Folded == "auto" {
		return []string{"auto", "auto"}, true
	}
	normal := 0
	t = slices.DeleteFunc(slices.Clone(t), func(t syntax.Token) bool {
		if t.Folded == "normal" {
			normal++
			return true
		}
		return false
	})
	found, ok := s.classify(t)
	if normal+len(found) > len(s.Sets) || found["text-spacing-trim"] == "auto" || found["text-autospace"] == "auto" {
		return nil, false
	}
	return s.filled(found), ok
}

func joinSpacing(s *Property, v []string, _ bool) string {
	switch {
	case v[0] == "space-all" && v[1] == "no-autospace":
		return "none"
	case v[0] == "auto" && v[1] == "auto":
		return "auto"
	case v[0] == "auto" || v[1] == "auto":
		return ""
	}
	return joinParts(s, v, false)
}

func TidyTextBox(v string) string {
	trim, edge, found := strings.Cut(v, " ")
	if !found {
		return v
	}
	if trim == "none" || strings.HasPrefix(trim, "trim-") {
		return joinTextBox(nil, []string{trim, edge}, false)
	}
	return v
}

// splitTextBox trims both ends when only an edge is given.
func splitTextBox(s *Property, t []syntax.Token) ([]string, bool) {
	if len(t) == 1 && t[0].Folded == "normal" {
		return s.first(s.Sets), true
	}
	found, ok := s.classify(t)
	if edge := found["text-box-edge"]; ok && edge != "" {
		found["text-box-edge"], ok = s.read.Specified("text-box-edge", edge)
	}
	if ok && found["text-box-trim"] == "" {
		found["text-box-trim"] = "trim-both"
	}
	return s.filled(found), ok
}

func joinTextBox(_ *Property, v []string, _ bool) string {
	switch {
	case v[0] == "none" && v[1] == "auto":
		return "normal"
	case v[1] == "auto":
		return v[0]
	case v[0] == "trim-both":
		return v[1]
	}
	return v[0] + " " + v[1]
}

// The properties of font-variant that choose glyphs, in the order that the
// shorthand writes them.
var VariantNames = []string{"font-variant-ligatures", "font-variant-caps", "font-variant-alternates", "font-variant-numeric", "font-variant-east-asian", "font-variant-position"}

// splitSynthesis turns off what font-synthesis does not list.
func splitSynthesis(s *Property, t []syntax.Token) ([]string, bool) {
	out := []string{"none", "none", "none", "none"}
	if len(t) == 1 && t[0].Folded == "none" {
		return out, true
	}
	for _, t := range t {
		switch i := slices.Index(s.Sets, "font-synthesis-"+t.Folded); {
		case t.Folded == "oblique-only":
			out[1] = t.Folded
		case i >= 0:
			out[i] = "auto"
		default:
			return nil, false
		}
	}
	return out, true
}

func joinSynthesis(s *Property, v []string, _ bool) string {
	var out []string
	for i, v := range v {
		switch v {
		case "auto":
			out = append(out, strings.TrimPrefix(s.Sets[i], "font-synthesis-"))
		case "oblique-only":
			out = append(out, v)
		}
	}
	if out == nil {
		return "none"
	}
	return strings.Join(out, " ")
}

// joinVariant can write that there are no ligatures only on its own.
func joinVariant(s *Property, v []string, _ bool) string {
	if v[0] == "none" {
		if slices.Equal(v[1:], s.first(s.Sets[1:])) {
			return "none"
		}
		return ""
	}
	return joinParts(s, v, false)
}

// splitVariant gives each word of font-variant to the property that takes it,
// whatever order they are in.
func splitVariant(s *Property, t []syntax.Token) ([]string, bool) {
	found := map[string][]string{}
	if len(t) == 1 && t[0].Folded == "none" {
		found["font-variant-ligatures"] = []string{"none"}
		t = nil
	} else if len(t) == 1 && t[0].Folded == "normal" {
		t = nil
	}
	for i := range t {
		name := ""
		for _, n := range s.Sets {
			if t[i].Folded != "normal" && t[i].Folded != "none" && s.takes(n, t[i:i+1]) {
				name = n
				break
			}
		}
		if name == "" {
			return nil, false
		}
		found[name] = append(found[name], t[i].Text)
	}
	out := s.first(s.Sets)
	for i, name := range s.Sets {
		if words := found[name]; words != nil {
			value, ok, _ := s.read.Standard(name, strings.Join(words, " "))
			if !ok {
				return nil, false
			}
			out[i] = value
		}
	}
	return out, true
}

func joinVerticalAlign(s *Property, v []string, _ bool) string {
	if joined := joinParts(s, v, false); joined != "" {
		return joined
	}
	return "baseline"
}
