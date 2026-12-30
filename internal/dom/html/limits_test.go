package html

import (
	"strings"
	"testing"
)

func TestMarkupBudget(t *testing.T) {
	tags := strings.Repeat("<br>", maxMarkupTokens)
	if err := checkMarkup([]byte(tags)); err != nil {
		t.Fatal(err)
	}
	if page, err := Parse([]byte(tags + "<br>")); err == nil || !strings.Contains(err.Error(), "markup tokens") || page.DOM != nil {
		t.Fatal("tag-heavy input reached DOM construction", err)
	}
	raw := "<script>" + tags + "</script><p>text</p>"
	if _, err := Parse([]byte(raw)); err != nil {
		t.Fatal("counted raw text as tags", err)
	}
}

func TestDocumentLimits(t *testing.T) {
	// The parser inserts a doctype, html, head and body even for fragments.
	for _, tc := range []struct{ name, exact, extra, want string }{
		{"nodes", strings.Repeat("<br>", MaxNodes-4), "<br>", "DOM nodes"},
		{"depth", strings.Repeat("<div>", MaxDepth-2), "<div>", "nested elements"},
		{"links", `<a href="hidden" hidden>skip</a><a href="empty"></a>` + strings.Repeat(`<a href="/">a</a>`, MaxLinks), `<a href="/">b</a>`, "visible links"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse([]byte(tc.exact)); err != nil {
				t.Fatalf("at limit: %v", err)
			}
			page, err := Parse([]byte(tc.exact + tc.extra))
			if err == nil || !strings.Contains(err.Error(), tc.want) || page.DOM != nil {
				t.Fatalf("over limit: %v", err)
			}
		})
	}
}

func FuzzDocumentLimits(f *testing.F) {
	for _, n := range []uint8{0, 15, 16, 17, 255} {
		f.Add(n, n, n)
	}
	// Small independent budgets keep mutations close to all three boundaries.
	nodes, depth, links := MaxNodes, MaxDepth, MaxLinks
	defer func() { MaxNodes, MaxDepth, MaxLinks = nodes, depth, links }()
	MaxNodes, MaxDepth, MaxLinks = 128, 18, 16
	f.Fuzz(func(t *testing.T, br, div, a uint8) {
		b, d, l := int(br), int(div), int(a)
		markup := strings.Repeat("<br>", b) + strings.Repeat("<div>", d) + strings.Repeat("</div>", d) + strings.Repeat(`<a href="/">x</a>`, l)
		page, err := Parse([]byte(markup))
		exceeds := 4+b+d+2*l > MaxNodes || 2+d > MaxDepth || l > MaxLinks
		if (err != nil) != exceeds || (page.DOM == nil) != exceeds {
			t.Fatalf("br=%d div=%d a=%d: %v", b, d, l, err)
		}
	})
}

func TestRecoverAfterRejectedDocument(t *testing.T) {
	if page, err := Parse([]byte(strings.Repeat("<section>", MaxDepth+1))); err == nil || page.DOM != nil {
		t.Fatal("published rejected document")
	}
	page, err := Parse([]byte("<title>next</title><p>unclosed"))
	if err != nil || page.DOM == nil || page.Title != "next" {
		t.Fatal("subsequent parse failed", err)
	}
}
