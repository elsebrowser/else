package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/style/font"
	"github.com/elsebrowser/else/internal/lib/version"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
)

func TestAboutPage(t *testing.T) {
	page := bundled("else:about")
	if !bytes.Contains(page, []byte("Version "+version.Number+"<")) || bytes.Contains(page, []byte("{{")) {
		t.Fatalf("about page does not show the version: %s", page)
	}
	for _, width := range []int{390, 1100} {
		f, _, err := newTab(t).render(request{URL: "else:about", Type: "load", Width: width, Scale: 1, Native: true})
		if err != nil || f.Title != "About Else" || len(f.Controls) != 3 {
			t.Fatalf("about at %d: title %q, %d controls, %v", width, f.Title, len(f.Controls), err)
		}
		for i, name := range []string{"else:help", "else:privacy", "reportBug"} {
			c := f.Controls[i]
			if c.Name != name || c.Disabled || c.Bounds.Empty() || c.Bounds.Max.X > width {
				t.Errorf("about at %d: unusable button %+v", width, c)
			}
		}
		links := map[string]bool{}
		for _, link := range f.Links {
			links[link.Text] = true
			if link.Bounds.Empty() || link.Bounds.Max.X > width {
				t.Errorf("about at %d: unusable link %+v", width, link)
			}
		}
		for _, addr := range []string{"https://elsebrowser.com/faq", "https://elsebrowser.com/security", "https://github.com/elsebrowser/else/releases"} {
			if !links[addr] {
				t.Errorf("missing link %s", addr)
			}
		}
	}
}

func TestAboutIcon(t *testing.T) {
	r := request{Type: "layout", URL: "else:about", RequestID: 1, Generation: 1, Width: 390, Scale: 1, Native: true}
	e := &engine{generation: r.Generation}
	if err := e.bind(rendererpipe.Message{URL: r.URL, Media: "text/html", Request: &r}, nil, &remoteLoader{}); err != nil {
		t.Fatal(err)
	}
	defer e.painter.Close()
	if _, err := e.layoutReply(r); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range e.list.Commands {
		if cmd.Image != nil {
			return
		}
	}
	t.Fatal("missing offline About icon")
}

func TestAboutMacBuild(t *testing.T) {
	previous := macBuild
	t.Cleanup(func() { macBuild = previous })
	macBuild = "42"
	if !bytes.Contains(bundled("else:about"), []byte("Version "+version.Number+" (42)<")) {
		t.Fatal("missing Mac build number on About page")
	}
}

func TestCommandsPage(t *testing.T) {
	tab := newTab(t)
	r := request{Type: "load", Generation: 1, URL: "else:welcome", Width: 800, Scale: 1, Native: true}
	if _, _, err := tab.render(r); err != nil {
		t.Fatal(err)
	}
	r.Generation++
	r.URL = "else:commands"
	f, _, err := tab.render(r)
	if err != nil || !f.Back || f.URL != r.URL || f.Title != "Else commands" {
		t.Fatalf("commands page %q, title %q: %v", f.URL, f.Title, err)
	}
	var text strings.Builder
	for _, run := range f.Runs {
		text.WriteString(run.Text)
	}
	if !strings.Contains(text.String(), "!help") || strings.Contains(text.String(), "##") {
		t.Fatalf("expected rendered Markdown, got %q", text.String())
	}
	r.Generation++
	r.Type = "back"
	if previous, _, err := tab.render(r); err != nil || previous.URL != "else:welcome" {
		t.Fatalf("back from help: %q, %v", previous.URL, err)
	}
}

func TestWelcomeSunrise(t *testing.T) {
	r := request{Type: "layout", URL: "else:welcome", Generation: 1, RequestID: 1, Width: 1312, Viewport: 957, Scale: 1,
		FixedLayers: true, Native: true, Staged: true, Motion: true}
	e := bindWelcome(t, r)
	first, err := e.layoutReply(r)
	if err != nil {
		t.Fatal(err)
	}
	if first.DocumentHeight != r.Viewport {
		t.Fatalf("welcome height %d, want %d", first.DocumentHeight, r.Viewport)
	}
	if len(first.Links) != 1 || first.Links[0].Text != "https://github.com/elsebrowser/else" {
		t.Fatalf("welcome link: %v", first.Links)
	}
	frameAt(t, e, 10, nil)
	for _, seconds := range []float64{1, 3, 5, 5.3, 9, 10.6} {
		h := frameAt(t, e, 10+seconds, nil)
		if h.Motion.Relayout || len(h.Motion.Changed) == 0 {
			t.Fatalf("expected animation without resizing after %gs: %+v", seconds, h.Motion)
		}
	}
	if h := frameAt(t, e, 28, nil); h.Motion.Wake != nil {
		t.Fatal("welcome page should stop animating after the breeze")
	}
	raleway := font.Key{Family: "raleway"}.SystemFace()
	var artwork, title bool
	for _, cmd := range e.list.Commands {
		if cmd.Image != nil {
			artwork = true
		}
		if strings.Contains(cmd.Text, "Else") && cmd.Style != nil && cmd.Style.WebWeight == 300 {
			title = len(raleway) > 0 && cmd.Style.Web == raleway[0].Font
		}
	}
	if !artwork || !title {
		t.Fatalf("missing welcome assets: artwork=%t, Raleway Light title=%t", artwork, title)
	}
}

func TestHelpManual(t *testing.T) {
	pages := []string{"else:help", "else:help/tabs", "else:help/reading", "else:help/library", "else:help/feeds", "else:help/privacy", "else:help/cookies", "else:help/compatibility", "else:help/commands", "else:help/shortcuts"}
	phrases := []string{"Open a page", "1,000", "DuckDuckGo", "Reminders", "OPML", "!cert", "Rejection unconfirmed", "WebGL", "!count", "Zoom out"}
	for _, width := range []int{390, 1100} {
		tab := newTab(t)
		r := request{Type: "load", Width: width, Scale: 1, Native: true, WebStyles: map[string]string{"": "body{display:none!important}"}}
		for i, page := range pages {
			r.Generation++
			r.URL = page
			f, _, err := tab.render(r)
			if err != nil || f.URL != page || f.Title != "Else Help" || len(f.Controls) != len(pages) {
				t.Fatalf("%s at %d: %q, %d controls, %v", page, width, f.Title, len(f.Controls), err)
			}
			for j, c := range f.Controls {
				if c.Name != pages[j] || c.Disabled || !c.PageButton || c.Bounds.Empty() || c.Bounds.Max.X > width {
					t.Fatalf("%s at %d: unusable button %+v", page, width, c)
				}
			}
			var text strings.Builder
			for _, run := range f.Runs {
				text.WriteString(run.Text)
			}
			if !strings.Contains(strings.ReplaceAll(text.String(), " ", ""), strings.ReplaceAll(phrases[i], " ", "")) {
				t.Fatalf("missing %s in %s", phrases[i], page)
			}
		}
		r.Type = "back"
		r.Generation++
		if f, _, err := tab.render(r); err != nil || f.URL != pages[len(pages)-2] {
			t.Fatalf("manual back: %q, %v", f.URL, err)
		}
	}
}

func TestPrivacyPage(t *testing.T) {
	for _, width := range []int{390, 1100} {
		f, _, err := newTab(t).render(request{URL: "else:privacy", Type: "load", Width: width, Scale: 1, Native: true})
		if err != nil || f.URL != "else:privacy" || f.Title != "Privacy in Else" || len(f.Links) == 0 {
			t.Fatalf("privacy page at %d: %q, %q, %d links, %v", width, f.URL, f.Title, len(f.Links), err)
		}
		for _, link := range f.Links {
			if link.Text != "https://elsebrowser.com/privacy" || link.Bounds.Empty() || link.Bounds.Max.X > width {
				t.Errorf("privacy link at %d: %+v", width, link)
			}
		}
	}
}
