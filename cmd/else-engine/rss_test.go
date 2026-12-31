package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

func TestRSSReader(t *testing.T) {
	var validated atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<link rel="alternate" type="application/rss+xml" href="/news">`)
		case "/news":
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("ETag", `"one"`)
			if r.Header.Get("If-None-Match") == `"one"` {
				validated.Store(true)
				w.WriteHeader(304)
				return
			}
			fmt.Fprint(w, `<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/"><channel><title>Café</title>
			<item><guid>one</guid><title>Title</title><link>/article</link><description>Excerpt</description>
			<content:encoded><![CDATA[<p>Full &amp; safe</p><script>bad</script><img src="/pixel">]]></content:encoded></item>
			</channel></rss>`)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	}))
	defer srv.Close()
	tab := newTab(t)
	r := request{Type: "load", URL: srv.URL + "/", Native: true, Initial: true, Width: 720, Scale: 1, Generation: 1}
	h, _, err := tab.render(r)
	if err != nil || !slices.Contains(h.Formats, "RSS") || h.FeedURL != srv.URL+"/news" || h.Feed != nil {
		t.Fatalf("discovery %q %q %v", h.Formats, h.FeedURL, err)
	}
	r.URL = h.FeedURL
	r.Type = "follow"
	r.Generation++
	h, _, err = tab.render(r)
	if err != nil || h.Feed == nil || h.Title != "Café" || !slices.Equal(h.Formats, []string{"RSS"}) || len(h.Feed.Items) != 1 || h.Feed.Items[0].Text != "Full & safe" || len(h.Links) == 0 || h.Links[0].Text != srv.URL+"/article" {
		t.Fatalf("reader %q %q %+v %+v %v", h.Formats, h.Title, h.Feed, h.Links, err)
	}
	r.Generation++
	r.Type, r.Initial = "rss", false
	if _, _, err = tab.render(r); err != nil {
		t.Fatal(err)
	}
	r.Generation++
	h, _, err = tab.render(r)
	if err != nil || h.Feed == nil || !validated.Load() {
		t.Fatalf("refresh %+v %v %v", h.Feed, validated.Load(), err)
	}
	r.URL = srv.URL + "/"
	r.Generation++
	if _, _, err := tab.render(r); err == nil {
		t.Fatal("accepted HTML on refresh")
	}
}

func TestRSSLibrary(t *testing.T) {
	r := request{Type: "load", URL: "about:rss", Native: true, Initial: true, Width: 390, Scale: 1, Generation: 1,
		RSS: &ipc.RSSPage{Feeds: []string{"Example"}, Rows: []ipc.RSSRow{{Source: "Example", Title: "Headline", Link: "https://example.org/post", Text: "<button>Bad</button>"}}}}
	h, _, err := newTab(t).render(r)
	if err != nil || h.Title != "RSS feeds" || len(h.Links) == 0 {
		t.Fatalf("%q %+v %v", h.Title, h.Links, err)
	}
	var names []string
	for _, c := range h.Controls {
		if c.Disabled {
			t.Errorf("disabled %s", c.Name)
		}
		names = append(names, c.Name)
	}
	if !slices.Equal(names, []string{"import", "export", "refresh", "feeds", "filter", "read-0"}) {
		t.Fatal(names)
	}
}
