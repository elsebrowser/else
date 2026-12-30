package reader

import (
	"net/url"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/forms"
	markup "github.com/elsebrowser/else/internal/dom/html"
)

func TestSearchResults(t *testing.T) {
	const body = `<div id="search"><div id="tads"><a href="https://ad.example"><h3>Outside</h3></a></div>
 <div id="rso">
 <div aria-label="Sponsored"><a href="https://ad.example"><h3>Paid</h3></a></div>
 <div><a href="/aclk?url=https://ad.example"><h3>Ad</h3></a></div>
 <div><a href="/search?q=next"><h3>Related</h3></a></div>
 <div><a href="javascript:bad()"><h3>Invalid</h3></a></div>
 <div hidden><a href="https://hidden.example"><h3>Hidden</h3></a></div>
 <div class="MjjYud"><a href="/url?q=https%3A%2F%2Ffirst.example%2Fpage"><h3>First &amp; best</h3><span class="VuuXrf">First</span></a>
 <div class="VwiC3b"><span>Full</span> <em>description</em><br>with &lt;button&gt;<button>More</button><script>bad()</script></div></div>
 <div><a href="https://first.example/page"><h3>Duplicate</h3></a></div>
 <div><a href="https://second.example/"><h3>Second</h3></a></div></div></div>`
	p, err := markup.Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"https://google.com.evil.example/search?q=x", "https://google.com/other?q=x", "https://www.google.com/search", "https://news.google.com/search?q=x"} {
		u, _ := url.Parse(address)
		if SearchResults(p.DOM, u) != nil {
			t.Fatal(address)
		}
	}
	u, _ := url.Parse("https://www.google.co.uk/search?q=%3Cbutton%3E")
	s := SearchResults(p.DOM, u)
	if s == nil || len(s.Results) != 2 || s.Results[0].URL != "https://first.example/page" || s.Results[1].Title != "Second" {
		t.Fatalf("%+v", s)
	}
	if r := s.Results[0]; r.Title != "First & best" || r.Site != "First" || r.Description != "Full description with <button>" {
		t.Fatal(r)
	}
	page, err := SearchPage(u, s, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	fields, err := forms.Parse(&page)
	if err != nil || len(fields.Controls) != 1 || fields.Controls[0].Name != "readerResults" {
		t.Fatal(fields, err)
	}
}

func TestGoogleOverview(t *testing.T) {
	const body = `<section class="CKgc1d"><div role="heading">AI Overview</div>
 <div class="n6owBd">Answer <a href="https://source.example/">Source</a></div>
 <ol><li>One</li><li>Two</li></ol><a href="https://source.example/">Repeated</a>
 <button>Show more</button><div data-text-ad><a href="https://ad.example/">Ad</a></div></section>
 <div id="rso"><div><a href="https://result.example"><h3>Result</h3></a></div></div>`
	u, _ := url.Parse("https://www.google.com/search?q=example")
	p, err := markup.ParseAt([]byte(body), u)
	if err != nil {
		t.Fatal(err)
	}
	s := SearchResults(p.DOM, u)
	if s == nil || strings.Join(s.Overview, "|") != "Answer Source|One|Two" || len(s.Sources) != 1 || s.Sources[0].URL != "https://source.example/" {
		t.Fatalf("%+v", s)
	}
}
