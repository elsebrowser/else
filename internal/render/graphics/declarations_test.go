package graphics

import (
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/resource"
	"golang.org/x/net/html"
)

func TestDeclaredAssets(t *testing.T) {
	base, _ := url.Parse("https://page.example/news/")
	sheet, _ := url.Parse("https://cdn.example/css/final.css")
	root, err := html.Parse(strings.NewReader(`
 <link rel=stylesheet href="site.css">
 <style>/* url(skipped) */ .ad{content:"url(ignored)"; background:URL("pic(a).png")}</style>
 <picture><source srcset="small.webp 400w, large.webp 800w"><img src="plain.jpg?size=1"></picture>
 <video poster="cover.png"><source src="demo.mp4"></video>
 <iframe src="/embed"></iframe><p style="background:var(--hero, url(/hero.jpg))"></p>
 <script>let source="https://foreign.example/secret"</script>
 <a href="/unused">not a subresource</a>`))
	if err != nil {
		t.Fatal(err)
	}
	sheets := map[string]*content.Document{
		base.JoinPath("site.css").String(): {URL: sheet, Body: []byte(`@font-face {src: local("Demo"),url(../face.woff2) format("woff2")} .box {background-image: url(./tile.png)}`)},
	}
	got := map[string]resource.ResourceKind{}
	DeclaredAssets(root, base, sheets, false, func(u *url.URL, kind resource.ResourceKind) { got[u.String()] = kind })
	want := map[string]resource.ResourceKind{
		"https://page.example/news/site.css":         resource.Sheet,
		"https://page.example/news/pic(a).png":       resource.Image,
		"https://page.example/news/small.webp":       resource.Image,
		"https://page.example/news/large.webp":       resource.Image,
		"https://page.example/news/plain.jpg?size=1": resource.Image,
		"https://page.example/news/cover.png":        resource.Image,
		"https://page.example/news/demo.mp4":         resource.Video,
		"https://page.example/embed":                 resource.Frame,
		"https://page.example/hero.jpg":              resource.Image,
		"https://cdn.example/face.woff2":             resource.Font,
		"https://cdn.example/css/tile.png":           resource.Image,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}
