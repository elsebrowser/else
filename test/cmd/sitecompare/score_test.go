package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/test/pixeldiff"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Boxes are matched by path and compared from their nearest shared ancestor,
// so a shift of the page is not charged to everything in it. An inline box is
// compared by its centre, because Chrome's is only as tall as its font.
func TestAgainstChrome(t *testing.T) {
	page, err := html.Parse([]byte(`<html><head></head><body><div id=a>x<span id=b>y</span></div><p id=c>z</p></body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	chrome := map[string]chromeBox{
		"html":                  {W: 100, H: 100, Display: "block"},
		"html/body1":            {Y: 10, W: 100, H: 90, Display: "block"},
		"html/body1/div0":       {Y: 10, W: 100, H: 24, Display: "block"},
		"html/body1/div0/span0": {X: 8, Y: 13, W: 8, H: 18, Display: "inline"},
		"html/body1/p1":         {Y: 50, W: 100, H: 24, Display: "block"},
	}
	boxes := func(shift, p int) func(*xhtml.Node) image.Rectangle {
		return func(n *xhtml.Node) image.Rectangle {
			id, _ := state.Attr(n, "id")
			switch {
			case id == "a":
				return image.Rect(0, 10+shift, 100, 34+shift)
			case id == "b":
				return image.Rect(8, 10+shift, 16, 34+shift)
			case id == "c" && p >= 0:
				return image.Rect(0, p+shift, 100, p+24+shift)
			case n.Data == "body":
				return image.Rect(0, 10+shift, 100, 100+shift)
			case n.Data == "html":
				return image.Rect(0, 0, 100, 100)
			}
			return image.Rectangle{}
		}
	}
	for _, tc := range []struct {
		shift, p int
		want     tally
	}{
		{0, 50, tally{boxes: 5, near: 5}},
		{40, 60, tally{boxes: 5, near: 3}},
		{0, -1, tally{boxes: 5, near: 4, absent: 1}},
	} {
		if got := againstChrome(page.DOM, styles.Map{}, chrome, boxes(tc.shift, tc.p), 2, map[string]*tally{}, 1, nil); got != tc.want {
			t.Errorf("shift %d, p at %d: got %+v, want %+v", tc.shift, tc.p, got, tc.want)
		}
	}
}

// Only a video with no poster loses its still, and one that Chrome refuses the
// poster of loses that. The page forgets the pictures.
func TestEmptyPlayers(t *testing.T) {
	page, err := html.Parse([]byte(`<video><picture><img src=a.png></picture></video><video poster=p.png><img src=b.png></video><video poster=q.png crossorigin></video><img src=c.png>`))
	if err != nil {
		t.Fatal(err)
	}
	emptyPlayers(&page)
	var left []string
	for _, i := range page.Images {
		left = append(left, i.Src)
	}
	if !slices.Equal(left, []string{"p.png", "b.png", "c.png"}) {
		t.Errorf("images left: %v", left)
	}
	for n := range page.DOM.Descendants() {
		if n.Data == "picture" {
			t.Error("the still is still in its video")
		}
	}
}

// Only the strip where Chrome draws a video's controls is left out, on the
// screen that it is on, and the rest of the video still counts.
func TestPlayerControlsIgnored(t *testing.T) {
	video := &xhtml.Node{Type: xhtml.ElementNode, Data: "video", DataAtom: atom.Video}
	small := &xhtml.Node{Type: xhtml.ElementNode, Data: "video", DataAtom: atom.Video}
	other := &xhtml.Node{Type: xhtml.ElementNode, Data: "img", DataAtom: atom.Img}
	players := playerControls(map[*xhtml.Node]layout.Geometry{
		video: {Client: image.Rect(0, 200, 100, 400)},
		small: {Client: image.Rect(100, 350, 200, 400)},
		other: {Client: image.Rect(0, 0, 200, 200)},
	})
	ours, shot := image.NewRGBA(image.Rect(0, 0, 200, 200)), image.NewRGBA(image.Rect(0, 0, 200, 200))
	for i := range shot.Pix {
		shot.Pix[i] = 255
	}
	// The strip is 100 by 106 and the small video 100 by 50, of 200 by 200.
	if got, want := pixeldiff.Percent(ours, withoutControls(shot, ours, players, 200), nil), 100-39.0; got != want {
		t.Errorf("on the videos' screen %v%% differs, want %v%%", got, want)
	}
	if got := pixeldiff.Percent(ours, withoutControls(shot, ours, players, 0), nil); got != 100 {
		t.Errorf("on another screen %v%% differs, want all", got)
	}
	if shot.Pix[len(shot.Pix)-2] != 255 {
		t.Error("Chrome's picture was changed")
	}
}

func TestScorePageMeasurement(t *testing.T) {
	results, row := scoreFixture(t)
	for _, dir := range []string{"", t.TempDir()} {
		t.Setenv("BOXES", dir)
		info, pct, err := scorePage(results, filepath.Dir(results), 0, row, 10*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if pct != row.Changed || info.Height != row.Else.Height {
			t.Fatalf("got %v%% at height %d, want %v%% at height %d", pct, info.Height, row.Changed, row.Else.Height)
		}
		if dir == "" && info.measured != nil {
			t.Fatal("measured boxes without BOXES")
		}
		if dir != "" && (info.measured == nil || len(info.measured.boxes) == 0) {
			t.Fatal("missing box measurements")
		}
	}
}

func TestOrderedPages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pages := []int{8, 1, 6, 2, 4, 5, 7, 3, 1}
		release := make(chan struct{})
		started := make(chan int, len(pages))
		var got []int
		go func() {
			for i, s := range orderedPages(pages, func(i int) pageScore {
				started <- i
				if i == 8 {
					<-release
				}
				return pageScore{height: i}
			}) {
				if i != s.height {
					t.Errorf("page %d got score for %d", i, s.height)
				}
				got = append(got, i)
			}
		}()
		synctest.Wait()
		if len(started) != 4 || len(got) != 0 {
			t.Errorf("started %d, reported %v while first page blocked", len(started), got)
		}
		close(release)
		synctest.Wait()
		if !slices.Equal(got, pages) {
			t.Errorf("reported %v, want %v", got, pages)
		}
	})
}

func TestLoadPages(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "results.json")
	if err := os.WriteFile(file, []byte(`[{"Width":390,"Height":844},{"Width":1280,"Height":900}]`), 0600); err != nil {
		t.Fatal(err)
	}
	rows, pages, err := loadPages(file, []string{"2", "1", "2"})
	if err != nil || !slices.Equal(pages, []int{1, 0, 1}) {
		t.Fatal(pages, err)
	}
	i := pages[0]
	if filepath.Base(rows[i].archivePath(dir, i)) != "02-1280x900-responses.zip" || filepath.Base(boxPath(dir, i)) != "02.json" {
		t.Fatal("wrong page filenames")
	}
	if _, all, err := loadPages(file, nil); err != nil || !slices.Equal(all, []int{0, 1}) {
		t.Fatal(all, err)
	}
	if _, _, err := loadPages(file, []string{"3"}); err == nil {
		t.Fatal("accepted missing page")
	}
}

// With FULL every screen is compared, also those below the end of our page and
// on pages whose first screen can't be scored.
func TestScoreScreens(t *testing.T) {
	results, row := scoreFixture(t)
	recordings, ours := filepath.Dir(results), t.TempDir()
	row.Unscored = "Blank Chrome viewport"
	full := t.TempDir()
	t.Setenv("BOXES", "")
	t.Setenv("FULL", full)
	score := func() (float64, error) {
		_, pct, err := scorePage(results, recordings, 0, row, 10*time.Second)
		return pct, err
	}
	if _, err := score(); err == nil {
		t.Error("scored a page without pictures")
	}
	dir := screenDir(full, 0)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	white := image.NewRGBA(image.Rect(0, 0, row.Width, row.Height))
	for i := range white.Pix {
		white.Pix[i] = 255
	}
	below := row.Else.Height + 10
	names := []string{"000000.png", "000720.png", fmt.Sprintf("%06d.png", below)}
	for _, name := range names {
		if err := save(filepath.Join(dir, name), white); err != nil {
			t.Fatal(err)
		}
	}
	if tops, err := screenTops(dir); err != nil || screensHeight(tops, row.Height) != below+row.Height {
		t.Errorf("screens at %v, %v", tops, err)
	}
	t.Setenv("SAVE", ours)
	if pct, err := score(); err != nil || pct != -1 {
		t.Fatalf("got %v%%, %v for blank pictures", pct, err)
	}
	// Our own pictures match, and the one below the page is white.
	for _, name := range names {
		if err := os.Rename(filepath.Join(ours, "01-"+name), filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SAVE", "")
	if pct, err := score(); err != nil || pct != 0 {
		t.Errorf("got %v%%, %v for our own pictures", pct, err)
	}
	second, err := loadReference(filepath.Join(dir, names[1]))
	if err != nil {
		t.Fatal(err)
	}
	if err := save(filepath.Join(dir, names[1]), white); err != nil {
		t.Fatal(err)
	}
	if pct, err := score(); err != nil || pct <= 0 {
		t.Errorf("got %v%%, %v with one picture blank", pct, err)
	}
	if err := save(filepath.Join(dir, names[1]), second); err != nil {
		t.Fatal(err)
	}
	first, err := loadReference(filepath.Join(dir, names[0]))
	if err != nil {
		t.Fatal(err)
	}
	last, err := loadReference(filepath.Join(dir, names[2]))
	if err != nil {
		t.Fatal(err)
	}
	if whiteViewport(second) || !whiteViewport(last) || pixeldiff.Percent(first, second, nil) == 0 {
		t.Error("the screens were not drawn where they start")
	}
}

// Chrome is asked for a screen at a time until the page scrolls no further.
func TestSaveScreens(t *testing.T) {
	for _, tc := range []struct {
		end  int
		want []int
	}{{0, []int{0}}, {200, []int{0, 100, 200}}, {250, []int{0, 100, 200, 250}}} {
		commands, out, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer commands.Close()
		in, replies := io.Pipe()
		go func() {
			defer replies.Close()
			at, early := 0, map[int]bool{}
			for r := bufio.NewReader(commands); ; {
				raw, err := r.ReadBytes(0)
				if err != nil {
					return
				}
				var m struct {
					ID     int
					Method string
					Params struct{ Expression string }
				}
				if err := json.Unmarshal(raw[:len(raw)-1], &m); err != nil {
					t.Error(err)
					return
				}
				if m.Method == "Runtime.evaluate" {
					if _, err := fmt.Sscanf(m.Params.Expression, "scrollTo({top: %d,", &at); err != nil {
						t.Error(err)
					}
					at = min(at, tc.end)
					fmt.Fprintf(replies, `{"id":%d,"result":{"result":{"value":%d}}}`+"\x00", m.ID, at)
				} else {
					// The first picture of each screen is taken too soon.
					data := fmt.Append(nil, at)
					if !early[at] {
						early[at], data = true, []byte("unpainted")
					}
					fmt.Fprintf(replies, `{"id":%d,"result":{"data":"%s"}}`+"\x00", m.ID, base64.StdEncoding.EncodeToString(data))
				}
			}
		}()
		dir := t.TempDir()
		p := pipe{in: bufio.NewReader(in), out: out}
		if err := p.saveScreens(dir, 100); err != nil {
			t.Fatal(err)
		}
		out.Close()
		tops, err := screenTops(dir)
		if err != nil || !slices.Equal(tops, tc.want) {
			t.Errorf("page ending at %d: got %v, %v, want %v", tc.end, tops, err, tc.want)
		}
		for _, top := range tops {
			if b, _ := os.ReadFile(filepath.Join(dir, fmt.Sprintf("%06d.png", top))); string(b) != fmt.Sprint(top) {
				t.Errorf("screen %d was taken at %s", top, b)
			}
		}
	}
}

// A lone sticky bar scrolls with the page to the top, stays there, and leaves
// with the end of its container.
func TestStickyScreens(t *testing.T) {
	list := &paint.List{Bounds: image.Rect(0, 0, 4, 20), Fixed: &paint.List{
		Bounds: image.Rect(0, 0, 4, 4), Sticky: &paint.Sticky{Start: 2, End: 9},
		Commands: []paint.Command{{Bounds: image.Rect(0, 0, 4, 1), Colour: color.RGBA{G: 255, A: 255}}},
	}}
	want := map[int]int{0: 2, 1: 1, 5: 0, 9: 0, 10: -1}
	info := capture{tops: []int{0, 1, 5, 9, 10}, drawn: func(top int, img image.Image) error {
		for y := range 4 {
			bar := img.At(0, y) == color.RGBA{G: 255, A: 255}
			if bar != (y == want[top]) {
				t.Errorf("scrolled %d: row %d has the bar: %v, want it at %d", top, y, bar, want[top])
			}
		}
		return nil
	}}
	if _, err := paintScreens(list, image.Pt(4, 4), 1, &info); err != nil {
		t.Fatal(err)
	}
}

func TestOverlappingScreens(t *testing.T) {
	list := &paint.List{Bounds: image.Rect(0, 0, 4, 10)}
	for i := range 10 {
		list.Commands = append(list.Commands, paint.Command{Bounds: image.Rect(0, i, 4, i+1), Colour: color.RGBA{R: byte(i), A: 255}})
	}
	for _, fixed := range []bool{false, true} {
		if fixed {
			list.Fixed = &paint.List{Bounds: image.Rect(0, 0, 4, 4), Commands: []paint.Command{{Bounds: image.Rect(0, 0, 4, 1), Colour: color.RGBA{G: 255, A: 255}}}}
		}
		var seen []int
		info := capture{tops: []int{0, 4, 6, 3, 0}, drawn: func(top int, img image.Image) error {
			seen = append(seen, top)
			for y := range 4 {
				want := color.RGBA{R: byte(top + y), A: 255}
				if fixed && y == 0 {
					want = color.RGBA{G: 255, A: 255}
				}
				if got := img.At(0, y); got != want {
					t.Fatalf("fixed=%v top=%d row=%d got %v want %v", fixed, top, y, got, want)
				}
			}
			return nil
		}}
		first, err := paintScreens(list, image.Pt(4, 4), 1, &info)
		if err != nil || !slices.Equal(seen, info.tops) || first.RGBAAt(0, 3).R != 3 {
			t.Fatal(seen, err)
		}
	}
}

func TestAutofocus(t *testing.T) {
	page, err := html.Parse([]byte(`<form><input type=hidden autofocus><input id=off autofocus disabled><input id=first autofocus><input id=second autofocus></form>`))
	if err != nil {
		t.Fatal(err)
	}
	autofocus(&page)
	var focused, within []string
	for n := range page.DOM.Descendants() {
		if _, ok := state.Attr(n, state.FocusMark); ok {
			focused = append(focused, attr(n, "id"))
		}
		if _, ok := state.Attr(n, state.FocusWithinMark); ok {
			within = append(within, n.Data)
		}
	}
	if !slices.Equal(focused, []string{"first"}) || !slices.Equal(within, []string{"html", "body", "form", "input"}) {
		t.Errorf("focused %v within %v", focused, within)
	}
}
