package main

import (
	_ "embed"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// featureList says whether every mainstream browser has each web feature.
// To renew it, take data.json from the web-features package and write each
// feature's name and its baseline status: widely for high, newly for low and
// limited for false. A feature that moved takes the status of where it went.
//
//go:embed features.txt
var featureList string

// standing is how a test stands against what every mainstream browser does.
type standing int

const (
	// shared tests are of features that every mainstream browser has, which
	// are the ones a page can rely on and the ones the rate is out of.
	shared standing = iota
	// limited tests are of features that only some browsers have, or that no
	// specification has settled.
	limited
	// untagged tests are of features that nothing names.
	untagged
	// quirks tests require legacy document layout.
	quirks
)

// features tells which tests are of features that every browser has, from
// the WEB_FEATURES.yml files that name the features of the tests beside them.
type features struct {
	root     string
	everyone map[string]bool     // by feature, whether every browser has it
	rules    map[string][]tagged // by folder
}

// tagged is a rule of a WEB_FEATURES.yml file: the tests whose names match
// the pattern are of these features.
type tagged struct {
	pattern  string
	features []string
}

func newFeatures(root string) *features {
	f := &features{root: root, everyone: map[string]bool{}, rules: map[string][]tagged{}}
	for line := range strings.Lines(featureList) {
		if name, status, ok := strings.Cut(strings.TrimSpace(line), " "); ok && !strings.HasPrefix(line, "#") {
			f.everyone[name] = status != "limited"
		}
	}
	return f
}

var taggedRule = regexp.MustCompile(`^(?:\? )?"?(.+?)"?\s*:\s+(?:&(\w+)\s+)?(\[.*\]|\*\w+)$`)

// in reads the rules of a folder, once.
func (f *features) in(dir string) []tagged {
	if rules, known := f.rules[dir]; known {
		return rules
	}
	var rules []tagged
	body, _ := os.ReadFile(filepath.Join(f.root, filepath.FromSlash(dir), "WEB_FEATURES.yml"))
	// A rule can run over several lines, and can name its list for later
	// rules to use again.
	var entries []string
	for line := range strings.Lines(string(body)) {
		line, _, _ = strings.Cut(strings.TrimRight(line, "\r\n"), " #")
		switch {
		case strings.HasPrefix(line, "- "):
			entries = append(entries, line[2:])
		case len(entries) > 0 && strings.HasPrefix(line, " "):
			entries[len(entries)-1] += " " + strings.TrimSpace(line)
		}
	}
	named := map[string][]string{}
	for _, entry := range entries {
		m := taggedRule.FindStringSubmatch(strings.TrimSpace(entry))
		if m == nil {
			continue
		}
		var list []string
		if name, again := strings.CutPrefix(m[3], "*"); again {
			list = named[name]
		} else {
			for _, name := range strings.Split(strings.Trim(m[3], "[]"), ",") {
				if name = strings.Trim(strings.TrimSpace(name), `"'`); name != "" {
					list = append(list, name)
				}
			}
			if m[2] != "" {
				named[m[2]] = list
			}
		}
		rules = append(rules, tagged{m[1], list})
	}
	f.rules[dir] = rules
	return rules
}

// of lists the features a test is of. A rule is for the tests of its own
// folder, and one for ** is for those of the folders inside it too.
func (f *features) of(name string) []string {
	var found []string
	name, _, _ = strings.Cut(name, "?")
	if source := sourceOf(name); source != "" {
		if _, err := os.Stat(filepath.Join(f.root, filepath.FromSlash(name))); err != nil {
			name = source // the rules name the script that the page is made for
		}
	}
	// No file names this feature of the tests yet.
	if strings.HasPrefix(name, "css/css-flexbox/balance/") {
		found = append(found, "flexbox-flex-wrap-balance")
	}
	dir, base := path.Split(name)
	dir = strings.TrimSuffix(dir, "/")
	for _, rule := range f.in(dir) {
		if ok, _ := path.Match(rule.pattern, base); ok || rule.pattern == "**" {
			found = append(found, rule.features...)
		}
	}
	for dir != "" && dir != "." {
		dir = path.Dir(dir)
		for _, rule := range f.in(dir) {
			if rule.pattern == "**" {
				found = append(found, rule.features...)
			}
		}
	}
	return found
}

// This page explicitly asserts document.compatMode == "BackCompat"
// but has neither a quirks filename nor a quirks doctype.
const quirksAspectRatio = "css/css-position/position-relative-aspect-ratio-002.html"

var quirksName = regexp.MustCompile(`(^|[-_./])quirks?([-_./]|$)`)

// A missing doctype alone is common in ordinary tests. Require an explicit
// quirks doctype or a named quirks test without a standards doctype.
func (f *features) quirksTest(name string) bool {
	name, _, _ = strings.Cut(name, "?")
	if name == quirksAspectRatio {
		return true
	}
	if path.Ext(name) != ".html" && path.Ext(name) != ".htm" || !filepath.IsLocal(name) {
		return false
	}
	named := quirksName.MatchString(name) && !strings.Contains(name, "no-quirks") && !strings.Contains(name, "limited-quirks")
	file, err := os.Open(filepath.Join(f.root, filepath.FromSlash(name)))
	if err != nil {
		return named
	}
	defer file.Close()
	z := html.NewTokenizer(io.LimitReader(file, 4096))
	for {
		switch z.Next() {
		case html.CommentToken:
			continue
		case html.TextToken:
			if strings.TrimSpace(strings.TrimPrefix(string(z.Text()), "\ufeff")) == "" {
				continue
			}
		case html.DoctypeToken:
			return strings.EqualFold(strings.TrimSpace(string(z.Text())), "quirks")
		}
		return named
	}
}

// standing places a test. One test can be of several features, and it takes
// every one of them for a browser to pass it.
func (f *features) standing(name string) standing {
	if f.quirksTest(name) {
		return quirks
	}
	if strings.Contains(name, ".tentative.") || strings.Contains(name, "/tentative/") {
		return limited
	}
	// This wants an item that can't shrink to count at its narrowest, where
	// flex-container-min-content-001 and intrinsic-size/row-use-cases-001
	// want such an item to keep the width of its unwrapped lines.
	if name == "css/css-flexbox/gap-015.html" {
		return limited
	}
	// A third of this is of interfaces for the features, variations and
	// palettes of a font, which no mainstream browser has.
	if name == "css/css-font-loading/idlharness.https.html" {
		return limited
	}
	// No mainstream browser reports all of a frame's listener errors to the
	// frame, as this wants.
	if name == "dom/events/EventListener-handleEvent-cross-realm.html" {
		return limited
	}
	// This wants no line breaks in a ruby without annotations. Only Firefox
	// does that.
	if name == "css/css-overflow/text-overflow-ruby.html" {
		return limited
	}
	// This compares a frame of a video, and there is no decoder here.
	if name == "css/css-overflow/overflow-video.html" {
		return limited
	}
	// This wants a bottom margin to pass through a parent with a greatest
	// height, where max-height-separates-margin wants it kept inside.
	if name == "css/CSS2/margin-padding-clear/margin-collapse-038.xht" {
		return limited
	}
	// This needs layout worklets, which no mainstream browser has.
	if name == "css/css-conditional/container-queries/custom-layout-container-001.https.html" {
		return limited
	}
	// This wants a filter to draw a piece of the page, with HTML in it, through
	// feImage. Only Chromium browsers pass it.
	if name == "css/css-contain/content-visibility/content-visibility-svg-gradient-unlock.html" {
		return limited
	}
	// This needs anchored container queries and the boxes of ::scroll-marker.
	// Only a preview of Chrome passes it.
	if name == "css/css-contain/content-visibility/content-visibility-containment-eligibility.html" {
		return limited
	}
	// This wants messages from a frame of another site, which is kept apart
	// from the page here. Only Chromium browsers are known to pass it.
	if name == "css/css-contain/content-visibility/content-visibility-auto-in-cross-origin-iframe.sub.html" {
		return limited
	}
	// This wants CSS.supports to say that scroll markers and buttons are there,
	// and none show here. No stable browser passes all of it.
	if name == "css/css-shadow/slotted-parsing.html" {
		return limited
	}
	// This wants a view transition of one element, which only Chromium
	// browsers have.
	if name == "css/css-masking/clip-path/animations/clip-path-animation-view-transition-mixed-change.html" {
		return limited
	}
	// These want clips that cover a box to leave its rounded edges alone, and
	// one also needs corner-shape. No stable browser passes either.
	if name == "css/css-masking/clip-path/clip-path-fractional-position-003.html" || name == "css/css-masking/clip-path/clip-path-fractional-position-004.html" {
		return limited
	}
	// These run the checks of another test again in a service worker, which
	// there isn't one of here.
	if strings.HasPrefix(name, "css/css-typed-om/") && strings.HasSuffix(name, ".any.serviceworker.html") {
		return limited
	}
	// This wants descriptors of @font-face for the size of a font, its named
	// instances and its raised letters, which no mainstream browser has.
	if name == "css/css-fonts/idlharness.html" {
		return limited
	}
	// These want text to be hidden for a time while its font loads, where it is
	// shown in another font here. No stable browser passes the first, and only
	// Firefox passes the second.
	if name == "css/css-fonts/font-display/font-display.html" || name == "css/css-fonts/font-display/font-display-preload.html" {
		return limited
	}
	// This wants Urdu in Apple's Nastaliq font, which can't be written without
	// contextual substitutions. Only Safari passes it.
	if name == "css/css-fonts/system-ui-ur-vs-ar.html" {
		return limited
	}
	// This wants what a negative perspective pushes out to be scrolled to. No
	// mainstream browser passes it.
	if name == "css/css-transforms/overflow-perspective-negative-rate-001.html" {
		return limited
	}
	// These want an SVG element to give its shapes perspective, and a click to
	// land on a back that is hidden. Only Firefox passes them.
	if name == "css/css-transforms/perspective-svg-child-001.html" || name == "css/css-transforms/preserve3d-backface-hit-test-2.html" {
		return limited
	}
	// This looks for points through eight nested spaces. Only Chromium
	// browsers find all of them.
	if name == "css/css-transforms/3d-point-mapping-deep.html" {
		return limited
	}
	// This is for a person to look at.
	if name == "css/css-transforms/css-transform-scale-001-manual.html" {
		return limited
	}
	// This wants text to break in a place that the specification leaves open.
	// No mainstream browser passes it.
	if name == "css/css-text/overflow-wrap/overflow-wrap-normal-keep-all-001.html" {
		return limited
	}
	// These stop a line of Chinese or Japanese from starting with a sign such as
	// €, № or ￥. No mainstream browser does, and line-break-normal-018.xht and
	// line-break-strict-018.xht, which they all pass, want the opposite.
	switch name {
	case "css/css-text/i18n/ja/css-text-line-break-ja-pr-normal.html", "css/css-text/i18n/ja/css-text-line-break-ja-pr-strict.html",
		"css/css-text/i18n/zh/css-text-line-break-zh-pr-normal.html", "css/css-text/i18n/zh/css-text-line-break-zh-pr-strict.html":
		return limited
	}
	// This wants an underline to stop before the letter spacing at the end of a
	// span, which goes outside the span here. No mainstream browser has
	// text-decoration-skip-spaces, so none passes it.
	if name == "css/css-text-decor/text-decoration-skip-spaces-005.html" {
		return limited
	}
	if classicBars[name] {
		return limited
	}
	place := untagged
	for _, feature := range f.of(name) {
		everyone, known := f.everyone[feature]
		switch {
		case known && !everyone:
			return limited
		case known:
			place = shared
		}
	}
	return place
}

// classicBars are the tests that need scrollbars to take space from the page.
// Ours float over it on purpose, as they do on macOS with a trackpad.
var classicBars = map[string]bool{
	"css/css-contain/contain-size-flexbox-002.html":                     true,
	"css/css-contain/contain-size-grid-003.html":                        true,
	"css/css-overflow/scrollbar-gutter-001.html":                        true,
	"css/css-overflow/scrollbar-gutter-dynamic-001.html":                true,
	"css/css-overflow/scrollbar-gutter-propagation-001.html":            true,
	"css/css-overflow/scrollbar-gutter-propagation-002.html":            true,
	"css/css-overflow/scrollbar-gutter-propagation-003.html":            true,
	"css/css-overflow/scrollbar-gutter-propagation-007.html":            true,
	"css/css-overflow/scrollbar-gutter-root-both-edges.html":            true,
	"css/css-overflow/scrollbar-gutter-rtl-001.html":                    true,
	"css/css-overflow/scrollbar-gutter-vertical-lr-001.html":            true,
	"css/css-overflow/scrollbar-gutter-vertical-rl-001.html":            true,
	"css/css-scrollbars/scrollbar-color-002.html":                       true,
	"css/css-scrollbars/scrollbar-color-003.html":                       true,
	"css/css-scrollbars/scrollbar-color-004.html":                       true,
	"css/css-scrollbars/scrollbar-color-005.html":                       true,
	"css/css-scrollbars/scrollbar-width-001.html":                       true,
	"css/css-scrollbars/scrollbar-width-002.html":                       true,
	"css/css-scrollbars/scrollbar-width-003.html":                       true,
	"css/css-scrollbars/scrollbar-width-004.html":                       true,
	"css/css-scrollbars/scrollbar-width-005.html":                       true,
	"css/css-scrollbars/scrollbar-width-006.html":                       true,
	"css/css-scrollbars/scrollbar-width-008.html":                       true,
	"css/css-scrollbars/scrollbar-width-009.html":                       true,
	"css/css-scrollbars/scrollbar-width-011.html":                       true,
	"css/css-scrollbars/scrollbar-width-013.html":                       true,
	"css/css-scrollbars/scrollbar-width-015.html":                       true,
	"css/css-scrollbars/scrollbar-width-016.html":                       true,
	"css/css-values/viewport-units-scrollbars-auto-vhw-001.html":        true,
	"css/css-values/viewport-units-scrollbars-compute.html":             true,
	"css/css-values/viewport-units-scrollbars-root-properties-001.html": true,
}
