package shorthand

import (
	"github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/syntax"
)

func TryOrder(word string) bool {
	switch word {
	case "most-width", "most-height", "most-inline-size", "most-block-size", "normal":
		return true
	}
	return false
}

func splitTry(s *Property, t []syntax.Token) ([]string, bool) {
	if len(t) == 0 {
		return nil, false
	}
	order := "normal"
	if TryOrder(t[0].Folded) {
		order = t[0].Folded
		t = t[1:]
		if len(t) == 0 || t[0].Text == "," {
			return nil, false
		}
	}
	fallbacks := s.read.Fallbacks(grammar.TokenText(t))
	return []string{order, fallbacks}, fallbacks != ""
}

func joinTry(_ *Property, v []string, all bool) string {
	if !all && v[0] == "normal" {
		return v[1]
	}
	return v[0] + " " + v[1]
}
