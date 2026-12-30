package reader

import (
	"bytes"
	"html/template"
	"net/url"
	"strings"

	"github.com/elsebrowser/else/internal/dom/document"
	markup "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/content"
)

var searchView = template.Must(template.New("search").Funcs(template.FuncMap{
	"host": func(address string) string {
		u, err := url.Parse(address)
		if err != nil {
			return ""
		}
		return strings.TrimPrefix(u.Hostname(), "www.")
	},
}).Parse(`<!doctype html><style> </style><body class="search">
<h6>{{.Provider}}</h6>
<h1>{{.Query}}</h1>
<div class="tabs" role="tablist">
<button type="button" name="readerResults" role="tab" aria-selected="{{not .AI}}">Results</button>
{{if .Overview}}<button type="button" name="readerAI" role="tab" aria-selected="{{.AI}}">AI</button>{{end}}
</div>
{{if .AI}}
<section id="overview">
{{range .Overview}}<p>{{.}}</p>{{end}}
{{if .Sources}}<p class="sources">{{range $i,$link:=.Sources}}{{if $i}} · {{end}}<a href="{{$link.URL}}">{{$link.Title}}</a>{{end}}</p>{{end}}
</section>
{{else}}
{{range .Results}}
<h3><a href="{{.URL}}">{{.Title}}</a></h3>
<p class="site">{{if and .Site (ne .Site (host .URL))}}{{.Site}} · {{end}}<a href="{{.URL}}">{{host .URL}}</a></p>
{{if .Description}}<p>{{.Description}}</p>{{end}}
{{end}}
{{end}}`))

// SearchPage only materialises the chosen panel, so find, selection and
// accessibility all see the same content as the reader.
func SearchPage(u *url.URL, search *content.Search, ai bool, css *string) (document.Page, error) {
	var buf bytes.Buffer
	err := searchView.Execute(&buf, struct {
		*content.Search
		Provider, Query string
		AI              bool
	}{search, content.SearchProvider(u), u.Query().Get("q"), ai && len(search.Overview) > 0})
	if err != nil {
		return document.Page{}, err
	}
	p, err := markup.ParseAt(buf.Bytes(), u)
	if err != nil {
		return document.Page{}, err
	}
	p.Search = search
	if css == nil {
		css = &stylesheet
	}
	setStylesheet(&p, *css)
	return p, nil
}
