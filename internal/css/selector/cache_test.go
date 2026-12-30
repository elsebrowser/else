package selector

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestClassCacheAcrossPasses(t *testing.T) {
	root, err := html.Parse(strings.NewReader("<section class='card active'><p></p></section>"))
	if err != nil {
		t.Fatal(err)
	}
	target := QueryAll(root, "p")[0]
	section := target.Parent
	var cache Cache
	sheet := NewSheet(nil, nil, &cache, func(string) bool { return false }, nil)
	rule, ok := sheet.Parse(".card.active p", nil)
	if !ok {
		t.Fatal("could not parse selector")
	}
	sheet.Retain(&rule)
	budget := 100
	if _, matched := rule.Match(target, &budget); !matched {
		t.Fatal("expected a match")
	}
	if _, ok := cache.classes.lookup(section); !ok {
		t.Fatal("ancestor class list was not cached")
	}
	cache.Reset()
	section.Attr[0].Val = "card"
	if _, matched := rule.Match(target, &budget); matched {
		t.Fatal("reused stale class list")
	}
}
