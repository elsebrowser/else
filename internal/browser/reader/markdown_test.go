package reader

import (
	"net/url"
	"strings"
	"testing"

	markup "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/content"
)

func TestSynthesisedMarkdown(t *testing.T) {
	u, _ := url.Parse("https://example.org/news")
	body := []byte(`<base href="/guide/"><header>Outside</header><main>
 <nav>Menu</nav><h1>Get started</h1>
 <p>Read <a href="next?x=1&amp;y=2">the <b>next</b> page</a>.</p>
 <p>![picture](https://remote.invalid/img) &lt;script&gt;test&lt;/script&gt;</p>
 <script>scriptOnly</script><style>styleOnly</style><p hidden>hiddenOnly</p>
 <img src="/test" alt="diagram"><a href="javascript:alert(1)">Bad destination</a>
 <ul><li>one</li><li>two</li></ul><pre>if x &lt; y {}</pre></main>`)
	md, err := Markdown(body, u)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"Outside", "Menu", "scriptOnly", "styleOnly", "hiddenOnly", "javascript:"} {
		if strings.Contains(string(md), bad) {
			t.Fatal(string(md))
		}
	}
	page, err := Parse(content.Document{URL: u, MediaType: "text/markdown", Body: md})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Images) != 0 || len(page.Body) < 6 || page.Body[0].Heading != 1 || page.Body[0].Text != "Get started" {
		t.Fatal(page.Body)
	}
	if links := page.Body[1].Links; len(links) != 1 || links[0].URL.String() != "https://example.org/guide/next?x=1&y=2" {
		t.Fatal(links)
	}
	if !strings.Contains(page.Body[2].Text, "<script>test</script>") || !strings.Contains(page.Body[3].Text, "diagram") || len(page.Body[4].Items) != 2 || !page.Body[5].Preformatted {
		t.Fatal(page.Body)
	}
}

func TestDuckResults(t *testing.T) {
	for _, test := range []struct {
		url, html string
		ai        bool
	}{
		{"https://html.duckduckgo.com/html/?q=web+browser", `<div class="result result--ad"><a class="result__a" href="https://ads.example/">Ad</a></div>
 <div class="result web-result"><a class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fsite.example%2F">Page</a><a class="result__snippet">Full <b>snippet</b></a></div>`, false},
		{"https://duckduckgo.com/?q=web+browser", `<div data-testid="duckassist"><p>Summary</p></div>
 <article data-testid="result"><a data-testid="result-title-a" href="https://site.example/">Page</a><div data-result="snippet">Full snippet</div></article>`, true},
	} {
		u, _ := url.Parse(test.url)
		p, err := markup.ParseAt([]byte(test.html), u)
		if err != nil {
			t.Fatal(err)
		}
		s := SearchResults(p.DOM, u)
		if s == nil || len(s.Results) != 1 || s.Results[0].URL != "https://site.example/" || s.Results[0].Description != "Full snippet" || (len(s.Overview) > 0) != test.ai {
			t.Fatalf("%+v", s)
		}
	}
}

func TestMarkdownListCards(t *testing.T) {
	md, err := Markdown([]byte(`<ol><li><div><h2>Story</h2></div></li></ol>`), nil)
	if err != nil || strings.TrimSpace(string(md)) != "## Story" {
		t.Fatalf("card = %q, error = %v", md, err)
	}
}
