package graphics

import (
	"net/url"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/network/client"
)

func TestCosmeticLayout(t *testing.T) {
	const markup = `<body style="margin:0"><div data-component="ad-slot" style="height:278px;background:#f6f6f6"><a href="/ad">advert</a></div><div class="banner ad-slot" style="height:50px"></div><a href="/news">News</a>`
	for _, tc := range []struct {
		host     string
		disabled bool
		offset   int
	}{
		{"www.bbc.com", false, 0},
		{"notbbc.com", false, 278},
		{"bbc.com.example.org", false, 278},
		{"www.bbc.com", true, 328},
	} {
		p, err := html.ParseAt([]byte(markup), &url.URL{Scheme: "https", Host: tc.host})
		if err != nil {
			t.Fatal(err)
		}
		c := client.New()
		c.DisableDomainBlocking = tc.disabled
		page, err := Prepare(t.Context(), c, &p)
		if err != nil {
			t.Fatal(err)
		}
		slot := selector.QueryAll(p.DOM, "[data-component]")[0]
		for _, width := range []int{800, 390} {
			list, err := page.Layout(width)
			if err != nil {
				t.Fatal(err)
			}
			if len(list.Links) == 0 {
				t.Fatal("missing news link")
			}
			news := list.Links[len(list.Links)-1]
			if news.URL.Path != "/news" || news.Bounds.Min.Y < tc.offset || news.Bounds.Min.Y > tc.offset+12 || (tc.offset == 0 && len(list.Links) != 1) {
				t.Errorf("%s disabled=%v: links %+v", tc.host, tc.disabled, list.Links)
			}
			boxes, err := page.Measure(width, 600)
			if err != nil || boxes[slot].Bounds.Dy() != 278 || slot.Parent == nil {
				t.Fatalf("slot geometry: %v %v", boxes[slot], err)
			}
		}
	}
}

func TestBlockedElements(t *testing.T) {
	p, err := html.ParseAt([]byte(`<img src="https://www.facebook.com/tr?id=1" alt="pixel"><iframe src="https://ads.doubleclick.net/banner"></iframe><iframe src="https://ads.doubleclick.net/" srcdoc="local"></iframe><img src="https://facebook.com/profile">`), &url.URL{Scheme: "https", Host: "localhost"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := Prepare(t.Context(), client.New(), &p)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.HiddenAds) != 2 || !page.HiddenAds[p.Images[0].Node] || !page.HiddenAds[selector.QueryAll(p.DOM, "iframe")[0]] {
		t.Fatal(page.HiddenAds)
	}
}

func TestHiddenAdContainers(t *testing.T) {
	p, err := html.Parse([]byte(`<ol><li class="ad-slot"><a href="/list">Ad</a></li></ol>
 <table><tr class="ad-slot"><td><a href="/row">Ad</a></td></tr>
 <tr><td class="ad-slot"><a href="/cell">Ad</a></td><td><a href="/news">News</a></td></tr></table>
 <div style="display:flex"><div class="ad-slot" style="display:contents"><a href="/flex">Ad</a></div></div>
 <div style="display:grid"><a href="/grid" class="ad-slot" style="position:fixed">Ad</a></div>`))
	if err != nil {
		t.Fatal(err)
	}
	p.URL = &url.URL{Scheme: "https", Host: "example.org"}
	p.BaseURL = p.URL
	ready, err := Prepare(t.Context(), client.New(), &p)
	if err != nil {
		t.Fatal(err)
	}
	list, err := ready.Layout(800)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Links) != 1 || list.Links[0].URL.Path != "/news" {
		t.Fatal(list.Links)
	}
}
