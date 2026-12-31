package main

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

type tally struct{ pass, fail, limited, untagged, quirks, allPass int }

func (t *tally) add(r result, place standing) {
	if r.Outcome == pass {
		t.allPass++
	}
	switch place {
	case quirks:
		t.quirks++
		return
	case limited:
		if r.Outcome != pass {
			t.limited++
			return
		}
	case untagged:
		t.untagged++
		return
	}
	// A test that ended in an error or could not be run has not passed.
	if r.Outcome == pass {
		t.pass++
	} else {
		t.fail++
	}
}

// The rate includes passing limited tests. Only shared failures count against it.
func (t tally) rate() string {
	all := t.pass + t.fail
	if all == 0 {
		return "-"
	}
	return fmt.Sprintf("%.1f%%", 100*float64(t.pass)/float64(all))
}

// group names the folder below css, or the top-level folder elsewhere.
func group(name string) string {
	parts := strings.Split(name, "/")
	return path.Join(parts[:min(2, len(parts)-1)]...)
}

// otherEncoding is why a page that is not UTF-8 is skipped. Such a test is left
// out of the rate.
const otherEncoding = "not UTF-8"

// nestedScripts is why a test that needs scripts to run in frames within frames
// is skipped. It is left out of the rate too.
const nestedScripts = "needs scripts in nested frames"

// nestedSchemes asks what scheme the innermost of a chain of frames prefers. That
// is tested without scripts in the frames by the engine's TestFrameColorScheme.
const nestedSchemes = "css/css-color-adjust/rendering/dark-color-scheme/color-scheme-iframe-preferred-nested.sub.html"

// prerendering is why a test of pages rendered ahead of a visit is skipped. Only
// Chromium has that, so it is left out of the rate too.
const prerendering = "needs prerendering"

// prerendered fails unless the browser says that it can prerender.
const prerendered = "css/css-view-transitions/navigation/prerender-coop.https.html"

// foreignScripts is why a test that needs the scripts of a document from another
// site to run in a frame or object element is skipped. Those are blocked on purpose, so
// it is left out of the rate too.
const foreignScripts = "needs scripts from another site in a frame or object"

// foreignObject and foreignFrame ask such documents what they can see of themselves.
const (
	foreignObject = "css/css-images/object-fit-svg-cross-origin-intersection-observer.sub.html"
	foreignFrame  = "css/css-images/object-fit-svg-intersection-observer.sub.html"
)

// This zoom test draws its entire frame with a WebGL context.
const webGLFrame = "css/css-viewport/zoom/iframe-zoom-webgl-fills-frame.html"
const needsWebGL = "requires WebGL"

// WPT classifies this paged CSS test as manual despite its match link.
const manualBalancing = "css/css-multicol/moz-multicol3-column-balancing-break-inside-avoid-1.html"
const manualPaged = "manual paged test"

// These multicolumn tests require platform APIs outside column layout.
const (
	drawableSpanner   = "css/css-multicol/spanner-in-inline-filter-005.html"
	needsDrawable     = "requires canvas drawElementImage()"
	customColumns     = "css/css-multicol/with-custom-layout-on-same-element.https.html"
	needsCustomLayout = "requires CSS Layout API (display: layout())"
)

// leftOut is whether a test was skipped for a reason that keeps it out of the rate.
func leftOut(r result) bool {
	return r.Outcome == skipped && (r.Detail == otherEncoding || r.Detail == nestedScripts || r.Detail == prerendering || r.Detail == foreignScripts || r.Detail == needsWebGL || r.Detail == needsDrawable || r.Detail == needsCustomLayout || r.Detail == manualPaged)
}

// failures is set to list the tests that count against the rate.
var failures bool

func counts(results []result, place func(name string) standing) (map[string]*tally, tally, map[string]int) {
	groups, total := map[string]*tally{}, tally{}
	reasons := map[string]int{}
	for _, r := range results {
		g := group(r.Path)
		if groups[g] == nil {
			groups[g] = &tally{}
		}
		standing := place(r.Path)
		if standing != quirks && leftOut(r) {
			standing = limited // not a test of what Else sets out to do
		}
		groups[g].add(r, standing)
		total.add(r, standing)
		if r.Outcome == skipped && standing == shared {
			reasons[r.Detail]++
		}
	}
	return groups, total, reasons
}

func report(w io.Writer, results []result, place func(name string) standing) {
	groups, total, reasons := counts(results, place)
	row := func(name string, t tally) {
		fmt.Fprintf(w, "%-32s %7s %6d %6d %8d %9d %7d\n", name, t.rate(), t.pass, t.fail, t.limited, t.untagged, t.quirks)
	}
	fmt.Fprintf(w, "%-32s %7s %6s %6s %8s %9s %7s\n", "Folder", "Rate", "Pass", "Fail", "Limited", "Untagged", "Quirks")
	for _, name := range slices.Sorted(maps.Keys(groups)) {
		row(name, *groups[name])
	}
	row("Total", total)
	fmt.Fprintln(w, "\nRate includes shared tests and passing limited tests. Fail includes errors and tests that could not run.")
	fmt.Fprintln(w, "Limited counts remaining limited tests. Limited, Untagged and Quirks are excluded from the rate.")
	if failures {
		fmt.Fprintln(w, "\nDid not pass:")
		for _, r := range results {
			if r.Outcome != pass && place(r.Path) == shared && !leftOut(r) {
				fmt.Fprintf(w, "%s %s %s\n", r.Path, r.Outcome, strings.Join(strings.Fields(r.Detail), " "))
			}
		}
	}
	if len(reasons) > 0 {
		fmt.Fprintln(w, "\nCould not run, counted as failures:")
		for _, reason := range slices.SortedFunc(maps.Keys(reasons), func(a, b string) int {
			return cmp.Or(reasons[b]-reasons[a], strings.Compare(a, b))
		}) {
			fmt.Fprintf(w, "%6d %s\n", reasons[reason], reason)
		}
	}
}

// Only an exact pass earns a check, even if rounding would show 100%.
func completion(passed, total int) string {
	if total == 0 {
		return "—"
	}
	if passed == total {
		return "✅ 100%"
	}
	return fmt.Sprintf("%.1f%%", min(99.9, 100*float64(passed)/float64(total)))
}

func scoresheet(results []result, place func(string) standing, reused int) string {
	groups, total, _ := counts(results, place)
	var b strings.Builder
	b.WriteString("## Web Platform Tests\n\n")
	if reused > 0 {
		fmt.Fprintf(&b, "This run tested %d pages and reused %d earlier passes.\n\n", len(results)-reused, reused)
	}
	b.WriteString("Each page or query variant counts once. **All pages** includes failures, skips and errors. **Scored pages** uses the runner’s narrower selection. It counts shared features and passing limited-support tests, excluding untagged pages, quirks mode and designated skips.\n\n")
	b.WriteString("✅ means every page in that column passed. A dash means no pages were scored.\n\n")
	b.WriteString("| Section | All pages | Passed / total | Scored pages | Passed / scored |\n|---|---:|---:|---:|---:|\n")
	row := func(name string, t tally) {
		scored := t.pass + t.fail
		all := scored + t.limited + t.untagged + t.quirks
		fmt.Fprintf(&b, "| %s | %s | %d / %d | %s | %d / %d |\n", name, completion(t.allPass, all), t.allPass, all, completion(t.pass, scored), t.pass, scored)
	}
	row("**Total**", total)
	for _, name := range slices.Sorted(maps.Keys(groups)) {
		row(name, *groups[name])
	}
	return b.String()
}

func writeScoresheet(file, sheet string) error {
	switch path.Ext(file) {
	case ".md":
		return os.WriteFile(file, []byte(sheet), 0644)
	case ".html":
		var b bytes.Buffer
		b.WriteString(`<!doctype html>
<html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Else Browser · Web Platform Tests</title>
<style>
:root{color-scheme:light dark;font:16px/1.5 system-ui}
body{max-width:65rem;margin:2rem auto;padding:0 1rem}
table{width:100%;border-collapse:collapse;white-space:nowrap;font-variant-numeric:tabular-nums}
th,td{padding:.5rem;border-bottom:1px solid #8885}
th{position:sticky;top:0;background:Canvas}
tbody tr:first-child,tr:hover{background:#7892}
</style><body><header>Else Browser</header>
`)
		md := goldmark.New(goldmark.WithExtensions(extension.Table))
		if err := md.Convert([]byte(sheet), &b); err != nil {
			return err
		}
		b.WriteString("</body></html>\n")
		return os.WriteFile(file, b.Bytes(), 0644)
	default:
		return fmt.Errorf("scoresheet must end in .md or .html")
	}
}
