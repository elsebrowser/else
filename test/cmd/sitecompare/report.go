package main

import (
	_ "embed"
	"encoding/json"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/elsebrowser/else/test/pixeldiff"
)

//go:embed report.html
var report string

type result struct {
	JSExtraTime          string `json:",omitempty"`
	stats                *typeStats
	Typography           string `json:",omitempty"`
	Snapshot             string `json:",omitempty"`
	Unscored             string `json:",omitempty"`
	Replay               string `json:",omitempty"`
	AdBlocking           bool
	Captured             time.Time
	URL                  string
	Width, Height, Scale int
	Else, Chrome         capture
	Diff                 string
	Changed              float64
	Saved                bool
}

// templateFuncs lets the pages state the tolerance they were made with.
var templateFuncs = template.FuncMap{"tolerance": func() int { return pixeldiff.Tolerance }}

func writeReport(dir string, tmpl *template.Template, rows []result) error {
	data, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, "results.json"), data, 0644); err != nil {
		return err
	}
	var page strings.Builder
	if err = tmpl.Execute(&page, rows); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "index.html"), []byte(page.String()), 0644)
}

func reviewCandidate(rows []result) bool {
	narrow, wide := false, false
	for _, r := range rows {
		if r.Diff == "" || r.Saved || r.Changed > 1 || r.Else.HTML == "" || r.Else.HTML != r.Chrome.HTML ||
			r.Else.FinalURL == "" || r.Else.FinalURL != r.Chrome.FinalURL || len(r.Else.Failures) > 0 {
			return false
		}
		// Chrome reports at least the viewport height for short pages.
		h := max(r.Else.Height, r.Height)
		if r.Chrome.Height <= 0 || 100*(max(h, r.Chrome.Height)-min(h, r.Chrome.Height)) > r.Chrome.Height {
			return false
		}
		narrow = narrow || r.Width == 390 && r.Height == 844
		wide = wide || r.Width == 1280 && r.Height == 900
	}
	return narrow && wide
}
