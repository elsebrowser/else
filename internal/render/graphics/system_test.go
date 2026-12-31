package graphics

import (
	"context"
	"fmt"
	"image"
	"net/url"
	"runtime"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/style/font"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/raster"
	"github.com/elsebrowser/else/internal/render/typography"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/net/html/atom"
)

func TestSystemFontSelection(t *testing.T) {
	u, _ := url.Parse("http://localhost/")
	p, err := html.ParseAt([]byte(`<style>body{font-family:-apple-system,BlinkMacSystemFont,sans-serif;font-size:32px;font-weight:500}
 i{font-family:system-ui}b{font-family:ui-monospace}span{font-family:unknown,sans-serif}</style>
 <div>Normal</div><i>Italic</i> <b>Mono</b> <span>Fallback</span>`), u)
	if err != nil {
		t.Fatal(err)
	}
	ready, err := PrepareWidth(context.Background(), client.New(), &p, 900)
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{900, 390} {
		l, err := ready.LayoutZoom(width, 1.5)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, cmd := range l.Commands {
			if cmd.Text == "" || cmd.Text == " " {
				continue
			}
			count++
			s := cmd.Style
			if cmd.Text == "Mono" && !s.Mono {
				t.Fatal("missing monospace fallback")
			}
			if runtime.GOOS == "darwin" && cmd.Text == "Fallback" {
				if s.Web == nil || !s.Web.System || s.Web.Static == nil {
					t.Fatal("missing generic system sans-serif")
				}
				continue
			}
			if runtime.GOOS != "darwin" {
				var want *typography.WebFont
				if cmd.Text == "Normal" || cmd.Text == "Fallback" {
					want = (font.Key{Family: "inter"}).SystemFace()[0].Font
				}
				if s.Web != want {
					t.Fatal(cmd.Text, "unexpected fallback")
				}
				continue
			}
			family := "system-ui"
			weight := 500
			if cmd.Text == "Mono" {
				family = "ui-monospace"
				weight = 700
			}
			if s.Web == nil || s.Web != typography.SystemFont(family, cmd.Text == "Italic") || s.WebWeight != weight || s.OpticalSize != 32 || s.FallbackTracking != 0 {
				t.Fatal(cmd.Text, s)
			}
		}
		if count != 4 {
			t.Fatal(count)
		}
		if _, err := raster.Paint(l, l.Bounds, 2); err != nil {
			t.Fatal(err)
		}
	}
}

// Monospace text is Menlo on a Mac, whether a page asks for it or an element
// has it by default, with lines and fields as tall as in Chrome.
func TestMonospaceIsMenlo(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("system fonts are only used on a Mac")
	}
	u, _ := url.Parse("http://localhost/")
	p, err := html.ParseAt([]byte(`<!doctype html><style>body{margin:0}div,pre,code{font-size:13.33333px}pre{margin:0}</style>
<div style="font-family:Unknown,monospace">asked</div><pre>block</pre><code>inline</code><div style="font-family:Go Mono">bundled</div>
<textarea rows=8 cols=80></textarea>`), u)
	if err != nil {
		t.Fatal(err)
	}
	ready, err := PrepareWidth(context.Background(), client.New(), &p, 900)
	if err != nil {
		t.Fatal(err)
	}
	l, err := ready.Layout(900)
	if err != nil {
		t.Fatal(err)
	}
	faces := typography.Faces{}
	defer faces.Close()
	seen := 0
	for _, cmd := range l.Commands {
		switch cmd.Text {
		case "asked", "block", "inline":
			seen++
			if cmd.Style.Web == nil || !cmd.Style.Web.System {
				t.Fatal(cmd.Text, "has no system font")
			}
			name, _ := cmd.Style.Web.Static.Name(nil, sfnt.NameIDFamily)
			up, down := faces.Line(*cmd.Style)
			if name != "Menlo" || up != 12 || down != 3 {
				t.Errorf("%s: %s, %d+%d", cmd.Text, name, up, down)
			}
		case "bundled":
			seen++
			if cmd.Style.Web != nil {
				t.Error("Go Mono was replaced")
			}
		}
		if cmd.Node != nil && cmd.Node.DataAtom == atom.Textarea && cmd.Image == nil && !cmd.Bounds.Empty() {
			seen++
			if got := cmd.Bounds.Size(); got != image.Pt(665, 126) {
				t.Errorf("text area %v", got)
			}
		}
	}
	if seen < 5 {
		t.Errorf("found %d of 5 parts", seen)
	}
}

// Lines of the fonts on a Mac, at sizes from 10 to 48 pixels, as measured in
// Chrome: the pixels above the baseline and below it.
func TestSystemLinesMatchChrome(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("system fonts are only used on a Mac")
	}
	sizes := []float64{10, 12, 13, 40. / 3, 14, 15, 16, 17, 18, 20, 24, 32, 48}
	u, _ := url.Parse("http://localhost/")
	for family, want := range map[string]string{
		"Menlo":           "9+2 11+3 12+3 12+3 13+3 14+4 15+4 16+4 17+4 19+5 22+6 30+8 45+11",
		"Verdana":         "10+2 12+3 13+3 13+3 14+3 15+3 16+3 17+4 18+4 20+4 24+5 32+7 48+10",
		"Arial":           "9+2 11+3 12+3 12+3 13+3 14+3 14+4 15+5 16+5 18+5 22+6 29+8 44+11",
		"Helvetica":       "10+2 11+3 12+3 12+3 13+3 14+3 14+4 16+4 17+4 18+5 22+6 30+7 44+11",
		"Helvetica Neue":  "10+2 11+3 12+3 13+3 13+3 14+3 15+3 16+4 17+5 19+5 23+6 30+8 46+11",
		"Times New Roman": "9+2 11+4 12+4 12+4 12+4 13+4 14+4 15+5 16+5 18+5 21+6 29+8 44+11",
		"Times":           "10+3 11+3 12+3 12+3 13+4 13+4 14+4 16+4 17+5 18+5 22+6 29+8 43+12", // worked out from the rule for Helvetica, not measured
		"Georgia":         "9+2 11+3 12+3 12+3 13+3 14+3 15+4 16+4 17+4 18+4 22+5 29+7 44+11",
		"Trebuchet MS":    "9+2 11+3 12+3 13+3 13+3 14+3 15+4 16+4 17+4 19+4 23+5 30+7 45+11",
		"system-ui":       "10+2 12+3 13+3 13+3 14+3 15+3 15+3 16+4 17+4 19+4 23+5 31+7 46+10",
	} {
		p, err := html.ParseAt([]byte(`<!doctype html><p style="font-family:`+family+`">x</p>`), u)
		if err != nil {
			t.Fatal(err)
		}
		ready, err := PrepareWidth(context.Background(), client.New(), &p, 400)
		if err != nil {
			t.Fatal(err)
		}
		l, err := ready.Layout(400)
		if err != nil {
			t.Fatal(err)
		}
		var s typography.Style
		for _, cmd := range l.Commands {
			if cmd.Text == "x" {
				s = *cmd.Style
			}
		}
		if s.Web == nil {
			t.Errorf("%s is not installed", family)
			continue
		}
		faces := typography.Faces{}
		var got []string
		for _, size := range sizes {
			s.Size, s.OpticalSize = size, size
			up, down := faces.Line(s)
			got = append(got, fmt.Sprintf("%d+%d", up, down))
		}
		faces.Close()
		if got := strings.Join(got, " "); got != want {
			t.Errorf("%s:\n got %s\nwant %s", family, got, want)
		}
	}
}

// Reduced from the HN header and a comment at 125% page zoom on macOS.
func TestZoomedTableText(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("requires system Verdana")
	}
	page, err := html.Parse([]byte(`<style>table{border-spacing:0}td{padding:0;font:10pt Verdana}</style>
	<table style="padding:2px"><tr><td><img width="18" height="18" style="display:block;border:1px solid"></td>
	<td style="line-height:12pt;height:10px"><span style="line-height:12px">news</span></td></tr></table>
	<table><tr><td valign="top"><div style="margin:3px 2px 6px;height:10px;width:10px"></div></td>
	<td><div style="margin-top:2px"><span style="font-size:8pt">author</span></div><br></td></tr></table>`))
	if err != nil {
		t.Fatal(err)
	}
	ready, err := PrepareWidth(t.Context(), client.New(), &page, 800)
	if err != nil {
		t.Fatal(err)
	}
	list, err := ready.LayoutZoom(800, 1.25)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, cmd := range list.Commands {
		if cmd.Text != "" {
			got[cmd.Text] = int(float64(cmd.Dot.Y)*list.Zoom/64 + 0.5)
		}
	}
	if got["news"] != 31 || got["author"] != 55 {
		t.Fatal(got)
	}
}
