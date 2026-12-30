package main

import (
	_ "embed"
	"html/template"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

//go:embed summary.html
var summary string

func (r result) Similarity() float64 { return 100 - r.Changed }

func writeSummary(dir string, rows []result, widths int) error {
	type entry struct {
		result
		Index int
	}
	type group struct {
		Name, URL string
		Cases     []entry
	}
	var groups []group
	for i, r := range rows {
		if i%widths == 0 {
			groups = append(groups, group{Name: siteName(r.URL), URL: r.URL})
		}
		g := &groups[len(groups)-1]
		g.Cases = append(g.Cases, entry{r, i})
	}
	var page strings.Builder
	data := struct {
		First  result
		Views  []result
		Groups []group
	}{rows[0], rows[:widths], groups}
	if err := template.Must(template.New("summary").Funcs(templateFuncs).Parse(summary)).Execute(&page, data); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "summary.html"), []byte(page.String()), 0644)
}

func siteName(address string) string {
	for _, site := range suiteSites {
		if site.URL == address {
			return site.Name
		}
	}
	if name := additionalSites[address]; name != "" {
		return name
	}
	if u, err := url.Parse(address); err == nil {
		return strings.TrimSuffix(u.Host+u.EscapedPath(), "/")
	}
	return address
}

var additionalSites = map[string]string{
	"https://www.python.org/":                    "Python.org",
	"https://www.cloudflare.com/":                "Cloudflare",
	"https://developer.mozilla.org/en-US/":       "MDN",
	"https://go.dev/":                            "Go.dev",
	"https://www.rust-lang.org/":                 "Rust",
	"https://www.google.com/":                    "Google",
	"https://www.microsoft.com/en-us/":           "Microsoft",
	"https://www.cnn.com/":                       "CNN",
	"https://stackoverflow.com/questions":        "Stack Overflow",
	"https://duckduckgo.com/":                    "DuckDuckGo",
	"https://duckduckgo.com/?q=web+browser":      "DuckDuckGo results",
	"https://ubuntu.com/":                        "Ubuntu",
	"https://ubuntu.com/security/CVE-2026-95299": "Ubuntu CVE",
}
