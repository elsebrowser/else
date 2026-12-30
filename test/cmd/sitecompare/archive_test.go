package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLiveArchive(t *testing.T) {
	dir := t.TempDir()
	save := func(name string, rows ...result) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.Mkdir(path, 0755); err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "results.json"), b, 0644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	mobile := result{URL: "https://example.org/", Captured: time.Unix(10, 0), Width: 390, Height: 844, Scale: 1, Changed: 22, Diff: "diff.png"}
	desktop := mobile
	desktop.Width, desktop.Height, desktop.Changed = 1280, 900, 11
	save("20261221-090000-1", mobile, desktop)
	mobile.Captured = time.Unix(20, 0)
	mobile.Changed = 2
	mobile.Else.HTML, mobile.Chrome.HTML = "a", "b"
	failed := mobile
	failed.URL, failed.Diff, failed.Changed = "https://bad.invalid/", "", 0
	failed.Else.Error = "HTTP 403"
	invalid := mobile
	invalid.URL = "https://challenge.invalid/"
	path := save("20261222-090000-1", mobile, failed, invalid)
	if err := os.WriteFile(filepath.Join(path, "unscored.json"), []byte(`{"https://challenge.invalid/":"Challenge"}`), 0644); err != nil {
		t.Fatal(err)
	}
	mobile.Captured = time.Unix(30, 0)
	mobile.Saved = true
	mobile.Changed = 0
	save("20261223-090000-1", mobile)
	if err := writeArchive(dir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "COMPARISONS.md"))
	if err != nil {
		t.Fatal(err)
	}
	offline := mobile
	offline.Saved = false
	offline.Replay = "20261221-090000-1"
	offlineDir := save("20261224-090000-1", offline)
	if err := writeReplayIndex(dir, offlineDir, nil); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(offlineDir, "COMPARISONS.md")); err != nil || !strings.Contains(string(b), "100.00%") {
		t.Fatal("missing offline score", err)
	}
	for i := range 2 {
		if i == 1 {
			if err := writeArchive(dir); err != nil {
				t.Fatal(err)
			}
		}
		if b, err := os.ReadFile(filepath.Join(dir, "COMPARISONS.md")); err != nil || string(b) != string(data) {
			t.Fatal("replay modified live scores", err)
		}
	}
	s := string(data)
	for _, part := range []string{"| 98.00% | 89.00% |", "example.org †", "HTTP 403", "Challenge", "20261221-090000-1/index.html", "| 2 |"} {
		if !strings.Contains(s, part) {
			t.Errorf("missing %q", part)
		}
	}
	for _, part := range []string{"78.00%", "100.00%", "20261223-090000-1"} {
		if strings.Contains(s, part) {
			t.Errorf("unexpected %q", part)
		}
	}
}

func TestArchiveRanksPairedScores(t *testing.T) {
	dir := t.TempDir()
	run := "20261224-100000-1"
	path := filepath.Join(dir, run)
	if err := os.Mkdir(path, 0755); err != nil {
		t.Fatal(err)
	}
	var rows []result
	for _, site := range []struct {
		name            string
		mobile, desktop float64
	}{{"a", 0, 50}, {"b", 10, 10}, {"c", 0, -1}} {
		for _, v := range []struct {
			w, h    int
			changed float64
		}{{390, 844, site.mobile}, {1280, 900, site.desktop}} {
			r := result{URL: "https://" + site.name + ".invalid/", Scale: 1, Width: v.w, Height: v.h, Changed: v.changed, Diff: "diff.png", Else: capture{File: "else.png"}}
			if v.changed < 0 {
				r.Diff = ""
				r.Else.Error = "response body exceeds 4194304 bytes"
			}
			rows = append(rows, r)
		}
	}
	data, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(path, "results.json"), data, 0644); err != nil {
		t.Fatal(err)
	}
	if err = writeArchive(dir); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(dir, "COMPARISONS.md"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	a, b, c := strings.Index(s, "[a.invalid]"), strings.Index(s, "[b.invalid]"), strings.Index(s, "[c.invalid]")
	if !(b >= 0 && b < a && a < c) || !strings.Contains(s, "Document over 4 MiB") || !strings.Contains(s, localLink("Else", dir, run, "else.png")) {
		t.Fatal(s)
	}
}
