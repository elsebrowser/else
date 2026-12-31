package layout_test

import (
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
)

// Reduced from https://go.dev/doc/install/source, including its empty first column.
func TestGoPlatforms(t *testing.T) {
	const markup = `<table cellpadding="0"><thead><tr><th width="50"></th><th align="left" width="100"><code>$GOOS</code></th><th align="left" width="100"><code>$GOARCH</code></th></tr></thead>
 <tbody><tr><td></td><td><code>aix</code></td><td><code>ppc64</code></td></tr>
 <tr hidden><td>hidden</td></tr><tr><td></td><td>android</td><td><a href="/arch">amd64</a></td></tr></tbody></table><p>after</p>`
	for _, width := range []int{390, 1280} {
		l := placeWithPaint(t, markup, width)
		if !runs(l.List)[0].Style.Bold {
			t.Fatal("heading is not bold")
		}
		if len(l.all("tr[hidden]")) != 0 {
			t.Fatal("hidden row has a box")
		}
		var bottom int
		for _, row := range [][2]string{{"$GOOS", "$GOARCH"}, {"aix", "ppc64"}, {"android", "amd64"}} {
			a, b := l.text(row[0]).Bounds, l.text(row[1]).Bounds
			if a.Min.X != 62 || b.Min.X != 164 || a.Min.Y != b.Min.Y || a.Min.Y < bottom {
				t.Fatal(row, l)
			}
			bottom = a.Max.Y
		}
		if l.text("after").Bounds.Min.Y < bottom {
			t.Fatal(l)
		}
		if l.HitTest(l.text("amd64").Bounds.Min) == nil {
			t.Fatal("missing cell link")
		}
	}
}

func TestWrappedCell(t *testing.T) {
	l := place(t, `<table><tr><td>one two three four five</td><td>six</td></tr><tr><td colspan="2">after</td></tr></table>`, 150)
	words := l.text("one two three four five")
	if len(words.Rects) < 2 || l.text("after").Bounds.Min.Y < words.Bounds.Max.Y || l.text("six").Bounds.Min.X <= words.Rects[0].Min.X {
		t.Fatal(l)
	}
}

func TestRowSpan(t *testing.T) {
	l := placeWithPaint(t, `<table cellspacing="0" cellpadding="0"><tr><td rowspan="2" style="background:blue"><a href="/">Group</a></td><td>one</td></tr><tr><td>two</td></tr><tr><td colspan="2">end</td></tr></table>`, 400)
	if l.line("one").Min.X != l.line("two").Min.X || l.line("end").Min.X != l.line("Group").Min.X || l.line("end").Min.Y != l.line("two").Max.Y || l.box("td").Bounds.Dy() != 48 || l.HitTest(l.line("Group").Min) == nil || l.line("Group").Min.Y != l.line("one").Min.Y+12 {
		t.Fatal(l, l.Links)
	}
}

func TestTableBorderGeometry(t *testing.T) {
	for _, tc := range []struct {
		css          string
		x, y, dx, dy int
	}{
		{"border-spacing:7px 4px", 8, 5, 29, 30},
		{"border-collapse:collapse", 1, 1, 21, 25},
	} {
		l := place(t, `<style>body{margin:0}td{padding:0;width:20px;border:1px solid red}</style><table style="`+tc.css+`"><tr><td>A<td>B<tr><td>C<td>D</table>`, 300)
		if l.line("A").Min.X != tc.x || l.line("A").Min.Y != tc.y || l.line("B").Min.X-l.line("A").Min.X != tc.dx || l.line("C").Min.Y-l.line("A").Min.Y != tc.dy {
			t.Fatal(tc, l)
		}
	}
}

func TestSpanCreditsExistingColumnWidths(t *testing.T) {
	l := place(t, `<!doctype html><body style="margin:0"><table cellspacing="0" cellpadding="0"><tr><td style="width:150px">A<td>B<td id=third>C<tr><td colspan="2">A long heading<td>D</table>`, 300)
	// Chrome positions the third column around 161px. The spanning cell
	// should keep both rows aligned without widening the first column.
	x := l.box("#third").Bounds.Min.X
	c, d := l.text("C").Bounds.Min.X, l.text("D").Bounds.Min.X
	if x < 158 || x > 164 || c > 170 || c != d {
		t.Errorf("third column at %d, text at %d and %d", x, c, d)
	}
}

func TestCollapsedBorderWinners(t *testing.T) {
	red, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	for _, tc := range []struct {
		css    string
		width  int
		colour color.RGBA
	}{
		{"td:first-child{border-right:4px solid red}td:last-child{border-left:4px solid blue}", 4, red},
		{"td:first-child{border-right:3px double red}td:last-child{border-left:3px solid blue}", 3, red},
		{"td:first-child{border-right:5px dashed red}td:last-child{border-left:3px double blue}", 5, red},
		{"td:first-child{border-right:2px solid red}td:last-child{border-left:6px solid blue}", 6, blue},
		{"td:first-child{border-right:10px solid red}td:last-child{border-left:hidden}", 0, color.RGBA{}},
		{"col:first-child{border-right:3px solid blue}td:last-child{border-left:3px solid red}", 3, red},
		{"col:first-child{border-right:6px solid red}td:last-child{border-left:3px solid blue}", 6, red},
	} {
		l := build(t, `<style>table{border-collapse:collapse}`+tc.css+`</style><table><colgroup><col><col></colgroup><tr><td>A<td>B</table>`, 300)
		if got := edges(l, 1, 3); got[tc.colour] != tc.width || tc.width == 0 && len(got) > 0 || len(got) > 1 {
			t.Errorf("%s: %v", tc.css, got)
		}
	}
}

// edges adds up the borders painted on the given sides, by colour. Each cell
// paints its half of an edge it shares. A table whose cells paint all of its
// outer edge has a border there that is not seen.
func edges(l *paint.List, sides ...int) map[color.RGBA]int {
	total := map[color.RGBA]int{}
	for _, cmd := range l.Commands {
		if cmd.Box == nil {
			continue
		}
		for _, i := range sides {
			if w := cmd.Box.Border[i]; w > 0 && cmd.Box.BorderColour[i].A > 0 {
				total[cmd.Box.BorderColour[i]] += w
			}
		}
	}
	return total
}

func TestCollapsedSpanningSegments(t *testing.T) {
	l := build(t, `<style>table{border-collapse:collapse}td:first-child{border-left:none}</style><table>
 <tr><td rowspan="2" style="border-right:2px solid red">A<td>B<tr><td style="border-left:6px solid blue">C</table>`, 200)
	// A has the wider border all the way down, and B its half of the other.
	got := edges(l, 1, 3)
	if len(got) != 2 || got[color.RGBA{0, 0, 255, 255}] != 6 || got[color.RGBA{255, 0, 0, 255}] != 1 {
		t.Fatal(got)
	}
}

func TestCollapsedGroupPrecedence(t *testing.T) {
	l := build(t, `<style>table{border-collapse:collapse;border-top:3px solid blue}tbody{border-top:3px solid red}tr{border-bottom:5px double red}td{border-bottom:4px solid blue}</style><table><tr><td>A</table>`, 200)
	if got := edges(l, 0, 2); len(got) != 1 || got[color.RGBA{255, 0, 0, 255}] != 8 {
		t.Fatal(got)
	}
}

func TestCollapsedSpanEndsAtGroupBoundary(t *testing.T) {
	for _, span := range []string{"0", "5"} {
		l := place(t, `<style>body{margin:0}table{border-collapse:collapse}tbody{border-top:3px solid red}</style><table><thead><tr><td rowspan="`+span+`">A<td>B</thead><tbody><tr><td>C<td>D</tbody></table>`, 300)
		if l.text("A").Bounds.Min.X != l.text("C").Bounds.Min.X || l.text("B").Bounds.Min.X != l.text("D").Bounds.Min.X {
			t.Fatal(span, l)
		}
	}
}

func TestCellCentersBeforeSnapping(t *testing.T) {
	l := place(t, `<style>body{margin:0}td{line-height:16px}</style><table cellpadding="0" cellspacing="0"><tr style="height:19px"><td valign="top">A</td><td>B</td></tr></table>`, 320)
	if l.line("B").Min.Y-l.line("A").Min.Y != 2 {
		t.Fatal(l)
	}
}

func TestFractionalTextOrigins(t *testing.T) {
	l := build(t, `<body style="margin:0"><div style="padding-left:5%">Inset</div><center><table width="85%" cellspacing="0" cellpadding="0"><tr><td>first</td><td>next</td></tr></table></center><div>After</div>`, 390)
	r := runs(l)
	if len(r) != 4 || r[0].Dot.X != 19*64+32 || r[1].Dot.X != 29*64+16 || r[3].Dot.X != 0 {
		t.Fatal(r)
	}
	// The second column starts on the same fractional advance as adjacent
	// inline text. Leave the table unconstrained to avoid distributing space.
	l = build(t, `<body style="margin:0"><span>first</span><span>next</span><table cellspacing="0" cellpadding="0"><tr><td>first</td><td>next</td></tr></table>`, 390)
	r = runs(l)
	if len(r) != 4 || r[1].Dot.X != r[3].Dot.X || r[1].Dot.X%64 == 0 {
		t.Fatal(r)
	}
}

func TestFractionalRowAndLineBaselines(t *testing.T) {
	l := build(t, `<body style="margin:0"><table cellspacing="0" cellpadding="0"><tr style="height:12.6875px"></tr><tr><td style="line-height:18.6667px">one<br>two</td></tr></table>`, 300)
	r := runs(l)
	if len(r) != 2 {
		t.Fatal(r)
	}
	// Fractional leading and row placement must not round independently.
	if delta := float64(r[1].Dot.Y-r[0].Dot.Y) / 64; math.Abs(delta-18.6667) > 1.0/64 {
		t.Fatalf("line advance %g", delta)
	}
}

func abs[T ~int32](v T) T { return max(v, -v) }

// At 125% the metadata occupies 14 device pixels (11.2 CSS pixels).
// All cells in a row share the same origin, including after many spacers.
func TestZoomedTableRows(t *testing.T) {
	const story = `<tr><td style="height:19px" valign="top">rank</td><td valign="top">story</td></tr>
 <tr><td colspan="2" style="line-height:11.2px">meta</td></tr>
 <tr style="height:5px"></tr>`
	page, err := html.Parse([]byte(`<body style="margin:0;font-size:10px"><table cellpadding="0" cellspacing="0">` + strings.Repeat(story, 23) + "</table>"))
	if err != nil {
		t.Fatal(err)
	}
	list, err := (&layout.Prepared{Page: &page}).LayoutZoom(800, 1.25)
	if err != nil {
		t.Fatal(err)
	}
	text := runs(list)
	if len(text) != 69 {
		t.Fatalf("got %d runs", len(text))
	}
	for i := range 23 {
		rank, title := text[3*i], text[3*i+1]
		y := math.Round(float64(rank.Dot.Y-text[0].Dot.Y) * list.Zoom / 64)
		if y != float64(i*44) || rank.Dot.Y != title.Dot.Y {
			t.Fatalf("row %d: offset %g, rank %v title %v", i+1, y, rank.Dot, title.Dot)
		}
	}
}

func TestTableCellMinimumAndMiddle(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:table;width:150px}div{display:table-cell;vertical-align:middle;line-height:20px}</style><main><div style="width:56px">A</div><div>some words with many lines</div></main>`, 320)
	if l.text("some words with many lines").Bounds.Min.X != 56 || l.text("A").Bounds.Min.Y <= l.text("some words with many lines").Bounds.Min.Y {
		t.Fatal(l)
	}
}

// Reduced from the HN navigation and comment rows. The top of each line
// can be fractional at page zoom, but its font ascent is in zoomed pixels.
func TestZoomedCellTextAscent(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
	td { font:10pt Verdana; padding:0 } table { border-spacing:0 }
	</style><table style="padding:2px"><tr>
	<td><div style="height:20px"></div></td>
	<td style="line-height:12pt;height:10px"><span style="line-height:12px">news</span></td>
	</tr></table><table><tr>
	<td valign="top"><div style="margin:3px 2px 6px;height:10px;width:10px"></div></td>
	<td><div style="margin-top:2px"><span style="font-size:8pt">author</span></div><br></td>
	</tr></table>`))
	if err != nil {
		t.Fatal(err)
	}
	list, err := (&layout.Prepared{Page: &page}).LayoutZoom(800, 1.25)
	if err != nil {
		t.Fatal(err)
	}
	text := runs(list)
	if len(text) != 2 {
		t.Fatal(text)
	}
	// The 16px navigation line is centred in 20px. The author starts
	// 2px below the 24px table. Both follow the body's 8px margin.
	for i, top := range []float64{12, 34} {
		rise := (float64(text[i].Dot.Y)/64 - top) * list.Zoom
		if math.Abs(rise-math.Round(rise)) > list.Zoom/64 {
			t.Errorf("%s ascent = %g zoomed pixels", text[i].Text, rise)
		}
	}
}
