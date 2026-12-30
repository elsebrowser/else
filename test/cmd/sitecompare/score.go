package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/test/pixeldiff"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var replaced = map[string]bool{"img": true, "svg": true, "input": true, "button": true, "select": true, "textarea": true, "video": true, "iframe": true, "canvas": true, "picture": true, "object": true, "audio": true}
var tables = map[string]bool{"table": true, "tbody": true, "thead": true, "tfoot": true, "tr": true, "td": true, "th": true, "caption": true}

// measured is what -score needs of a page once it is laid out.
type measured struct {
	root     *html.Node
	computed styles.Map
	boxes    map[*html.Node]layout.Geometry
}

// chromeBox is one element from sitecompare -boxes.
type chromeBox struct {
	Path, Display, Position, Float string
	X, Y, W, H                     float64
	Lines                          int
}

func (b chromeBox) inline() bool { return b.Display == "inline" }

func loadBoxes(file string) (map[string]chromeBox, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var list []chromeBox
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	out := make(map[string]chromeBox, len(list))
	for _, b := range list {
		if b.W > 0 && b.H > 0 {
			out[b.Path] = b
		}
	}
	return out, nil
}

// paths names every element by its path of child indexes, as boxes.js does.
func paths(root *html.Node) map[*html.Node]string {
	out := map[*html.Node]string{}
	var visit func(*html.Node, string)
	visit = func(n *html.Node, path string) {
		out[n] = path
		if n.Data == "svg" {
			return
		}
		i := 0
		for k := range n.ChildNodes() {
			if k.Type == html.ElementNode {
				visit(k, path+"/"+k.Data+strconv.Itoa(i))
				i++
			}
		}
	}
	for n := range root.Descendants() {
		if n.Type == html.ElementNode && n.Data == "html" {
			visit(n, "html")
			break
		}
	}
	return out
}

// agrees compares a box with Chrome's, each measured from the nearest
// ancestor that has a box in both, so a shift of the page counts once.
// Chrome reports the font's content area for an inline box where Else
// may use another font's, so inline boxes are compared by their vertical
// centre instead of their top and height. Replaced boxes keep their height.
func agrees(n *html.Node, names map[*html.Node]string, chrome map[string]chromeBox, boxes func(*html.Node) image.Rectangle, tol float64) (ok, present bool) {
	a, r := chrome[names[n]], boxes(n)
	if r.Empty() {
		return false, false
	}
	var ox, oy, ex, ey float64
	for p := n.Parent; p != nil; p = p.Parent {
		c, has := chrome[names[p]]
		if e := boxes(p); has && !e.Empty() && !c.inline() {
			ox, oy, ex, ey = c.X, c.Y, float64(e.Min.X), float64(e.Min.Y)
			break
		}
	}
	near := func(x, y float64) bool { return math.Abs(x-y) <= tol }
	ok = near(a.W, float64(r.Dx())) && near(a.X-ox, float64(r.Min.X)-ex)
	if a.inline() && !replaced[n.Data] {
		return ok && near(a.Y+a.H/2-oy, float64(r.Min.Y+r.Max.Y)/2-ey), true
	}
	return ok && near(a.H, float64(r.Dy())) && near(a.Y-oy, float64(r.Min.Y)-ey), true
}

// tally counts the elements whose boxes agree with Chrome's.
type tally struct{ boxes, near, absent int }

func (t *tally) add(o tally) {
	t.boxes, t.near, t.absent = t.boxes+o.boxes, t.near+o.near, t.absent+o.absent
}

func (t tally) String() string {
	return fmt.Sprintf("%6d boxes  %5.1f%% agree  %d absent", t.boxes, 100*float64(t.near)/float64(max(1, t.boxes)), t.absent)
}

func againstChrome(root *html.Node, computed styles.Map, chrome map[string]chromeBox, boxes func(*html.Node) image.Rectangle, tol float64, kinds map[string]*tally, page int, dump io.Writer) tally {
	names := paths(root)
	var t tally
	for n := range root.Descendants() {
		b, ok := chrome[names[n]]
		if n.Type != html.ElementNode || names[n] == "" || !ok {
			continue
		}
		one := tally{boxes: 1}
		near, present := agrees(n, names, chrome, boxes, tol)
		if near {
			one.near = 1
		}
		if !present {
			one.absent = 1
		}
		t.add(one)
		k := kind(n, computed[n], b)
		if kinds[k] == nil {
			kinds[k] = &tally{}
		}
		kinds[k].add(one)
		r := boxes(n)
		if dump != nil {
			fmt.Fprintf(dump, "%d\t%s\t%q\t%s\t%s\t%g %g %g %g\t%d %d %d %d\t%t\n", page, names[n], elementPath(n), k, b.Display, b.X, b.Y, b.W, b.H, r.Min.X, r.Min.Y, r.Dx(), r.Dy(), near)
		}
		if os.Getenv("SHOW") == k && !near {
			fmt.Printf("  %s chrome (%.0f,%.0f)+%.0fx%.0f else %v\n", elementPath(n), b.X, b.Y, b.W, b.H, r)
		}
	}
	return t
}

func kind(n *html.Node, c styles.Computed, b chromeBox) string {
	switch {
	case replaced[n.Data]:
		return "replaced or control"
	case tables[n.Data] || c.Table || c.TableCell:
		return "table"
	case b.Position == "absolute" || b.Position == "fixed":
		return "positioned"
	case b.Float != "none" && b.Float != "":
		return "float"
	case n.Data == "li" || n.Data == "ul" || n.Data == "ol":
		return "list"
	}
	return b.Display
}

func printKinds(kinds map[string]*tally) {
	names := make([]string, 0, len(kinds))
	for k := range kinds {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool { return kinds[names[i]].boxes > kinds[names[j]].boxes })
	for _, k := range names {
		if kinds[k].boxes >= 20 {
			fmt.Printf("%-20s %v\n", k, *kinds[k])
		}
	}
}

func elementPath(n *html.Node) string {
	out := ""
	for a := n; a != nil && a.Type == html.ElementNode && len(out) < 90; a = a.Parent {
		part := a.Data
		if v, ok := state.Attr(a, "class"); ok && v != "" {
			part += "." + v
		}
		out = part + " > " + out
	}
	return out
}

// scorePage lays out one recorded page and compares its viewport with Chrome's
// saved screenshot, or every screen with those that FULL names. A page with no
// usable screenshot has -1% of pixels changed.
func scorePage(results, recordings string, i int, r result, timeout time.Duration) (capture, float64, error) {
	info := capture{mode: "replay", emptyPlayers: true}
	if os.Getenv("BOXES") != "" {
		info.measured = &measured{}
	}
	var err error
	info.archive, err = os.ReadFile(r.archivePath(recordings, i))
	if err != nil {
		return info, 0, err
	}
	var changed float64
	blank := true
	full := os.Getenv("FULL")
	if full != "" {
		if info.tops, err = screenTops(screenDir(full, i)); err != nil {
			return info, 0, err
		}
		info.drawn = func(top int, img image.Image) error {
			name := fmt.Sprintf("%06d.png", top)
			shot, err := loadReference(filepath.Join(screenDir(full, i), name))
			if err != nil {
				return err
			}
			if shot.Bounds() != img.Bounds() {
				return fmt.Errorf("unexpected screenshot dimensions %v", shot.Bounds())
			}
			blank = blank && whiteViewport(shot)
			changed += pixeldiff.Percent(img, withoutControls(shot, img, info.players, top), nil)
			if dir := os.Getenv("SAVE"); dir != "" {
				return save(filepath.Join(dir, fmt.Sprintf("%02d-%s", i+1, name)), img)
			}
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	img, err := render(ctx, r.URL, image.Pt(r.Width, r.Height), 1, false, &info, nil)
	if err != nil {
		return info, 0, err
	}
	if dir := os.Getenv("SAVE"); dir != "" {
		if err := save(filepath.Join(dir, fmt.Sprintf("%02d.png", i+1)), img); err != nil {
			return info, 0, err
		}
	}
	if full != "" {
		if blank {
			return info, -1, nil // nothing shows without JavaScript
		}
		return info, changed / float64(len(info.tops)), nil
	}
	// Else has no quirks mode, so a screenshot of one is no reference.
	if info.changed && info.HTML != r.Chrome.HTML {
		return info, 0, fmt.Errorf("Chrome's screenshot is from quirks mode, use -replay on this page for one with a doctype")
	}
	if r.Unscored != "" {
		return info, -1, nil
	}
	shot, err := loadReference(filepath.Join(filepath.Dir(results), r.Chrome.File))
	if err != nil {
		return info, 0, err
	}
	if shot.Bounds() != img.Bounds() {
		return info, 0, fmt.Errorf("unexpected screenshot dimensions %v", shot.Bounds())
	}
	pct := pixeldiff.Percent(img, withoutControls(shot, img, info.players, 0), nil)
	return info, pct, nil
}

func hasVideo(root *html.Node) bool {
	for n := range root.Descendants() {
		if n.DataAtom == atom.Video {
			return true
		}
	}
	return false
}

// playerControls lists the strips along the bottom of videos where Chrome
// draws its controls, in page coordinates. Ours leave out details such as the
// length of the video, and small videos have none.
func playerControls(boxes map[*html.Node]layout.Geometry) []image.Rectangle {
	var out []image.Rectangle
	for n, g := range boxes {
		r := g.Client
		if n.DataAtom != atom.Video || r.Empty() {
			continue
		}
		r.Min.Y = max(r.Min.Y, r.Max.Y-decoration.PlayerShade)
		out = append(out, r)
	}
	return out
}

// withoutControls returns Chrome's picture of the screen at top with ours in
// place of its video controls, so that they never count as different.
func withoutControls(shot, ours image.Image, players []image.Rectangle, top int) image.Image {
	var out *image.RGBA
	for _, r := range players {
		r = r.Sub(image.Pt(0, top)).Intersect(shot.Bounds())
		if r.Empty() {
			continue
		}
		if out == nil {
			out = image.NewRGBA(shot.Bounds())
			draw.Draw(out, out.Rect, shot, out.Rect.Min, draw.Src)
		}
		draw.Draw(out, r, ours, r.Min, draw.Src)
	}
	if out == nil {
		return shot
	}
	return out
}

// emptyPlayers takes the pictures out of videos that have no poster. Else
// shows the first of them as a still. Chrome leaves the player empty, and the
// screens that -score compares with are Chrome's.
//
// A video with a crossorigin attribute loses its poster too. Chrome shows that
// only if the server allowed it for the page, which recordings never asked.
func emptyPlayers(page *document.Page) {
	var stills []*html.Node
	refused := map[*html.Node]bool{}
	for n := range page.DOM.Descendants() {
		if _, cors := state.Attr(n, "crossorigin"); cors && n.DataAtom == atom.Video {
			refused[n] = true
			n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool { return a.Key == "poster" })
		}
		if poster, _ := state.Attr(n, "poster"); n.DataAtom != atom.Video || strings.TrimSpace(poster) != "" {
			continue
		}
		for c := range n.ChildNodes() {
			if c.DataAtom == atom.Img || c.DataAtom == atom.Picture {
				stills = append(stills, c)
			}
		}
	}
	for _, still := range stills {
		still.Parent.RemoveChild(still)
	}
	page.Images = slices.DeleteFunc(page.Images, func(i document.Image) bool {
		if refused[i.Node] {
			return true
		}
		top := i.Node
		for top.Parent != nil {
			top = top.Parent
		}
		return top != page.DOM
	})
}

// screenTops lists where the screens in a directory written by -full start.
func screenTops(dir string) ([]int, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.png"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no pictures in %s, write them with -full", dir)
	}
	var tops []int
	for _, f := range files {
		top, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(f), ".png"))
		if err != nil {
			return nil, err
		}
		tops = append(tops, top)
	}
	return tops, nil
}

// screensHeight is how tall Chrome's page was when the screens that start at
// tops were taken, which may be after its height was recorded.
func screensHeight(tops []int, window int) int { return slices.Max(tops) + window }

type pageScore struct {
	height   int
	chrome   int // the height of Chrome's page
	measured *measured
	pct      float64
	err      error
}

// score lays out recorded pages, without Chrome or the app, and compares them
// with recorded Chrome output: viewport pixels and page height always, and
// element boxes when BOXES names a directory written by -boxes. FULL names one
// written by -full, to compare every screen of a page. TOL is the
// tolerance in pixels, SAVE a directory for our screenshots, SHOW a kind of
// element whose mismatches are printed, and DUMP a file for one line per
// element: page, path, name, kind, display, both boxes and whether they agree.
func score(args []string, timeout time.Duration) error {
	if len(args) < 2 {
		return fmt.Errorf("-score takes RESULTS.json RECORDINGS-DIR [PAGE-NUMBER ...]")
	}
	rows, pages, err := loadPages(args[0], args[2:])
	if err != nil {
		return err
	}
	tol, err := strconv.ParseFloat(cmp.Or(os.Getenv("TOL"), "2"), 64)
	if err != nil {
		return err
	}
	var dump io.Writer
	if name := os.Getenv("DUMP"); name != "" {
		f, err := os.Create(name)
		if err != nil {
			return err
		}
		defer f.Close()
		dump = f
	}
	scores := orderedPages(pages, func(i int) pageScore {
		info, pct, err := scorePage(args[0], args[1], i, rows[i], timeout)
		if err != nil {
			return pageScore{err: err}
		}
		chrome := rows[i].Chrome.Height
		if len(info.tops) > 0 {
			chrome = screensHeight(info.tops, rows[i].Height)
		}
		return pageScore{height: info.Height, chrome: chrome, measured: info.measured, pct: pct}
	})
	kinds := map[string]*tally{}
	var total tally
	var pixels, heights float64
	var laid, scored int
	fmt.Printf("%-3s %-40s %5s | %8s | %7s %7s\n", "", "page", "width", "% pixels", "height", "error")
	for i, o := range scores {
		r := rows[i]
		if o.err != nil {
			fmt.Printf("%2d  %-40.40s %5d failed: %v\n", i+1, r.URL, r.Width, o.err)
			continue
		}
		if o.pct >= 0 {
			pixels += o.pct
			scored++
		}
		laid++
		// Chrome reports a page as at least as tall as its window.
		off := max(r.Height, o.height) - o.chrome
		heights += 100 * math.Abs(float64(off)) / float64(o.chrome)
		fmt.Printf("%2d  %-40.40s %5d | %8.1f | %7d %+7d\n", i+1, r.URL, r.Width, o.pct, o.chrome, off)
		if dir := os.Getenv("BOXES"); dir != "" {
			boxes, err := loadBoxes(boxPath(dir, i))
			if err != nil {
				fmt.Printf("    no Chrome boxes: %v\n", err)
				continue
			}
			m := o.measured
			t := againstChrome(m.root, m.computed, boxes, func(n *html.Node) image.Rectangle { return m.boxes[n].Bounds }, tol, kinds, i+1, dump)
			fmt.Printf("    %v\n", t)
			total.add(t)
		}
	}
	fmt.Printf("\nmean pixels differing over %d viewports: %.1f%%\n", scored, pixels/float64(max(1, scored)))
	fmt.Printf("mean page height error over %d pages: %.1f%%\n", laid, heights/float64(max(1, laid)))
	if total.boxes > 0 {
		fmt.Printf("\nelement boxes within %gpx of Chrome's:\n%-20s %v\n", tol, "all", total)
		printKinds(kinds)
	}
	return nil
}

// autofocus gives the focus to the first control that asks for it when the
// page loads, as Chrome has in the screens that -score compares with. In the
// app the reader chooses where to type.
func autofocus(page *document.Page) {
	for n := range page.DOM.Descendants() {
		if _, asks := state.Attr(n, "autofocus"); !asks || n.Type != html.ElementNode {
			continue
		}
		switch n.DataAtom {
		case atom.Input, atom.Textarea, atom.Select, atom.Button:
		default:
			continue
		}
		if _, off := state.Attr(n, "disabled"); off || strings.EqualFold(attr(n, "type"), "hidden") {
			continue
		}
		n.Attr = append(n.Attr, html.Attribute{Key: state.FocusMark, Val: "visible"})
		for up := n; up != nil && up.Type == html.ElementNode; up = up.Parent {
			up.Attr = append(up.Attr, html.Attribute{Key: state.FocusWithinMark})
		}
		return
	}
}

func attr(n *html.Node, key string) string {
	v, _ := state.Attr(n, key)
	return v
}
