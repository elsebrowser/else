package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/elsebrowser/else/test/pixeldiff"
)

// Keep the latest observation for each viewport independently so a partial
// rerun cannot erase the other viewport or hide a failed attempt.
type observation struct {
	result
	run, reason string
}

func (o observation) scored() bool {
	return o.run != "" && o.reason == "" && o.Diff != "" && o.Else.Error == "" && o.Chrome.Error == ""
}

type siteHistory struct {
	mobile, desktop observation
	runs            []string
}

// Missing or rejected captures must not contribute a zero-difference result.
func (h *siteHistory) rank() float64 {
	if !h.mobile.scored() || !h.desktop.scored() {
		return -1
	}
	return (h.mobile.Similarity() + h.desktop.Similarity()) / 2
}

func cell(o observation) string {
	if o.run == "" {
		return "—"
	}
	if o.scored() {
		return fmt.Sprintf("%.2f%%", o.Similarity())
	}
	label := o.reason
	if label == "" {
		label = "Incomplete"
		switch {
		case strings.Contains(o.Else.Error, "HTTP 403"):
			label = "HTTP 403"
		case strings.Contains(o.Else.Error, "response body exceeds"):
			label = "Document over limit"
			var limit int64
			if _, err := fmt.Sscanf(o.Else.Error, "response body exceeds %d bytes", &limit); err == nil && limit > 0 && limit%(1<<20) == 0 {
				label = fmt.Sprintf("Document over %d MiB", limit>>20)
			}
		case strings.Contains(o.Chrome.Error, "HTTP 429"):
			label = "Chrome HTTP 429"
		case strings.Contains(o.Chrome.Error, "font readiness"):
			label = "Chrome font error"
		}
	}
	return label
}

// Local Markdown previews can lack a base URL for resolving relative paths.
func localLink(label, dir, run, file string) string {
	path := filepath.ToSlash(filepath.Join(dir, run, file))
	return "[" + label + "](" + strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29", "#", "%23").Replace(path) + ")"
}

func screenshots(dir string, o observation) string {
	var links []string
	for _, f := range []struct{ label, file string }{{"Else", o.Else.File}, {"Chrome", o.Chrome.File}, {"Diff", o.Diff}} {
		if filepath.IsLocal(f.file) && filepath.Base(f.file) == f.file && strings.HasSuffix(f.file, ".png") {
			links = append(links, localLink(f.label, dir, o.run, f.file))
		}
	}
	if len(links) == 0 {
		return "—"
	}
	return strings.Join(links, " · ")
}

func writeArchive(dir string) error { return writeIndex(dir, "") }

// Only show the requested replay. Mixing recordings would compare different baselines.
func writeIndex(dir, replay string) error {
	var scripted bool
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	sites := map[string]*siteHistory{}
	for _, entry := range entries {
		name := entry.Name()
		if replay != "" && name != replay {
			continue
		}
		if !entry.IsDir() || len(name) < 17 || name[15] != '-' || strings.Trim(name[16:], "0123456789") != "" {
			continue
		}
		if _, err := time.Parse("20060102-150405", name[:15]); err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name, "results.json"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		var rows []result
		if err := json.Unmarshal(data, &rows); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		// Manual review can identify a challenge or unrelated response even
		// when both captures succeeded. Exclusions apply to this run alone.
		reasons := map[string]string{}
		if b, err := os.ReadFile(filepath.Join(dir, name, "unscored.json")); err == nil {
			if err := json.Unmarshal(b, &reasons); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		for _, r := range rows {
			if r.Saved || (r.Replay != "") != (replay != "") {
				continue
			}
			scripted = scripted || r.Else.Scripted
			h := sites[r.URL]
			if h == nil {
				h = &siteHistory{}
				sites[r.URL] = h
			}
			if len(h.runs) == 0 || h.runs[len(h.runs)-1] != name {
				h.runs = append(h.runs, name)
			}
			if r.Scale != 1 || r.AdBlocking {
				continue
			}
			var dst *observation
			switch {
			case r.Width == 390 && r.Height == 844:
				dst = &h.mobile
			case r.Width == 1280 && r.Height == 900:
				dst = &h.desktop
			default:
				continue
			}
			if dst.run == "" || r.Captured.After(dst.Captured) {
				*dst = observation{r, name, cmp.Or(reasons[r.URL], r.Unscored)}
			}
		}
	}
	var b strings.Builder
	if replay != "" {
		b.WriteString(`# Offline website comparisons

Else rendered the recorded responses against Chrome screenshots. Scores cover the visible viewport at 1×. † marks different HTML at capture time. Missing inputs are unscored. HAR scores are estimates because exports can omit assets.

| Website | Mobile · 390 × 844 | Desktop · 1280 × 900 | Replay date (UTC) | Runs |
| --- | ---: | ---: | --- | ---: |
`)
	} else if scripted {
		b.WriteString(`# JavaScript website recordings

Else recorded anonymous responses and Chrome replayed them offline. Missing scripts and other resources may affect the scores.

| Website | Mobile · 390 × 844 | Desktop · 1280 × 900 | Recorded (UTC) | Runs |
| --- | ---: | ---: | --- | ---: |
`)
	} else {
		b.WriteString(`# Live website comparisons

Sites are ranked by the average of mobile and desktop similarity, highest first. Sites without both scores appear last.

Scores show the latest live comparison with Chrome for each viewport at 1× with JavaScript and ad blocking off. † marks sites where the browsers received different HTML in at least one viewport. Screenshot links appear below the table.

A pixel matches when each colour channel differs by at most ` + fmt.Sprint(pixeldiff.Tolerance) + ` out of 255. Scores cover the visible viewport. A failed capture or a page flagged during review has no score.

| Website | Mobile · 390 × 844 | Desktop · 1280 × 900 | Latest check (UTC) | Live runs |
| --- | ---: | ---: | --- | ---: |
`)
	}
	var history, images strings.Builder
	images.WriteString("\n## Latest screenshots\n\n| Website | Mobile | Desktop |\n| --- | --- | --- |\n")
	addresses := slices.Sorted(maps.Keys(sites))
	slices.SortStableFunc(addresses, func(a, b string) int {
		if order := cmp.Compare(sites[b].rank(), sites[a].rank()); order != 0 {
			return order
		}
		return strings.Compare(siteName(a), siteName(b))
	})
	for _, address := range addresses {
		h := sites[address]
		label := strings.ReplaceAll(siteName(address), "|", "&#124;")
		if h.mobile.Else.Scripted || h.desktop.Else.Scripted {
			label += " · JS enabled"
			if h.mobile.Else.ScriptMisses+h.desktop.Else.ScriptMisses+h.mobile.Chrome.ScriptMisses+h.desktop.Chrome.ScriptMisses > 0 {
				label += " (missing scripts)"
			}
		} else if h.mobile.Chrome.Scripted || h.desktop.Chrome.Scripted {
			label += " · Chrome JS enabled"
		}
		for _, o := range []observation{h.mobile, h.desktop} {
			if o.scored() && o.Else.HTML != "" && o.Chrome.HTML != "" && o.Else.HTML != o.Chrome.HTML {
				label += " †"
				break
			}
		}
		date := "—"
		if h.mobile.run != "" || h.desktop.run != "" {
			latest := h.mobile.Captured
			if h.desktop.Captured.After(latest) {
				latest = h.desktop.Captured
			}
			date = latest.UTC().Format("02 Jan 2006")
		}
		target := strings.NewReplacer("|", "%7C", "(", "%28", ")", "%29").Replace(address)
		fmt.Fprintf(&images, "| %s | %s | %s |\n", label, screenshots(dir, h.mobile), screenshots(dir, h.desktop))
		fmt.Fprintf(&b, "| [%s](%s) | %s | %s | %s | %d |\n", label, target, cell(h.mobile), cell(h.desktop), date, len(h.runs))
		fmt.Fprintf(&history, "\n- **%s**", label)
		for _, run := range slices.Backward(h.runs) {
			stamp, _ := time.Parse("20060102-150405", run[:15])
			fmt.Fprint(&history, " ", localLink(stamp.Format("2006-01-02 15:04:05"), dir, run, "index.html"))
		}
		history.WriteByte('\n')
	}
	b.WriteString(images.String())
	if replay != "" {
		b.WriteString("\n## Offline reports\n")
	} else {
		b.WriteString("\n## All live runs\n\nNewest first for each URL, including earlier settings and incomplete attempts. Saved-reference tests are excluded. Run times use the archive directory names.\n")
	}
	b.WriteString(history.String())
	if replay != "" {
		if err := os.WriteFile(filepath.Join(dir, replay, "COMPARISONS.md"), []byte(b.String()), 0644); err != nil {
			return err
		}
		// Never replace a live index, even under a custom -out path.
		if current, err := os.ReadFile(filepath.Join(dir, "COMPARISONS.md")); err == nil && !strings.HasPrefix(string(current), "# Offline website comparisons") {
			return nil
		}
	}
	return os.WriteFile(filepath.Join(dir, "COMPARISONS.md"), []byte(b.String()), 0644)
}
