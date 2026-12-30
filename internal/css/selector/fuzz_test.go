package selector

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func FuzzSelector(f *testing.F) {
	for _, s := range []string{"p:has(> a[href])", "li:nth-child(2n+1)", "p:is(.note, #main):not(:has(img))", "[title='a,b'] + p", "*|"} {
		f.Add(s)
	}
	doc, err := html.Parse(strings.NewReader("<main><p class=note><a href='/'>Link</a></p><p>End</p></main>"))
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 8192 {
			return
		}
		sel, ok := parseSelector(src, nil)
		if !ok {
			return
		}
		if len(sel.parts) == 0 || len(sel.parts) > 64 {
			t.Fatal("invalid selector size")
		}
		budget := 1024
		for n := range doc.Descendants() {
			if n.Type == html.ElementNode && budget > 0 {
				matches(sel.parts, n, &budget)
			}
		}
	})
}
