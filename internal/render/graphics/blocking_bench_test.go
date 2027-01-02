package graphics

import (
	"context"
	"net/url"
	"os"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/policy"
	"github.com/elsebrowser/else/internal/network/client"
)

type filterRequests []filterRequest

type filterRequest struct {
	u    *url.URL
	kind client.ResourceKind
}

func (l *filterRequests) Load(_ context.Context, u *url.URL, k client.ResourceKind) *content.Document {
	*l = append(*l, filterRequest{u, k})
	return nil
}

func (l *filterRequests) LoadImage(ctx context.Context, u *url.URL, _ int) *content.Document {
	return l.Load(ctx, u, client.Image)
}

// Replay a saved BBC News HTML response without performing network I/O.
// Include both request decisions and the visual filtering pass.
func BenchmarkBBCFilters(b *testing.B) {
	path := os.Getenv("ELSE_BBC_HTML")
	if path == "" {
		b.Skip("set ELSE_BBC_HTML to a saved BBC News page")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	origin, _ := url.Parse("https://www.bbc.com/news")
	doc, err := html.ParseAt(data, origin)
	if err != nil {
		b.Fatal(err)
	}
	var requests filterRequests
	p, err := PrepareWith(b.Context(), &requests, &doc, Display{Width: 1280, Density: 1}, false)
	if err != nil {
		b.Fatal(err)
	}

	r := client.New().Resources(origin)
	defer r.Close()
	slots, inner := 0, 0
	for n := range p.HiddenAds {
		if v, _ := state.Attr(n, "data-component"); v == "ad-slot" {
			slots++
		}
		if v, _ := state.Attr(n, "class"); v == "dotcom-ad" {
			inner++
		}
	}
	b.Logf("%d checks, %d hidden elements (%d slots, %d inner ads)", len(requests), len(p.HiddenAds), slots, inner)
	for b.Loop() {
		// Each iteration represents a fresh page, including cache population.
		*r.Filter() = client.ResourceFilter{}
		for _, req := range requests {
			r.BlockedByDomain(req.u, req.kind)
		}
		hideAds(p, p.Page.DOM.Descendants(), 1, localFilter(r, false))
	}
}

func BenchmarkIndexGeneric(b *testing.B) {
	rules := policy.GenericSelectors()
	for b.Loop() {
		selector.NewIndex(rules)
	}
}
