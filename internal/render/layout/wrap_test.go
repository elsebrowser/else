package layout_test

import (
	"strings"
	"testing"
)

// The box tests cover the wrapping modes. Check that inherited wrapping
// and an explicit override produce a hit area for each link fragment.
func TestOverflowWrapLinkFragments(t *testing.T) {
	const word = "https://ingest.louderlogs.com/help.txt"
	for _, tc := range []struct {
		css  string
		wrap bool
	}{{"", true}, {"overflow-wrap:normal", false}} {
		list := build(t, `<div style="overflow-wrap:anywhere"><a href="/" style="`+tc.css+`">`+word+`</a></div>`, 96)
		r := runs(list)
		if len(r) == 0 || (len(r) > 1) != tc.wrap || len(list.Links) != len(r) {
			t.Fatalf("%q: %d runs, %d links", tc.css, len(r), len(list.Links))
		}
		var got strings.Builder
		for i, c := range r {
			got.WriteString(c.Text)
			if (tc.wrap && c.Bounds.Max.X > 88) || c.Bounds != list.Links[i].Bounds {
				t.Fatalf("%q: bounds %v, link %v", tc.css, c.Bounds, list.Links[i].Bounds)
			}
		}
		if got.String() != word {
			t.Errorf("wrapped text %q", got.String())
		}
	}
}

func TestOverflowWrapClusters(t *testing.T) {
	want := []string{"x\u0301", "👩🏽‍💻", "🇬🇧", "a"}
	r := runs(build(t, `<div style="word-wrap:break-word">`+strings.Join(want, "")+`</div>`, 2))
	if len(r) != len(want) {
		t.Fatalf("got %d fragments", len(r))
	}
	for i, c := range r {
		if c.Text != want[i] {
			t.Errorf("fragment %d = %q", i, c.Text)
		}
	}
}

func TestOverflowWrapMinimum(t *testing.T) {
	for _, display := range []string{"flex", "grid;grid-template-columns:auto auto"} {
		for _, mode := range []string{"anywhere", "break-word"} {
			list := build(t, `<div style="display:`+display+`;overflow-wrap:`+mode+`"><div>longlonglonglonglonglong</div><div>end</div></div>`, 120)
			r := runs(list)
			if (r[len(r)-1].Bounds.Max.X <= 112) != (mode == "anywhere") {
				t.Errorf("%s %s: end at %v", display, mode, r[len(r)-1].Bounds)
			}
		}
	}
}

func TestBalanceLinkedText(t *testing.T) {
	const words = `aaaa bb<b>bb</b> cccc dddd`
	list := build(t, `<div style="text-wrap:balance;font:16px monospace;text-align:center"><a href="/">`+words+`<br>`+words+`</a><div style="text-wrap:wrap">`+words+`</div></div>`, 166)
	r := runs(list)
	if len(r) != 15 || len(list.Links) != 4 {
		t.Fatalf("%d runs, %d links", len(r), len(list.Links))
	}
	for i := 0; i < 10; i += 5 {
		if r[i].Dot.Y != r[i+2].Dot.Y || r[i+2].Dot.Y >= r[i+3].Dot.Y || r[i+3].Dot.Y != r[i+4].Dot.Y || r[i].Dot.X != r[i+3].Dot.X {
			t.Errorf("unbalanced lines at %d", i)
		}
	}
	if r[10].Dot.Y != r[13].Dot.Y || r[13].Dot.Y >= r[14].Dot.Y {
		t.Error("expected three words on first line after reset")
	}
}

func TestBalanceLongParagraph(t *testing.T) {
	const prefix = `<div style="font-family:monospace;text-wrap:`
	text := strings.Repeat("aaaa ", 25)
	normal := runs(build(t, prefix+`wrap">`+text, 166))
	balanced := runs(build(t, prefix+`balance">`+text, 166))
	if len(normal) != len(balanced) {
		t.Fatal("lost words")
	}
	for i, c := range normal {
		if c.Dot != balanced[i].Dot {
			t.Fatalf("word %d at %v, want %v", i, balanced[i].Dot, c.Dot)
		}
	}
}

func TestNoWrapLabel(t *testing.T) {
	for _, css := range []string{"white-space:nowrap", "text-wrap:nowrap", "text-wrap-mode:nowrap"} {
		r := runs(build(t, `<div style="width:38px;overflow-wrap:anywhere;`+css+`">Copy   for <b>LLM</b><br>next</div>`, 220))
		if len(r) < 3 || r[0].Dot.Y != r[len(r)-2].Dot.Y || r[len(r)-1].Dot.Y == r[0].Dot.Y {
			t.Errorf("%s: %v", css, r)
		}
	}
}

func TestInlineListWrapsBetweenLabels(t *testing.T) {
	r := runs(build(t, `<style>body,ul{margin:0;padding:0}li{display:inline}a{white-space:nowrap}</style><ul><li><a>Browser 12</a></li>
 <li><a>Browser 34</a></li></ul>`, 140))
	if len(r) != 4 || r[0].Dot.Y != r[1].Dot.Y || r[2].Dot.Y != r[3].Dot.Y || r[1].Dot.Y >= r[2].Dot.Y || r[3].Bounds.Max.X > 140 {
		t.Fatal(r)
	}
}

// The first line would hold a word more if the lines were not evened out.
func TestBalanceEvensLines(t *testing.T) {
	l := build(t, `<div style="width:130px;text-wrap:balance;font:16px monospace">aaa bbb ccc ddd e</div>`, 300)
	r := runs(l)
	if len(r) != 5 || r[0].Dot.Y != r[1].Dot.Y || r[1].Dot.Y >= r[2].Dot.Y || r[2].Dot.Y != r[4].Dot.Y {
		t.Fatal(r)
	}
}

func TestPreLineBreaks(t *testing.T) {
	r := runs(build(t, "<div style='white-space:pre-line'>a   b  \n   c\n\nd</div>", 300))
	if len(r) != 4 || r[0].Dot.Y != r[1].Dot.Y || r[1].Dot.Y >= r[2].Dot.Y || r[3].Dot.Y-r[2].Dot.Y <= r[2].Dot.Y-r[1].Dot.Y {
		t.Fatal(r)
	}
}

func TestEmDashWrap(t *testing.T) {
	for _, tc := range []struct {
		width         int
		first, second string
	}{{54, "word—", "next"}, {36, "word", "—me"}} {
		r := runs(build(t, `<body style="margin:0;font-family:monospace;text-wrap:balance">`+tc.first+tc.second+`</body>`, tc.width))
		if len(r) != 2 || r[0].Text != tc.first || r[1].Text != tc.second || r[0].Dot.Y >= r[1].Dot.Y {
			t.Errorf("%d wide: %v", tc.width, r)
		}
	}
}

func TestInvisibleJoiners(t *testing.T) {
	for _, c := range build(t, "<p>\ufeff</p><p>a\ufeff\u2060b</p>", 400).Commands {
		if c.Text != "" && c.Text != "ab" {
			t.Errorf("unexpected text %q", c.Text)
		}
	}
}

func TestWrap(t *testing.T) {
	r := runs(build(t, "<p>prefix multi<b>word</b> a&nbsp;b</p>", 130))
	if len(r) != 4 || r[0].Dot.Y >= r[1].Dot.Y || r[1].Dot.Y != r[2].Dot.Y || r[3].Text != "a\u00a0b" {
		t.Fatalf("word boundaries: %+v", r)
	}
}

func TestCodeTabStops(t *testing.T) {
	l := build(t, "<pre style='tab-size:4'><code>\tfirst\nx\tsecond\n    third</code></pre>", 400)
	r := runs(l)
	if len(r) != 4 || r[0].Dot.X != r[2].Dot.X || r[0].Dot.X <= r[1].Dot.X || r[3].Text != "    third" {
		t.Fatal(r)
	}
}

func TestVisibleHyphenWrap(t *testing.T) {
	const markup = `<body style="margin:0;font:16px monospace">ab cd-efgh`
	r := runs(build(t, markup, 65))
	if len(r) != 3 || r[1].Text != "cd-" || r[2].Text != "efgh" || r[1].Dot.Y != r[0].Dot.Y || r[2].Dot.Y <= r[1].Dot.Y {
		t.Fatal(r)
	}
	r = runs(build(t, markup, 300))
	if len(r) != 2 || r[1].Text != "cd-efgh" || r[1].Dot.Y != r[0].Dot.Y {
		t.Fatal(r)
	}
}

func TestResponsiveLineBreak(t *testing.T) {
	l := build(t, `<style>body{line-height:24px}br{display:block}</style>one<br>two<br style="display:none"> three<br><br>four`, 400)
	r := runs(l)
	if len(r) != 4 || (r[1].Dot.Y-r[0].Dot.Y).Round() != 24 || r[2].Dot.Y != r[1].Dot.Y || (r[3].Dot.Y-r[2].Dot.Y).Round() != 48 {
		t.Fatal(r)
	}
}

func TestWhitespaceGeometry(t *testing.T) {
	for _, tc := range []struct {
		mode      string
		lines     int
		preserved bool
	}{{"normal", 1, false}, {"pre", 2, true}, {"pre-wrap", 3, true}} {
		l := build(t, "<body style='margin:0;font-family:monospace;font-size:16px;white-space:"+tc.mode+"'>a  <span>b</span>\nc       d</body>", 72)
		r := runs(l)
		if len(r) < 3 || l.Bounds.Dy() != 24*tc.lines || (r[1].Bounds.Min.X > 24) != tc.preserved {
			t.Errorf("%s: %v %+v", tc.mode, l.Bounds, r)
		}
	}
}
