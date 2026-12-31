package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/test/pixeldiff"
)

const square = `<style>body{margin:0} div{width:50px;height:50px;background:%}</style><div></div>`

func box(colour, head string) string { return head + strings.ReplaceAll(square, "%", colour) }

func TestRun(t *testing.T) {
	root := fstest.MapFS{}
	add := func(name, body string) { root[name] = &fstest.MapFile{Data: []byte(body)} }
	add("css/old-ref.html", "<meta charset=big5>")
	add("css/http-crash.html.headers", "Content-Type: text/html; charset=Shift_JIS")
	add("css/override-crash.html.headers", "Content-Type: text/html; charset=utf-8")
	add("css/bom-crash.html.headers", "Content-Type: text/html; charset=windows-1252")
	add("css/green-ref.html", box("green", ""))
	add("css/red-ref.html", box("red", ""))
	add("css/near-ref.html", box("#008100", ""))
	add("css/chain-ref.html", box("green", `<link rel=match href=green-ref.html>`))
	add("css/broken-chain-ref.html", box("green", `<link rel=match href=red-ref.html>`))
	add("css/script-ref.html", box("green", `<script>x()</script>`))
	add("css/opposite.html", box("red", `<link rel=mismatch href=pair.html>`))
	add("css/twin.html", box("green", `<link rel=match href=peer.html>`))
	add("css/strict.html", box("#008100", `<link rel=match href=loose.html>`))
	add("css/loop.html", box("green", `<link rel=match href=loop.html>`))
	add("css/support/green.css", "body{margin:0} div{width:50px;height:50px;background:green}")
	add("css/support/legacy.css", "\x00p\x00{\x00}")
	add("css/support/latin.css", "@charset \"windows-1252\";")
	add("css/frame.html", `<script></script>`)

	const xhtml = `<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN" "x"><html xmlns="http://www.w3.org/1999/xhtml">
<head><link rel="match" href="green-ref.html"/><style><![CDATA[body,p{margin:0} p > div{width:50px;height:50px;background:green}]]></style></head>
<body><p><div/></p></body></html>`

	for _, tc := range []struct {
		name, body string
		want       outcome
		detail     string
	}{
		{"legacy-sheet-crash.html", `<link rel=stylesheet href="support/legacy.css" charset="UTF-16BE">`, skipped, otherEncoding},
		{"latin-sheet-crash.html", `<link rel=stylesheet href="support/latin.css">`, skipped, otherEncoding},
		{"legacy.xht", `<?xml version="1.0" encoding = "windows-1252"?><html/>`, skipped, otherEncoding},
		{"alternative.html", box("green", `<link rel=match href=old-ref.html><link rel=match href=green-ref.html>`), pass, ""},
		{"legacy.html", `<meta charset="ISO-8859-8"><script src="/resources/testharness.js"></script>`, skipped, otherEncoding},
		{"pragma.htm", `<meta content="text/html; charset=windows-1252" http-equiv=Content-Type>`, skipped, otherEncoding},
		{"bytes.html", "<p>\xe9", skipped, otherEncoding},
		{"http-crash.html", "<meta charset=utf-8>", skipped, otherEncoding},
		{"override-crash.html", "<meta charset=shift_jis>", pass, ""},
		{"bom-crash.html", "\uFEFF<meta charset=big5>", pass, ""},
		{"alias-crash.html", "<meta charset=utf8><meta charset=big5>", pass, ""},
		{"sample-crash.html", "<!-- <meta charset=big5> --><template><meta charset=big5></template>", pass, ""},
		{"reference.html", `<link rel=match href=old-ref.html>`, skipped, otherEncoding},
		{"crashtests/resize.html", box("green", ""), pass, ""},
		{"resize-crash.html", box("green", ""), pass, ""},
		{"script-crash.html", box("green", "<script>x()</script>"), skipped, "needs JavaScript"},
		{"viewport.html", box("red", `<link rel=match href=green-ref.html><meta name="viewport" content="width = 420, height=320"><style>@media(width:420px) and (height:320px){div{background:green!important}}</style>`), pass, ""},
		{"match.html", box("green", `<link rel=match href=green-ref.html>`), pass, ""},
		{"absolute.html", box("green", `<link rel=match href=/css/green-ref.html>`), pass, ""},
		{"differs.html", box("red", `<link rel=match href=green-ref.html>`), fail, "2500 pixels differ by up to 255 from green-ref.html"},
		{"mismatch.html", box("red", `<link rel=mismatch href=green-ref.html>`), pass, ""},
		{"same.html", box("green", `<link rel=mismatch href=green-ref.html>`), fail, "matches green-ref.html"},
		{"either.html", box("green", `<link rel=match href=red-ref.html><link rel=match href=green-ref.html>`), pass, ""},
		{"both.html", box("green", `<link rel=match href=green-ref.html><link rel=mismatch href=chain-ref.html>`), fail, "matches chain-ref.html"},
		{"chain.html", box("green", `<link rel=match href=chain-ref.html>`), pass, ""},
		{"broken-chain.html", box("green", `<link rel=match href=broken-chain-ref.html>`), fail, "2500 pixels differ by up to 255 from red-ref.html"},
		{"pair.html", box("green", `<link rel=mismatch href=opposite.html>`), pass, ""},
		{"peer.html", box("green", `<link rel=match href=twin.html>`), pass, ""},
		{"loose.html", box("green", `<link rel=match href=strict.html><meta name=fuzzy content="0-1;0-2500">`), fail, "2500 pixels differ by up to 1 from loose.html"},
		{"loop.html", box("green", `<link rel=match href=loop.html>`), skipped, "circular reference"},
		{"near.html", box("green", `<link rel=match href=near-ref.html>`), fail, "2500 pixels differ by up to 1 from near-ref.html"},
		{"fuzzy.html", box("green", `<link rel=match href=near-ref.html><meta name=fuzzy content="0-1;0-2500">`), pass, ""},
		{"too-fuzzy.html", box("green", `<link rel=match href=near-ref.html><meta name=fuzzy content="0-1;0-2499">`), fail, "2500 pixels differ by up to 1 from near-ref.html"},
		{"sheet.html", `<link rel=match href=green-ref.html><link rel=stylesheet href=support/green.css><div></div>`, pass, ""},
		{"xhtml.xht", xhtml, pass, ""},
		{"malformed.xht", "<html><p></html>", skipped, "invalid XHTML"},
		{"script.html", box("green", `<link rel=match href=green-ref.html><script>x()</script>`), skipped, "needs JavaScript"},
		{"empty-script.html", box("green", `<link rel=match href=green-ref.html><script></script>`), pass, ""},
		{"handler.html", box("green", `<link rel=match href=green-ref.html><body onload="x()">`), skipped, "needs JavaScript"},
		{"frame-script.html", box("green", `<link rel=match href=green-ref.html><iframe src=frame.html></iframe>`), skipped, "needs JavaScript in a frame"},
		{"script-reference.html", box("green", `<link rel=match href=script-ref.html>`), skipped, "reference: needs JavaScript"},
		{"missing.html", box("green", `<link rel=match href=none.html>`), skipped, "reference: missing file"},
		{"template.sub.html", box("green", `<link rel=match href=green-ref.html>{{host}}`), skipped, "needs server substitution"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			add("css/"+tc.name, tc.body)
			r := &runner{root: root, timeout: time.Minute}
			got := r.run("css/" + tc.name)
			if got == nil {
				t.Fatal("not a reftest")
			}
			if got.Outcome != tc.want || got.Detail != tc.detail {
				t.Errorf("got %s %q, want %s %q", got.Outcome, got.Detail, tc.want, tc.detail)
			}
		})
	}
	add("css/plain.html", "<script></script>")
	r := &runner{root: root, timeout: time.Minute}
	if got := r.run("css/plain.html"); got != nil {
		t.Errorf("page without references: %+v", got)
	}
}

func TestTableSpanResourceLimit(t *testing.T) {
	const dir = "html/semantics/tabular-data/processing-model-1/"
	root := fstest.MapFS{}
	for _, name := range []string{"span-limits.html", "col-span-limits.html"} {
		root[dir+name] = &fstest.MapFile{Data: []byte(`<link rel=match href=ref.html>`)}
	}
	root[dir+"ref.html"] = &fstest.MapFile{}
	r := runner{root: root, timeout: time.Minute}
	want := pass
	if html.MaxNodes == 100_000 {
		want = skipped
	}
	if got := r.run(dir + "span-limits.html"); got == nil || got.Outcome != want || want == skipped && got.Detail != "resource limit: rowspan tables exceed 100000 DOM nodes" {
		t.Errorf("row span test: %+v", got)
	}
	if got := r.run(dir + "col-span-limits.html"); got == nil || got.Outcome != pass {
		t.Errorf("column span test: %+v", got)
	}
}

// TestScripts needs the worker: ELSE_JS=$PWD/bin/test/wpt/else-js go test ./test/cmd/wptreftest
func TestScripts(t *testing.T) {
	worker := os.Getenv("ELSE_JS")
	if worker == "" {
		t.Skip("set ELSE_JS to the else-js worker to run scripted pages")
	}
	t.Run("scripted reference", func(t *testing.T) {
		root := fstest.MapFS{"ref.html": {Data: []byte(box("green", "<script>1</script>"))}}
		r := runner{root: root, worker: worker}
		_, a, err := r.reference(t.Context(), "ref.html")
		if err != nil {
			t.Fatal(err)
		}
		_, b, err := r.reference(t.Context(), "ref.html")
		if err != nil || a == b {
			t.Fatalf("scripted reference was not rerendered: %v", err)
		}
	})
	const harness = `<script src=/resources/testharness.js></script><script src=/resources/testharnessreport.js></script>`
	// The smallest harness that reports through the completion callback.
	const fake = `let done = [], results = [];
function setup() {}
function add_completion_callback(f) { done.push(f); }
function test(f, name) { try { f(); results.push({name, status: 0}); } catch (e) { results.push({name, status: 1, message: String(e)}); } }
window.addEventListener("load", () => done.forEach(f => f(results, {status: 0})));`
	root := fstest.MapFS{}
	add := func(name, body string) { root[name] = &fstest.MapFile{Data: []byte(body)} }
	add("resources/testharness.js", fake)
	add("css/green-ref.html", box("green", ""))
	add("css/child-ref.html", `<iframe width=210 srcdoc="<body style='background:green'>"></iframe>`)
	add("css/child.html", `<body style="background:red"><script>if(innerWidth===210)document.body.style.background="green"</script>`)
	add("css/support/paint.js", `document.querySelector("div").style.background = "green";`)
	for _, tc := range []struct {
		name, body string
		want       outcome
		detail     string
	}{
		{"frame-layout.html", `<link rel=match href=child-ref.html><iframe width=210 src=child.html></iframe>`, pass, ""},
		{"scrolled.html", `<link rel=match href=green-ref.html><style>body{margin:0;height:2000px}</style><div style="position:fixed;top:0;width:50px;height:50px;background:red"></div><div style="position:relative;top:200px;z-index:1;width:50px;height:50px;background:green"></div><script>window.scrollTo(0,200)</script>`, pass, ""},
		{"inline.html", box("red", `<link rel=match href=green-ref.html>`) + `<script>document.querySelector("div").style.background = "green"</script>`, pass, ""},
		{"external.html", box("red", `<link rel=match href=green-ref.html>`) + `<script src=support/paint.js></script>`, pass, ""},
		{"onload.html", `<link rel=match href=green-ref.html><body onload="document.querySelector('div').style.background = 'green'">` + box("red", ""), pass, ""},
		{"throws.html", box("green", `<link rel=match href=green-ref.html>`) + `<script>missing()</script>`, pass, ""},
		{"unchanged.html", box("red", `<link rel=match href=green-ref.html>`) + `<script>1</script>`, fail, "2500 pixels differ by up to 255 from green-ref.html"},
		{"lost.html", box("green", `<link rel=match href=green-ref.html>`) + `<script src=support/none.js></script>`, pass, ""},
		{"elsewhere.html", box("green", `<link rel=match href=green-ref.html>`) + `<script src=/none/none.js></script>`, skipped, "missing script /none/none.js"},
		{"variant.html?week,month", harness + `<script>test(() => { if (location.search !== "?week,month") throw Error(location.search) }, "query")</script>`, pass, "1 subtests"},
		{"passes.html", harness + `<div id=a></div><script>test(() => { if (!document.querySelector("#a")) throw Error("none") }, "finds")</script>`, pass, "1 subtests"},
		{"fails.html", harness + `<script>test(() => {}, "one"); test(() => { throw Error("no") }, "two")</script>`, fail, "1 of 2 subtests pass; two: Error: no"},
		{"measures.html", harness + `<style>p{font:16px/40px Helvetica}</style><p><span id=a>x</span></p><script>test(() => { const h = document.querySelector("#a").getBoundingClientRect().height; if (h >= 40) throw Error("line height " + h) }, "line height")</script>`, pass, "1 subtests"},
		{"silent.html", harness + `<script>missing()</script>`, fail, "no subtests"},
		{"hangs.html", `<script src=/resources/testharness.js></script><script>1</script>`, fail, "harness did not complete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, _, _ := strings.Cut(tc.name, "?")
			add("css/"+file, tc.body)
			r := &runner{root: root, timeout: time.Minute, worker: worker}
			got := r.run("css/" + tc.name)
			if got == nil {
				t.Fatal("not a test")
			}
			if got.Outcome != tc.want || got.Detail != tc.detail {
				t.Errorf("got %s %q, want %s %q", got.Outcome, got.Detail, tc.want, tc.detail)
			}
		})
	}
}

func TestFixedPastPage(t *testing.T) {
	root := fstest.MapFS{}
	add := func(name, body string) { root[name] = &fstest.MapFile{Data: []byte(body)} }
	add("css/green-ref.html", box("green", ""))
	add("css/match.html", box("green", `<link rel=match href=green-ref.html>`))
	add("css/differs.html", box("red", `<link rel=match href=green-ref.html>`))
	// A fixed box sits past the end of this short page.
	add("css/fixed.html", `<link rel=match href=low-ref.html><style>p{position:fixed;top:400px;left:0;margin:0;width:50px;height:50px;background:green}</style><p></p>`)
	add("css/low-ref.html", `<style>body{margin:0} p{margin:400px 0 0;width:50px;height:50px;background:green}</style><p></p>`)
	r := &runner{root: root, timeout: time.Minute}
	for name, want := range map[string]outcome{"match": pass, "differs": fail, "fixed": pass} {
		if got := r.run("css/" + name + ".html"); got == nil || got.Outcome != want {
			t.Errorf("%s: got %+v, want %s", name, got, want)
		}
	}
}

func TestParseFuzz(t *testing.T) {
	for value, want := range map[string]fuzz{
		"0-1;0-10":                             {"", 1, 10},
		"maxDifference=1-2; totalPixels=0-100": {"", 2, 100},
		"totalPixels=0-2;maxDifference=0-1":    {"", 1, 2},
		"5;200":                                {"", 5, 200},
		"a-ref.html:0-100;0-980":               {"a-ref.html", 100, 980},
		"/css/a-ref.html:maxDifference=3;totalPixels=4": {"a-ref.html", 3, 4},
	} {
		if got, err := parseFuzz(value); err != nil || got != want {
			t.Errorf("%s: got %+v, %v", value, got, err)
		}
	}
	for _, value := range []string{"", "1", "a;b", "other=1;totalPixels=2"} {
		if _, err := parseFuzz(value); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
	p := page{fuzzy: []fuzz{{"", 1, 2}, {"b-ref.html", 3, 4}}}
	if got := p.tolerance("css/b-ref.html"); got.difference != 3 {
		t.Errorf("specific tolerance: %+v", got)
	}
	if got := p.tolerance("css/a-ref.html"); got.difference != 1 {
		t.Errorf("general tolerance: %+v", got)
	}
}

func TestDiscover(t *testing.T) {
	root := fstest.MapFS{}
	for _, name := range []string{
		"css/a/one.html", "css/a/two.xht", "css/a/one-ref.html", "css/a/two-notref.xht", "css/a/ref-green.html",
		"css/a/prefer.html", "css/a/support/x.html", "css/a/test-plan/index.html", "css/a/reference/y.html", "css/a/z.css", "css/b/three.html",
	} {
		root[name] = &fstest.MapFile{}
	}
	got, err := discover(root, []string{"css/a", "css/a/one.html", "css/a/one.html?default"})
	if want := []string{"css/a/one.html", "css/a/one.html?default", "css/a/prefer.html", "css/a/two.xht"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %v, %v, want %v", got, err, want)
	}
	if _, err := discover(root, []string{"css/none"}); err == nil {
		t.Error("accepted a missing folder")
	}
}

func TestReport(t *testing.T) {
	dir := t.TempDir()
	for name, rules := range map[string]string{
		"css/a/WEB_FEATURES.yml": "rules:\n- \"**\": [grid]\n",
		"css/b/WEB_FEATURES.yml": "rules:\n- new-*: &both [grid,\n  corner-shape] # only some browsers round corners so\n- 4.html: [grid]\n- 5.*: *both\n",
	} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(rules), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "css/a/legacy.html"), []byte("<!-- mode --><!DOCTYPE Quirks>"), 0644); err != nil {
		t.Fatal(err)
	}
	features := newFeatures(dir)
	if features.standing("css/css-flexbox/balance/1.html") != limited || features.standing("css/a/1.html") != shared {
		t.Error("balanced flex lines are not in every browser")
	}
	if features.standing("css/css-flexbox/gap-015.html") != limited || features.standing("css/css-font-loading/idlharness.https.html") != limited ||
		features.standing("dom/events/EventListener-handleEvent-cross-realm.html") != limited {
		t.Error("counted a test that others contradict")
	}
	if features.standing("css/css-scrollbars/scrollbar-width-001.html") != limited {
		t.Error("counted a test of scrollbars that take space")
	}
	if features.standing("css/css-overflow/text-overflow-ruby.html") != limited || features.standing("css/css-overflow/overflow-video.html") != limited {
		t.Error("counted a test that only one browser passes, or one that needs a video decoder")
	}
	if features.standing("css/CSS2/margin-padding-clear/margin-collapse-038.xht") != limited ||
		features.standing("css/css-conditional/container-queries/custom-layout-container-001.https.html") != limited ||
		features.standing("css/css-contain/content-visibility/content-visibility-svg-gradient-unlock.html") != limited ||
		features.standing("css/css-contain/content-visibility/content-visibility-containment-eligibility.html") != limited ||
		features.standing("css/css-contain/content-visibility/content-visibility-auto-in-cross-origin-iframe.sub.html") != limited ||
		features.standing("css/css-typed-om/stylevalue-subclasses/cssKeywordValue.any.serviceworker.html") != limited ||
		features.standing("css/css-masking/clip-path/animations/clip-path-animation-view-transition-mixed-change.html") != limited ||
		features.standing("css/css-masking/clip-path/clip-path-fractional-position-003.html") != limited ||
		features.standing("css/css-masking/clip-path/clip-path-fractional-position-004.html") != limited ||
		features.standing("css/css-shadow/slotted-parsing.html") != limited {
		t.Error("counted a test that others contradict, or one that needs layout worklets")
	}
	for _, name := range []string{"idlharness.html", "font-display/font-display.html", "font-display/font-display-preload.html", "system-ui-ur-vs-ar.html"} {
		if features.standing("css/css-fonts/"+name) != limited {
			t.Errorf("counted %s, which at most one browser passes", name)
		}
	}
	for _, name := range []string{"overflow-perspective-negative-rate-001.html", "perspective-svg-child-001.html", "preserve3d-backface-hit-test-2.html", "3d-point-mapping-deep.html", "css-transform-scale-001-manual.html"} {
		if features.standing("css/css-transforms/"+name) != limited {
			t.Errorf("counted %s, which not every browser passes", name)
		}
	}
	for _, name := range []string{"overflow-wrap/overflow-wrap-normal-keep-all-001.html", "i18n/ja/css-text-line-break-ja-pr-normal.html", "i18n/ja/css-text-line-break-ja-pr-strict.html",
		"i18n/zh/css-text-line-break-zh-pr-normal.html", "i18n/zh/css-text-line-break-zh-pr-strict.html"} {
		if features.standing("css/css-text/"+name) != limited {
			t.Errorf("counted %s, which no browser passes", name)
		}
	}
	if features.standing("css/css-text-decor/text-decoration-skip-spaces-005.html") != limited {
		t.Error("counted a test of skipped spaces that no browser passes")
	}
	var b strings.Builder
	report(&b, []result{
		{Path: "css/a/legacy.html", Outcome: pass}, {Path: "css/a/size-quirks-002.html?x", Outcome: fail},
		{Path: "css/b/pass.tentative.html", Outcome: pass},
		{Path: "css/a/1.html", Outcome: pass}, {Path: "css/a/2.html", Outcome: fail},
		{Path: "css/a/deep/3.html", Outcome: skipped, Detail: "needs JavaScript"}, {Path: "css/b/4.html", Outcome: pass},
		{Path: "css/b/5.tentative.html", Outcome: fail}, {Path: "css/b/new-6.html", Outcome: fail}, {Path: "css/c/7.html", Outcome: fail},
	}, features.standing)
	// Quirks tests are excluded regardless of outcome. Limited passes count.
	for _, want := range []string{"css/a 33.3% 1 2 0 0 2", "css/b 100.0% 2 0 2 0 0", "css/c - 0 0 0 1 0", "Total 60.0% 3 2 2 1 2", "1 needs JavaScript"} {
		if !strings.Contains(strings.Join(strings.Fields(b.String()), " "), want) {
			t.Errorf("missing %q in\n%s", want, b.String())
		}
	}
}

func TestReferenceCache(t *testing.T) {
	root := fstest.MapFS{}
	r := runner{root: root}
	load := func(name string) *image.RGBA {
		t.Helper()
		_, img, err := r.reference(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	for _, name := range []string{"a.html", "b.html", "c.html", "d.html", "e.html"} {
		root[name] = &fstest.MapFile{Data: []byte(box("green", ""))}
	}
	a, b := load("a.html"), load("b.html")
	load("c.html")
	load("d.html")
	if load("a.html") != a {
		t.Fatal("shared reference rendered again")
	}
	load("e.html")
	if load("a.html") != a || load("b.html") == b {
		t.Fatal("wrong eviction order")
	}
	root["chain.html"] = &fstest.MapFile{Data: []byte(box("green", `<link rel=match href=a.html>`))}
	if load("chain.html") == load("chain.html") {
		t.Fatal("cached a reference chain")
	}
}

func BenchmarkDifference(b *testing.B) {
	for _, tc := range []struct {
		name string
		step int
	}{{"match", 0}, {"sparse", 100}, {"dense", 1}} {
		b.Run(tc.name, func(b *testing.B) {
			a, ref := image.NewRGBA(viewport), image.NewRGBA(viewport)
			if tc.step > 0 {
				for i := 0; i < len(a.Pix); i += 4 * tc.step {
					a.Pix[i] = 25
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				pixeldiff.Difference(a, ref)
			}
		})
	}
}

func TestSaveFailureImages(t *testing.T) {
	r := runner{images: t.TempDir()}
	test, ref := image.NewRGBA(image.Rect(0, 0, 1, 1)), image.NewRGBA(image.Rect(0, 0, 1, 1))
	test.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	ref.SetRGBA(0, 0, color.RGBA{G: 255, A: 255})
	if err := r.save("css/a.html", test, ref); err != nil {
		t.Fatal(err)
	}
	for suffix, want := range map[string]*image.RGBA{".test.png": test, ".ref.png": ref} {
		data, err := os.ReadFile(filepath.Join(r.images, "css", "a.html"+suffix))
		if err != nil {
			t.Fatal(err)
		}
		got, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if got.Bounds() != want.Bounds() || color.RGBAModel.Convert(got.At(0, 0)) != want.RGBAAt(0, 0) {
			t.Errorf("unexpected pixels in %s", suffix)
		}
	}
}

func TestEarlierPasses(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string, age time.Duration) {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		when := time.Now().Add(-age)
		if err := os.Chtimes(file, when, when); err != nil {
			t.Fatal(err)
		}
	}
	old := []result{
		{Path: "css/a/1.html", Outcome: pass}, {Path: "css/a/2.html", Outcome: pass, Detail: "3 subtests"},
		{Path: "css/a/3.html", Outcome: fail, Detail: "matches x.html"}, {Path: "css/a/4.html", Outcome: pass},
	}
	write("aaaa_wpt1.txt", lines(old), time.Hour)
	// A newer result wins, whichever way it went.
	write("bbbb_wpt1.txt", "css/a/3.html PASS\ncss/a/4.html FAIL 1 pixels differ\n", time.Minute)
	write("cccc_wpt2.txt", "css/a/4.html PASS\n", 0)
	write("bbbb_wpt1"+timesSuffix, "     5      0 css/a/4.html\n", 0)

	names := []string{"css/a/1.html", "css/a/2.html", "css/a/3.html", "css/a/4.html", "css/a/5.html"}
	passed, err := passes(dir, t.TempDir(), "wpt1", names)
	if err != nil {
		t.Fatal(err)
	}
	run, kept := keep(names, passed)
	if want := []string{"css/a/4.html", "css/a/5.html"}; !slices.Equal(run, want) {
		t.Errorf("run %v, want %v", run, want)
	}
	want := []result{old[0], old[1], {Path: "css/a/3.html", Outcome: pass}}
	if !slices.Equal(kept, want) {
		t.Errorf("kept %+v, want %+v", kept, want)
	}
}

// A pass stands for a newer checkout unless the test, or something that it
// loads, has changed.
func TestEarlierPassesOfAnotherRevision(t *testing.T) {
	out, wpt := t.TempDir(), t.TempDir()
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", wpt, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		body, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, body)
		}
		return strings.TrimSpace(string(body))
	}
	write := func(files map[string]string) {
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(wpt, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	git("init", "-q")
	if err := os.Mkdir(filepath.Join(wpt, "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(map[string]string{
		"same.html": "a", "edited.html": "a", "matched.html": "<link rel=match href=its-ref.html>", "its-ref.html": "a",
		"README.md": "edited.html and same.html", "listed.js": "'README.md'", "listing.html": "<script src=listed.js></script>",
		"other/its.css": "a", "elsewhere.html": "<link rel=stylesheet href=other/its.css><link rel=match href=not-its-ref.html>",
		"styled.html": "<link rel=stylesheet href=its.css>", "its.css": "@import 'deep.css'", "deep.css": "a", "script.any.js": "a",
	})
	git("add", ".")
	git("commit", "-q", "-m", "one")
	old := revision(wpt)
	names := []string{"edited.html", "elsewhere.html", "listing.html", "matched.html", "same.html", "script.any.html?x", "script.any.worker.html", "styled.html"}
	var before []result
	for _, name := range names {
		before = append(before, result{Path: name, Outcome: pass})
	}
	if err := os.WriteFile(filepath.Join(out, "aaaa_"+old+".txt"), []byte(lines(before)), 0o644); err != nil {
		t.Fatal(err)
	}
	write(map[string]string{"edited.html": "b", "its-ref.html": "b", "script.any.js": "b"})
	git("commit", "-q", "-a", "-m", "two")
	write(map[string]string{"deep.css": "b"}) // not committed

	passed, err := passes(out, wpt, revision(wpt), names)
	if err != nil {
		t.Fatal(err)
	}
	if _, kept := keep(names, passed); !slices.Equal(kept, []result{before[1], before[2], before[4]}) {
		t.Errorf("kept %+v, want elsewhere.html, listing.html and same.html", kept)
	}
}

func TestTimes(t *testing.T) {
	ran := []result{
		{Path: "css/a/1.html", Outcome: pass, Time: 20 * time.Millisecond},
		{Path: "css/a/2.html", Outcome: fail, Time: 1500 * time.Millisecond, Script: 1200 * time.Millisecond},
	}
	if got, want := times(ran), "  1500   1200 css/a/2.html\n    20      0 css/a/1.html\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	var b strings.Builder
	slowest(&b, ran)
	if want := "took 2s between them, 1s of it in page scripts"; !strings.Contains(b.String(), want) {
		t.Errorf("missing %q in\n%s", want, b.String())
	}
}

func TestXHTMLPrologSheets(t *testing.T) {
	root, err := parseXHTML([]byte(`<?xml-stylesheet type="text/css" href="a.css?x=1&amp;y=2"?>
 <?xml-stylesheet href='b.css' type='text/css'?><html><style/></html>`))
	if err != nil {
		t.Fatal(err)
	}
	if root.FirstChild.Data != "link" || root.FirstChild.Attr[1].Val != "a.css?x=1&y=2" || root.FirstChild.NextSibling.Attr[1].Val != "b.css" || root.LastChild.Data != "style" {
		t.Fatal("wrong stylesheet order")
	}
}

func TestXHTMLAttributeNamespaces(t *testing.T) {
	root, err := parseXHTML([]byte(`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:ex="urn:example" ex:data-x="a" data-x="b"/>`))
	if err != nil {
		t.Fatal(err)
	}
	if len(root.Attr) != 2 || root.Attr[0].Namespace != "urn:example" || root.Attr[1].Namespace != "" {
		t.Fatal(root.Attr)
	}
}

func TestGeneratedPages(t *testing.T) {
	root := fstest.MapFS{
		"a/x.any.js":     {Data: []byte("// META: title=T <1>\n// META: global=window,worker\n// META: script=help.js\n// META: variant=?1\n// META: variant=?2\ntest(() => {});")},
		"a/plain.any.js": {Data: []byte("test(() => {});")},
		"a/m.any.js":     {Data: []byte("// META: global=sharedworker-module\n")},
		"a/y.window.js":  {Data: []byte("")},
		"a/z.worker.js":  {Data: []byte("")},
		"a/other.js":     {Data: []byte("")},
	}
	names, err := discover(root, []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a/m.any.sharedworker-module.html", "a/plain.any.html", "a/plain.any.worker.html", "a/x.any.html?1", "a/x.any.html?2",
		"a/x.any.serviceworker.html?1", "a/x.any.serviceworker.html?2", "a/x.any.sharedworker.html?1", "a/x.any.sharedworker.html?2",
		"a/x.any.worker.html?1", "a/x.any.worker.html?2", "a/y.window.html", "a/z.worker.html"}
	if !slices.Equal(names, want) {
		t.Fatalf("got %q", names)
	}
	if one, err := discover(root, []string{"a/x.any.worker.html?2"}); err != nil || !slices.Equal(one, []string{"a/x.any.worker.html?2"}) {
		t.Fatal(one, err)
	}
	for name, parts := range map[string][]string{
		"a/x.any.html":                     {"<title>T &lt;1&gt;</title>", `src="help.js"`, `src="/a/x.any.js"`},
		"a/x.any.worker.html":              {`new Worker("/a/x.any.worker.js" + location.search)`},
		"a/x.any.worker.js":                {`importScripts("help.js");`, `importScripts("/a/x.any.js");`, "done();"},
		"a/m.any.sharedworker-module.html": {`new SharedWorker("/a/m.any.sharedworker-module.js" + location.search, {type: "module"})`},
		"a/m.any.sharedworker-module.js":   {`import "/a/m.any.js";`},
		"a/z.worker.html":                  {`new Worker("/a/z.worker.js" + location.search)`},
	} {
		body, err := fs.ReadFile(generated{root}, name)
		if err != nil {
			t.Error(err)
		}
		for _, part := range parts {
			if !strings.Contains(string(body), part) {
				t.Errorf("%s has no %s:\n%s", name, part, body)
			}
		}
	}
	if _, err := fs.ReadFile(generated{root}, "a/none.any.html"); err == nil {
		t.Error("made a page for no script")
	}
}

func TestReferenceVariant(t *testing.T) {
	f := files{root: fstest.MapFS{"css/test.html": {Data: []byte(`<link rel=match href="ref.html"><meta name=variant content="?r=50%&amp;w=10">`)}}}
	p, err := f.page(t.Context(), "css/test.html?r=50%&w=10")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.refs) != 1 || p.refs[0].name != "css/ref.html?r=50%&w=10" {
		t.Fatalf("references %v", p.refs)
	}
}

func TestReferenceQuery(t *testing.T) {
	f := files{root: fstest.MapFS{"css/test.html": {Data: []byte(`<link rel=match href="./ref.html?translate=55px&amp;scroll=825">`)}}}
	p, err := f.page(t.Context(), "css/test.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.refs) != 1 || p.refs[0].name != "css/ref.html?translate=55px&scroll=825" {
		t.Fatalf("reference: %v", p.refs)
	}
}

func TestQuirksAspectRatio(t *testing.T) {
	f := newFeatures(t.TempDir())
	r := runner{timeout: time.Minute}
	if got := r.run(quirksAspectRatio); got == nil || got.Outcome != skipped || got.Detail != "requires quirks mode" || f.standing(quirksAspectRatio) != quirks {
		t.Fatalf("expected excluded quirks test, got %+v", got)
	}
}

func TestLeftOut(t *testing.T) {
	r := runner{timeout: time.Minute}
	for name, reason := range map[string]string{nestedSchemes: nestedScripts, prerendered: prerendering, foreignObject: foreignScripts, foreignFrame: foreignScripts, webGLFrame: needsWebGL, drawableSpanner: needsDrawable, customColumns: needsCustomLayout, manualBalancing: manualPaged} {
		got := r.run(name)
		if got == nil || got.Outcome != skipped || got.Detail != reason {
			t.Fatalf("expected a skipped test, got %+v", got)
		}
		var out strings.Builder
		report(&out, []result{*got, {Path: "css/css-color-adjust/a.html", Outcome: pass}}, func(string) standing { return shared })
		if !strings.Contains(out.String(), "100.0%") || strings.Contains(out.String(), reason) {
			t.Error(out.String())
		}
	}
}

func TestQuirksTest(t *testing.T) {
	dir := t.TempDir()
	f := newFeatures(dir)
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"size-quirks.html", "<title>Quirks</title>", true},
		{"quirks-control.html", "<!doctype html>", false},
		{"ordinary.html", "<div></div>", false},
		{"limited-quirks.html", "<title>Limited</title>", false},
		{"size.html", "\ufeff<!-- test -->\n<!doctype quirks>", true},
		{"standards.html", "<!doctype html><script>let s='<!doctype quirks>'</script>", false},
	} {
		if err := os.WriteFile(filepath.Join(dir, tc.name), []byte(tc.body), 0644); err != nil {
			t.Fatal(err)
		}
		if got := f.quirksTest(tc.name); got != tc.want {
			t.Errorf("%s quirks = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestIDLParserRewrite(t *testing.T) {
	root := fstest.MapFS{"resources/webidl2/lib/webidl2.js": {Data: []byte("parser")}}
	body, err := fs.ReadFile(generated{root}, "resources/WebIDLParser.js")
	if err != nil || string(body) != "parser" {
		t.Fatalf("got %q, %v", body, err)
	}
}

func TestImageHeaderDelay(t *testing.T) {
	for pipe, want := range map[string]int{
		"": 0, "trickle(d0.1)": 100, "trickle(8:d0.25)": 250,
		"trickle(24:d0.25)": 0, "trickle(8:d0.1:8:d0.05)": 150,
		"trickle(d-1)": 0, "trickle(bad)": 0,
	} {
		if got := imageDelay(pipe); got != want {
			t.Errorf("%s: got %dms, want %dms", pipe, got, want)
		}
	}
}

func TestHTMLQueryVariants(t *testing.T) {
	root := fstest.MapFS{"events.html": {Data: []byte(`<meta name="variant" content="?start"><meta content="?end" name="variant">`)}}
	for _, dir := range []string{".", "events.html?start"} {
		got, err := discover(root, []string{dir})
		want := []string{"events.html?end", "events.html?start"}
		if dir != "." {
			want = want[1:]
		}
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("%s: got %v, %v, want %v", dir, got, err, want)
		}
	}
}

func TestScoresheet(t *testing.T) {
	results := []result{
		{Path: "css/b/a.html", Outcome: skipped, Detail: otherEncoding},
		{Path: "css/a/a.html", Outcome: pass},
		{Path: "css/a/b.html", Outcome: fail},
		{Path: "css/c/a.html", Outcome: broken},
		{Path: "css/d/a.html", Outcome: pass},
	}
	got := scoresheet(results, func(name string) standing {
		if name == "css/a/b.html" {
			return limited
		}
		return shared
	}, 2)
	if !strings.Contains(got, "This run tested 3 pages and reused 2 earlier passes.") {
		t.Fatalf("missing reuse counts:\n%s", got)
	}
	want := `| **Total** | 40.0% | 2 / 5 | 66.7% | 2 / 3 |
| css/a | 50.0% | 1 / 2 | ✅ 100% | 1 / 1 |
| css/b | 0.0% | 0 / 1 | — | 0 / 0 |
| css/c | 0.0% | 0 / 1 | 0.0% | 0 / 1 |
| css/d | ✅ 100% | 1 / 1 | ✅ 100% | 1 / 1 |
`
	if !strings.HasSuffix(got, want) {
		t.Fatalf("wrong scoresheet:\n%s", got)
	}
	file := filepath.Join(t.TempDir(), "scores.html")
	if err := writeScoresheet(file, got); err != nil {
		t.Fatal(err)
	}
	html, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(html, []byte("<tr>")) != 6 || bytes.Count(html, []byte("✅ 100%")) != 3 {
		t.Errorf("unexpected HTML table: %s", html)
	}
	if got := completion(3999, 4000); got != "99.9%" {
		t.Fatalf("near pass: %s", got)
	}
}
