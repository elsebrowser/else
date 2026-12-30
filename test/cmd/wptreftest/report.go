package main

import (
	"cmp"
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"strings"
)

type tally struct{ pass, fail, limited, untagged, quirks int }

func (t *tally) add(r result, place standing) {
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

func report(w io.Writer, results []result, place func(name string) standing) {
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
