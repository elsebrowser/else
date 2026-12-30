package parser

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/syntax"
)

func FuzzCSS(f *testing.F) {
	for _, src := range []string{
		"body { color: red; padding: calc(1em + 2px) !important }",
		"@media screen and (min-width: 300px) { div:has(> a), p { color: var(--ink) } }",
		"a[href='a,b'] { content: '\\''; /* comment */ background: url(a.png) }",
		"@font-face { font-family: 'Test'; src: url(test.woff2) }",
		"p{color:rgb(0, 0, 0); } /*", "a{b:" + strings.Repeat("(", syntax.MaxDepth+1),
	} {
		f.Add(src, uint16(480))
	}
	f.Fuzz(func(t *testing.T, src string, width uint16) {
		if len(src) > 64<<10 {
			return
		}
		rules := ParseWidth(src, int(width))
		if len(rules) > maxRules {
			t.Fatal("rule budget exceeded")
		}
		for _, r := range rules {
			if r.Selector == "" || len(r.Declarations) == 0 {
				t.Fatal("empty rule")
			}
			for _, selector := range syntax.SelectorList(r.Selector) {
				if len(selector) > len(src) {
					t.Fatal("unexpected selector expansion")
				}
			}
		}
		for _, d := range Declarations(src) {
			if d.Name == "" {
				t.Fatal("empty declaration name")
			}
		}
	})
}

func TestStylesheetBudgets(t *testing.T) {
	src := strings.Repeat("a{b:c}", maxRules+1)
	if len(Parse(src)) != maxRules {
		t.Fatal("rule cap")
	}
	if len(ParseWidth("@media screen {"+src+"}p{color:red}", 800)) != maxRules {
		t.Fatal("nested rule cap")
	}
	if len(Parse(src+strings.Repeat(" ", MaxBytes))) != 0 {
		t.Fatal("byte cap")
	}
}
