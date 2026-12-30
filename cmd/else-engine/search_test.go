package main

import (
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/network/snapshot"
)

const searchURL = "https://www.google.com/search?q=reader+test"

func searchArchive(t *testing.T) []byte {
	t.Helper()
	const page = `<!doctype html><title>Search</title>
 <section class="CKgc1d"><div role="heading">AI Overview</div><div class="n6owBd">OverviewOnly <a href="https://source.example/">Source</a></div><ol><li>First step</li></ol></section>
 <div id="rso">
 <div data-text-ad><a href="https://ads.example/"><h3>AdOnly</h3></a></div>
 <div class="MjjYud"><div class="tF2Cxc"><a href="https://result.example/page?a=1&amp;b=2"><h3>ResultOnly</h3><span class="VuuXrf">OriginalSite</span></a>
 <div class="VwiC3b">Description <b>continued</b> to the end.</div></div></div></div>`
	rec := snapshot.Record()
	req, err := http.NewRequest("GET", searchURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := rec.Wrap("Document", scriptResponse{"text/html", page}).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.Copy(io.Discard, resp.Body); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	data, err := rec.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSupervisedSearchReader(t *testing.T) {
	tab := newTab(t)
	for _, req := range []request{{Type: "snapshotChunk", Snapshot: searchArchive(t)}, {Type: "snapshotStart", Action: "replay"}} {
		if h := tab.exchange(req).header; h.Type != req.Type {
			t.Fatal(h.Text)
		}
	}
	r := request{Type: "layout", Native: true, Initial: true, Width: 690, Viewport: 700, Scale: 1, URL: searchURL}
	load := func(format string, ai bool) event {
		t.Helper()
		r.Generation++
		r.RequestID++
		r.Format = format
		r.ReaderAI = ai
		h := tab.exchange(r).header
		if h.Type != "layout" || h.URL != searchURL || h.Back || h.Forward || !slices.Equal(h.Formats, []string{"HTML", "MD", "TXT"}) {
			t.Fatalf("load %q: %s %s %s %v", format, h.Type, h.Text, h.URL, h.Formats)
		}
		return h
	}
	load("", false)
	for _, ai := range []bool{false, true, false} {
		h := load("MD", ai)
		if len(h.Controls) != 2 || h.Controls[0].Name != "readerResults" || h.Controls[1].Name != "readerAI" {
			t.Fatalf("tabs: %+v", h.Controls)
		}
		for _, c := range h.Controls {
			if c.Disabled || c.Bounds.Empty() || !c.PageButton {
				t.Errorf("unusable tab %+v", c)
			}
		}
		var text strings.Builder
		for _, run := range h.Runs {
			text.WriteString(run.Text)
		}
		got := text.String()
		if strings.Contains(got, "AdOnly") || strings.Contains(got, "OverviewOnly") != ai || strings.Contains(got, "ResultOnly") == ai || strings.Contains(got, "continued") == ai {
			t.Fatal(got)
		}
		want := "https://result.example/page?a=1&b=2"
		if ai {
			want = "https://source.example/"
		}
		if len(h.Links) == 0 || h.Links[0].Text != want {
			t.Fatal(h.Links)
		}
	}
	load("TXT", false)
	r.ReaderCSS = new("h3 { display: none }")
	if h := load("MD", false); len(h.Links) != 1 || h.Links[0].Text != "https://result.example/page?a=1&b=2" {
		t.Fatal("expected only the domain link after hiding the heading")
	}
	load("HTML", false)
}

func TestSupervisedNativeSearchReader(t *testing.T) {
	if os.Getenv("ELSE_SUPERVISED") == "" {
		t.Skip("requires supervised app")
	}
	nativeFixture(t, "--search-fixture", base64.StdEncoding.EncodeToString(searchArchive(t)))
}
