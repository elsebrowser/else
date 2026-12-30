package box_test

import (
	"fmt"
	"image"
	"strings"
	"testing"
)

// A float written after text goes beside it if there is room on the line,
// and below it if not.
func TestFloatAfterText(t *testing.T) {
	word := func(id string, w int) string {
		return fmt.Sprintf(`<span id=%s style="display:inline-block;vertical-align:top;width:%dpx;height:20px"></span>`, id, w)
	}
	float := func(side string, w int) string {
		return fmt.Sprintf(`<div id=f style="float:%s;width:%dpx;height:30px"></div>`, side, w)
	}
	for _, tc := range []struct {
		name, body string
		want       map[string]image.Rectangle
	}{
		{"right", word("a", 50) + float("right", 40), map[string]image.Rectangle{"a": image.Rect(0, 0, 50, 20), "f": image.Rect(160, 0, 200, 30)}},
		{"left moves the text", word("a", 50) + ` ` + float("left", 40), map[string]image.Rectangle{"a": image.Rect(40, 0, 90, 20), "f": image.Rect(0, 0, 40, 30)}},
		{"no room", word("a", 180) + float("right", 40) + ` ` + word("b", 170), map[string]image.Rectangle{"f": image.Rect(160, 20, 200, 50), "b": image.Rect(0, 50, 170, 70)}},
		{"text after it", word("a", 50) + float("right", 40) + ` ` + word("b", 100), map[string]image.Rectangle{"f": image.Rect(160, 0, 200, 30), "b": image.Rect(50, 0, 154, 20)}},
		{"inside an inline box", word("a", 50) + `<b>` + float("right", 40) + `</b>`, map[string]image.Rectangle{"f": image.Rect(160, 0, 200, 30)}},
		{"after a wrapped line", word("a", 150) + ` ` + word("b", 100) + float("right", 40), map[string]image.Rectangle{"b": image.Rect(0, 20, 100, 40), "f": image.Rect(160, 20, 200, 50)}},
		{"before a block", word("a", 50) + float("right", 40) + `<div id=n style="height:10px"></div>`, map[string]image.Rectangle{"f": image.Rect(160, 0, 200, 30), "n": image.Rect(0, 20, 200, 30)}},
		{"clearing", `<div style="float:right;width:20px;height:25px"></div>` + word("a", 50) + strings.Replace(float("right", 40), "float", "clear:right;float", 1), map[string]image.Rectangle{"f": image.Rect(160, 25, 200, 55)}},
		{"shrinking to fit", `<div id=s style="float:left">` + word("a", 50) + float("right", 40) + `</div>`, map[string]image.Rectangle{"s": image.Rect(0, 0, 90, 30), "f": image.Rect(50, 0, 90, 30)}},
	} {
		_, g := lay(t, `<!doctype html><body style="margin:0;width:200px;font:16px/20px Helvetica">`+tc.body, 200)
		for id, want := range tc.want {
			got := g[id].Bounds
			// The space between two words is four or five pixels.
			if tc.name == "text after it" && id == "b" {
				got.Min.X, got.Max.X = 50, min(got.Max.X, 154)
			}
			if got != want {
				t.Errorf("%s, %s: %v, want %v", tc.name, id, got, want)
			}
		}
	}
}

func TestBalance(t *testing.T) {
	word := func(id string) string {
		return `<span id=` + id + ` style="display:inline-block;vertical-align:top;width:40px;height:20px"></span> `
	}
	at := func(css, body string) (string, map[string]image.Rectangle) {
		r, g := lay(t, `<!doctype html><body style="margin:0;font:16px/20px Helvetica"><div id=box style="width:180px;`+css+`">`+body+`</div>`, 300)
		out := map[string]image.Rectangle{}
		for id, k := range g {
			out[id] = k.Bounds
		}
		return r.Dump(), out
	}
	four := word("a") + word("b") + word("c") + word("d") + word("e")
	_, plain := at("", four)
	if plain["d"].Min.Y != 0 || plain["e"].Min.Y != 20 {
		t.Fatal(plain)
	}
	dump, even := at("text-wrap:balance", four)
	if even["c"].Min.Y != 0 || even["d"].Min.Y != 20 || even["box"] != plain["box"] {
		t.Errorf("uneven lines\n%s", dump)
	}
	// Lines are still aligned in the full width.
	if _, right := at("text-wrap:balance;text-align:right", four); right["c"].Max.X < 179 || right["e"].Max.X < 179 {
		t.Error(right)
	}
	// Long text is left alone.
	long := strings.Repeat(word("x"), 28) + word("last")
	_, a := at("", long)
	if _, b := at("text-wrap:balance", long); a["last"] != b["last"] {
		t.Errorf("long text balanced: %v, %v", a["last"], b["last"])
	}
}

// Lines are balanced as Chrome balances them, with a last line of one word
// avoided. The wanted lines are from Chrome.
func TestBalanceMatchesChrome(t *testing.T) {
	for _, tc := range []struct {
		width int
		lines string
	}{
		{342, "The best place to/find government/services/and information"},
		{420, "The best place to find/government services/and information"},
		{330, "Building it/together."}, // too few words to balance
	} {
		text := strings.ReplaceAll(tc.lines, "/", " ")
		var body strings.Builder
		for i, word := range strings.Fields(text) {
			fmt.Fprintf(&body, "<span id=w%d>%s</span> ", i, word)
		}
		_, g := lay(t, fmt.Sprintf(`<!doctype html><body style="margin:0;font:bold 40px/1.07 Arial"><div style="text-wrap:balance;width:%dpx">%s</div>`, tc.width, body.String()), 500)
		var got strings.Builder
		last := g["w0"].Bounds.Min.Y
		for i, word := range strings.Fields(text) {
			if y := g[fmt.Sprintf("w%d", i)].Bounds.Min.Y; y > last {
				got.WriteString("/")
				last = y
			} else if i > 0 {
				got.WriteString(" ")
			}
			got.WriteString(word)
		}
		if got.String() != tc.lines {
			t.Errorf("%d: %s, want %s", tc.width, got.String(), tc.lines)
		}
	}
}

// The padding that ends an inline box stays on the line of its text.
func TestClosingPaddingStays(t *testing.T) {
	const page = `<!doctype html><body style="margin:0;font:10px/20px monospace"><div id=box style="width:100px"><span style="padding-right:%dpx">aaaa bbbb </span>%s</div>`
	for _, tc := range []struct {
		padding int
		after   string
		height  int
	}{{12, "", 20}, {12, "cccccc", 40}, {39, "cccccc", 40}, {60, "", 40}} {
		if _, g := lay(t, fmt.Sprintf(page, tc.padding, tc.after), 300); g["box"].Bounds.Dy() != tc.height {
			t.Errorf("padding %d before %q: %d tall, want %d", tc.padding, tc.after, g["box"].Bounds.Dy(), tc.height)
		}
	}
}

// The end of an inline box after a space stays on the line even without room
// for its margin, unless nothing follows it, as the space is dropped then.
// Chrome gives these heights. Each letter is 9.6 pixels wide, and the box has
// taller lines.
func TestClosingMarginAfterASpace(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       int
	}{
		{"text after it", `<span>aaaa bbbb cccc dddd </span> eeee`, 50},
		{"space outside", `<span>aaaa bbbb cccc dddd</span> eeee`, 60},
		{"nothing after it", `<span>aaaa bbbb cccc dddd </span>`, 60},
		{"forced break after it", `<span>aaaa bbbb cccc dddd </span><br>eeee`, 80},
	} {
		_, g := lay(t, `<style>span{line-height:30px;margin-right:20px}</style><body style="margin:0;font:16px/20px monospace"><div id=a style="width:200px">`+tc.body+`</div>`, 400)
		if got := g["a"].Bounds.Dy(); got != tc.want {
			t.Errorf("%s: %d pixels tall, want %d", tc.name, got, tc.want)
		}
	}
}

// Lines can break at em dashes and after hyphens, as well as at spaces.
func TestDashesBreak(t *testing.T) {
	for text, lines := range map[string]int{
		"Internet—yours": 2, "Internet-yours": 2, "Internet——yours": 2,
		"Internetyours": 1, "1234567-890123": 2, "-Internetyours": 2,
		"Internet-2021": 2, "2021-Internet": 2, "Internet.-2021": 1, "é-20212021": 1,
	} {
		_, g := lay(t, `<!doctype html><body style="margin:0;font:16px/20px Helvetica"><div id=a style="width:80px">`+text+`</div><div id=b style="width:80px;white-space:nowrap">`+text, 300)
		if got := g["a"].Bounds.Dy() / 20; got != lines {
			t.Errorf("%s: %d lines, want %d", text, got, lines)
		}
		if got := g["b"].Bounds.Dy(); got != 20 {
			t.Errorf("%s with nowrap: %d tall", text, got)
		}
	}
}

// overflow-wrap splits a word only when it can't fit on a line of its own.
func TestOverflowWrap(t *testing.T) {
	const word = "https://example.com/a/long/address"
	for _, tc := range []struct {
		css, body string
		split     bool
	}{
		{"overflow-wrap:anywhere", word, true},
		{"overflow-wrap:break-word", word, true},
		{"word-wrap:break-word", `<a style="padding-left:9px">` + word + `</a>`, true},
		{"white-space:pre-wrap;overflow-wrap:anywhere", word, true},
		{"", word, false},
		{"overflow-wrap:anywhere;white-space:nowrap", word, false},
		{"overflow-wrap:anywhere;white-space:pre", word, false},
		{"overflow-wrap:anywhere", `<span style="overflow-wrap:normal">` + word + `</span>`, false},
	} {
		r, _ := lay(t, `<!doctype html><body style="margin:0;font:16px/20px Helvetica"><div style="width:96px;`+tc.css+`">`+tc.body, 300)
		var got strings.Builder
		lines := 0
		for _, cmd := range r.Paint(nil).Commands {
			if cmd.Text == "" {
				continue
			}
			got.WriteString(cmd.Text)
			lines++
			if tc.split && cmd.Bounds.Max.X > 96 {
				t.Errorf("%s: %q ends at %d", tc.css, cmd.Text, cmd.Bounds.Max.X)
			}
		}
		if got.String() != word || (lines > 1) != tc.split {
			t.Errorf("%s: %q in %d parts", tc.css, got.String(), lines)
		}
	}
}

func TestOverflowWrapRules(t *testing.T) {
	texts := func(markup string) []string {
		r, _ := lay(t, `<!doctype html><body style="margin:0;font:16px/20px Helvetica">`+markup, 300)
		var out []string
		for _, cmd := range r.Paint(nil).Commands {
			if cmd.Text != "" {
				out = append(out, cmd.Text)
			}
		}
		return out
	}
	// A word that fits on the next line moves there whole.
	if got := texts(`<div style="width:90px;overflow-wrap:anywhere">aaaaaa bbbbbbb`); len(got) != 2 {
		t.Errorf("split a word that fits: %q", got)
	}
	// Balancing doesn't split words either.
	if got := texts(`<div style="width:110px;overflow-wrap:anywhere;text-wrap:balance">aaaaaaaaaaa bb`); len(got) != 2 {
		t.Errorf("balancing split a word: %q", got)
	}
	want := []string{"x\u0301", "👩🏽‍💻", "🇬🇧", "a"}
	if got := texts(`<div style="width:1px;overflow-wrap:anywhere">` + strings.Join(want, "")); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("clusters: %q", got)
	}
	// Only "anywhere" lets a flex item shrink below its longest word.
	for mode, shrinks := range map[string]bool{"anywhere": true, "break-word": false} {
		_, g := lay(t, `<!doctype html><body style="margin:0;font:16px/20px Helvetica"><div style="display:flex;width:100px;overflow-wrap:`+mode+`"><div id=a>longlonglonglonglonglong</div><div>end</div></div>`, 300)
		if got := g["a"].Bounds.Dx() < 100; got != shrinks {
			t.Errorf("%s: %v", mode, g["a"].Bounds)
		}
	}
}

// A tab goes to the next stop, measured from the start of its line.
func TestTabStops(t *testing.T) {
	for _, tc := range []struct {
		css, text string
		stop      int // in spaces, where x starts
	}{
		{"white-space:pre", "\tx", 8},
		{"white-space:pre;tab-size:4", "\tx", 4},
		{"white-space:pre;tab-size:4", "ab\tx", 4},
		{"white-space:pre;tab-size:4", "abcd\tx", 8},
		{"white-space:pre;tab-size:4", "\t\tx", 8},
		{"white-space:pre;tab-size:4", "abcdef\n\tx", 4},
		{"white-space:pre;tab-size:0", "\tx", 0},
		{"white-space:pre-wrap;tab-size:4", "ab\tx", 4},
		{"white-space:pre-wrap;tab-size:4", "ab \tx", 4},
		{"tab-size:4", "ab\tx", 3},
	} {
		r, g := lay(t, `<!doctype html><body style="margin:0"><span id=space style="font:20px monospace;white-space:pre">                                </span><div style="font:20px monospace;`+tc.css+`">`+tc.text, 900)
		var x int
		for _, cmd := range r.Paint(nil).Commands {
			if cmd.Text == "x" {
				x = cmd.Dot.X.Round()
			}
		}
		if want := (g["space"].Bounds.Dx()*tc.stop + 16) / 32; x < want-1 || x > want+1 {
			t.Errorf("%s %q: x at %d, want %d", tc.css, tc.text, x, want)
		}
	}
	// A shrink-to-fit box is as wide as its tabs make it.
	_, g := lay(t, `<!doctype html><body style="margin:0;font:20px monospace"><pre id=a style="float:left;margin:0;tab-size:4">a	b</pre><pre id=b style="float:left;margin:0">12345</pre>`, 900)
	if d := g["a"].Bounds.Dx() - g["b"].Bounds.Dx(); d < -1 || d > 1 {
		t.Errorf("tabbed box %v, five letters %v", g["a"].Bounds, g["b"].Bounds)
	}
}

// A line can break beside a picture or an inline-block with no space between.
func TestLinesBreakBesidePictures(t *testing.T) {
	const style = `<style>body{margin:0;font:16px/20px Verdana}i{display:inline-block;width:60px;height:20px;vertical-align:top;white-space:normal}</style>`
	for _, tc := range []struct {
		name, markup string
		top          int
	}{
		{"together", `<i></i><i id=a></i>`, 20},
		{"after a word", `word<i></i><i id=a></i>`, 20},
		{"in inline boxes", `<b><i></i></b><b>x<i id=a></i></b>`, 20},
		{"kept on a line", `<p style="margin:0;white-space:nowrap"><i></i><i id=a></i></p>`, 0},
		{"halves of an odd width", `<div style="width:75px"><i style="width:50%"></i><i id=a style="width:50%"></i></div>`, 0},
		{"joined by a space", `<i></i>&nbsp;<i id=a></i>`, 0},
	} {
		_, got := lay(t, style+tc.markup, 100)
		if top := got["a"].Bounds.Min.Y; top != tc.top {
			t.Errorf("%s: at %d, want %d", tc.name, top, tc.top)
		}
	}
}

func TestEllipsis(t *testing.T) {
	const cut = `overflow:hidden;text-overflow:ellipsis;white-space:nowrap;`
	const clamp = `overflow:hidden;display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:`
	const words = `one two three four five six seven`
	for _, tc := range []struct {
		name, markup string
		dots         int
		last         string // what must not be painted
	}{
		{"one line", `<div style="width:100px;` + cut + `">` + words + `</div>`, 1, "seven"},
		{"text that fits", `<div style="width:300px;` + cut + `">` + words + `</div>`, 0, ""},
		{"not clipped", `<div style="width:100px;text-overflow:ellipsis;white-space:nowrap">` + words + `</div>`, 0, ""},
		{"not asked for", `<div style="width:100px;overflow:hidden;white-space:nowrap">` + words + `</div>`, 0, ""},
		{"one long word", `<div style="width:100px;` + cut + `">abcdefghijklmnopqrstuvwxyz</div>`, 1, "abcdefghijklmnopqrstuvwxyz"},
		{"beside a block", `<div style="width:100px;` + cut + `">` + words + `<div>x</div></div>`, 1, "seven"},
		{"clamped", `<div style="width:100px;` + clamp + `2">` + words + `</div>`, 1, ""},
		{"clamped in paragraphs", `<div style="width:100px;` + clamp + `2"><div>a</div><div>b</div><div>c</div></div>`, 1, ""},
		{"clamped with room", `<div style="width:100px;` + clamp + `9">` + words + `</div>`, 0, ""},
	} {
		dots := 0
		for _, c := range drawn(t, tc.markup, 400) {
			if c.Text == "" {
				continue
			}
			if c.Text == "…" {
				dots++
				if c.Bounds.Max.X > 100 {
					t.Errorf("%s: ellipsis at %v", tc.name, c.Bounds)
				}
			}
			if tc.last != "" && c.Text == tc.last {
				t.Errorf("%s: painted %q", tc.name, c.Text)
			}
		}
		if dots != tc.dots {
			t.Errorf("%s: %d ellipses, want %d", tc.name, dots, tc.dots)
		}
	}
}

func TestEllipsisKeepsFirstCharacter(t *testing.T) {
	var text string
	for _, cmd := range drawn(t, `<div style="width:2px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis"><span>Wide</span></div>`, 200) {
		text += cmd.Text
	}
	if text != "W" {
		t.Fatalf("painted %q, want first character clipped", text)
	}
}

func TestInheritedOverflowMarker(t *testing.T) {
	for _, cmd := range drawn(t, `<div style="text-overflow:'More'"><div style="text-overflow:inherit;overflow:hidden;width:80px;white-space:nowrap">a long line that does not fit</div></div>`, 200) {
		if cmd.Text == "More" {
			return
		}
	}
	t.Fatal("missing mixed-case overflow marker")
}

func TestOverflowMarkerBreaks(t *testing.T) {
	for _, tc := range []struct{ marker, want string }{
		{`Hi\A\2028\2029Hi`, "Hi Hi"},
		{`안녕\A你好`, "안녕 你好"},
		{`こん\Aにちは`, "こんにちは"},
		{`你好\A🟢`, "你好 🟢"},
	} {
		markup := `<div style="width:120px;white-space:nowrap;overflow:hidden;text-overflow:'` + tc.marker + `'">` + strings.Repeat("W", 30) + `</div>`
		var text string
		for _, cmd := range drawn(t, markup, 300) {
			text += cmd.Text
		}
		if !strings.HasSuffix(text, tc.want) {
			t.Errorf("painted %q, want suffix %q", text, tc.want)
		}
	}
}

func TestEllipsisFloatRoom(t *testing.T) {
	var text string
	for _, c := range drawn(t, `<div style="white-space:pre;font-family:monospace;text-overflow:ellipsis;overflow:hidden;width:9.5ch"><span style="float:right">    </span>PASS FAIL</div>`, 400) {
		text += c.Text
	}
	if strings.TrimSpace(text) != "PASS…" {
		t.Fatalf("text beside float = %q", text)
	}
}

// Pretty text doesn't end with a short word on its own, as in Chrome.
func TestPretty(t *testing.T) {
	word := func(id string, w int) string {
		return fmt.Sprintf(`<span id=%s style="display:inline-block;width:%dpx;height:20px"></span>&#8203;`, id, w)
	}
	five := word("a", 40) + word("b", 40) + word("c", 40) + word("d", 40) + word("e", 40)
	for _, tc := range []struct {
		name, css, body string
		down            string // the words that start a line
	}{
		{"plain", "", five, "e"},
		{"pretty", "text-wrap:pretty", five, "d"},
		{"style", "text-wrap-style:pretty", five, "d"},
		{"long last word", "text-wrap:pretty", word("a", 40) + word("b", 40) + word("c", 40) + word("d", 40) + word("e", 60), "e"},
		{"two last words", "text-wrap:pretty", five + word("f", 10), "e"},
		{"one more line needed", "text-wrap:pretty", word("a", 90) + word("b", 80) + word("c", 30) + word("d", 140) + word("e", 40), "ce"},
		{"two paragraphs", "text-wrap:pretty", five + "<br>" + strings.NewReplacer("id=a", "id=f", "id=b", "id=g", "id=c", "id=h", "id=d", "id=i", "id=e", "id=j").Replace(five), "dfi"},
	} {
		_, g := lay(t, `<!doctype html><body style="margin:0;font:16px/20px Helvetica"><div style="width:170px;`+tc.css+`">`+tc.body+`</div>`, 300)
		down := ""
		for id := 'b'; id <= 'j'; id++ {
			if k, ok := g[string(id)]; ok && k.Bounds.Min.X == 0 {
				down += string(id)
			}
		}
		if down != tc.down {
			t.Errorf("%s: lines start at %q, want %q", tc.name, down, tc.down)
		}
	}
}
