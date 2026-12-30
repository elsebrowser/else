package box

import (
	"image"
	"strings"
	"testing"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/typography"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func layBroken(t *testing.T, src string, broken bool) map[string]*Fragment {
	t.Helper()
	root, err := html.Parse(strings.NewReader("<!doctype html><style>body{margin:0;font-size:16px;line-height:24px}p{margin:0}</style>" + src))
	if err != nil {
		t.Fatal(err)
	}
	failed := map[*html.Node]bool{}
	for n := range root.Descendants() {
		if n.DataAtom == atom.Img {
			failed[n] = broken
		}
	}
	r := Layout(Page{Root: root, Styles: styles.Compute(root), Broken: failed, Width: 800, Height: 600})
	found := map[string]*Fragment{}
	var walk func(*Fragment, point)
	walk = func(f *Fragment, _ point) {
		if f.Box.Node != nil {
			if id, ok := state.Attr(f.Box.Node, "id"); ok {
				found[id] = f
			}
		}
		f.each(walk)
	}
	walk(r.Root, point{})
	return found
}

func TestBrokenPictures(t *testing.T) {
	got := layBroken(t, `<p><img id=bare> <img id=wide width=80> <img id=sized width=80 height=40><img id=empty alt="" width=80 height=40></p>
		<p><img id=text alt=Go width=80 height=40></p>
		<img id=block alt=Go style="display:block;width:50px;height:60px"><img id=float alt=Go style="float:left;width:60px;height:30px">`, true)
	for id, want := range map[string]image.Point{
		"bare": {16, 16}, "wide": {16, 16}, "sized": {80, 40}, "empty": {80, 40}, "block": {50, 60}, "float": {60, 30},
	} {
		if f := got[id]; f == nil || f.Size != pt(px(want.X), px(want.Y)) {
			t.Errorf("%s: %+v", id, f)
		}
	}
	if f := got["text"]; f == nil || f.Size.Y != px(24) || f.Size.X <= px(16) || f.Size.X >= px(80) {
		t.Errorf("text: %+v", f)
	}
	if got["empty"].Box.Broken || !got["sized"].Box.Broken {
		t.Error("a frame is drawn for an empty alt, or not for a missing one")
	}
	got = layBroken(t, `<style>img{width:100%;height:auto}</style><div style="width:200px"><img id=inline alt=Go width=80 height=40>
		<img id=block alt=Go width=80 height=40 style="display:block"><div style="display:flex"><img id=item alt=Go width=80 height=40 style="height:100%"></div>
		<img id=auto alt=Go width=80 height=40 style="display:block;aspect-ratio:auto"><img id=ratio alt=Go style="display:block;aspect-ratio:auto 4/1"></div>`, true)
	for id, want := range map[string]int{"inline": 24, "block": 100, "item": 100, "auto": 24, "ratio": 50} {
		if f := got[id]; f == nil || f.Size.Y != px(want) {
			t.Errorf("%s: %+v, want %d tall", id, f, want)
		}
	}
	got = layBroken(t, `<img id=text alt=Go width=80 height=40>`, false)
	if f := got["text"]; f == nil || f.Size != pt(px(80), px(40)) {
		t.Errorf("before it fails: %+v", f)
	}
}

func TestBrokenPictureCSSSize(t *testing.T) {
	got := layBroken(t, `<img id=wide style="width:30px"><img id=tall style="height:30px"><img id=block style="display:block;height:30px">`, true)
	for _, id := range []string{"wide", "tall", "block"} {
		if got[id].Size != pt(px(30), px(30)) {
			t.Errorf("%s: %v", id, got[id].Size)
		}
	}
}

func TestTextBoxTrim(t *testing.T) {
	got := layBroken(t, `<p id=plain>A<p id=cap style="text-box:trim-both cap alphabetic">A
		<p id=start style="text-box:trim-start cap alphabetic">A<p id=end style="text-box:trim-end cap alphabetic">A
		<div id=outer style="text-box:trim-both cap alphabetic"><p id=one>A<p id=two>A<p id=three>A</div>`, false)
	size := func(id string) unit { return got[id].Size.Y }
	above, below := size("plain")-size("start"), size("plain")-size("end")
	if size("plain") != px(24) || above <= 0 || below <= 0 || size("cap") != px(24)-above-below {
		t.Errorf("trimmed %v and %v, both %v", above, below, size("cap"))
	}
	if size("one") != px(24)-above || size("two") != px(24) || size("three") != px(24)-below || size("outer") != px(72)-above-below {
		t.Errorf("nested: %v, %v, %v in %v", size("one"), size("two"), size("three"), size("outer"))
	}
	if l := got["cap"].Lines[0]; l.Top+l.Ascent != size("cap") {
		t.Errorf("baseline at %v of %v", l.Top+l.Ascent, size("cap"))
	}
}

func TestSmallBrokenPicturesAreBlank(t *testing.T) {
	for size, want := range map[int]int{8: 0, 9: 5} {
		if got := len(decoration.BrokenPicture(nil, image.Rect(0, 0, 40, size))); got != want {
			t.Errorf("%dpx tall: %d commands, want %d", size, got, want)
		}
	}
}

// Half an x and half of a box are each cut to 64ths before they are added.
func TestMiddleHalves(t *testing.T) {
	e := &engine{faces: typography.Faces{}, zoom: 1}
	for size := 14.0; size < 20; size++ {
		c := styles.Computed{Vertical: "middle"}
		c.Size = size
		b := &Box{Style: &c, Parent: &Box{Style: &c}}
		centre := e.raise(b, extent{})
		for own, want := range map[extent]unit{{8, 3}: -2, {8, 4}: -2, {8, 5}: -1, {3, 8}: 2} {
			if got := e.raise(b, own) - centre; got != want {
				t.Errorf("%vpx: %v moves by %d, want %d", size, own, got, want)
			}
		}
	}
}

func TestVerticalTextBoxTrim(t *testing.T) {
	for _, mode := range []string{"vertical-lr", "vertical-rl"} {
		got := layBroken(t, "<style>p{writing-mode:"+mode+";line-height:60px;text-box-edge:cap alphabetic}</style>"+`<p id=plain>A<p id=start style="text-box-trim:trim-start">A<p id=end style="text-box-trim:trim-end">A<p id=both style="text-box-trim:trim-both">A`, false)
		width := func(id string) unit { return got[id].Size.X }
		start, end := width("plain")-width("start"), width("plain")-width("end")
		if width("plain") != px(60) || start <= 0 || end <= 0 || width("both") != px(60)-start-end {
			t.Errorf("%s trimmed %v and %v, both width %v", mode, start, end, width("both"))
		}
	}
}

func TestTextBoxTrimClamp(t *testing.T) {
	got := layBroken(t, `<style>p{font:16px/60px serif;text-box-trim:trim-end}</style>
 <p id=ref>A<br>B<p id=auto style="line-clamp:auto;max-height:110px">A<br>B<br>C
 <p id=empty style="line-clamp:auto;max-height:5px">A<br>B
 <p id=fixed style="line-clamp:2">A<br>B<br>C`, false)
	for _, id := range []string{"fixed", "auto"} {
		if f := got[id]; len(f.Lines) != 2 || f.Size.Y != got["ref"].Size.Y {
			t.Errorf("%s has %d lines in %v, want two in %v", id, len(f.Lines), f.Size.Y, got["ref"].Size.Y)
		}
	}
	if f := got["empty"]; len(f.Lines) != 0 || f.Size.Y != 0 {
		t.Errorf("clamp before first line has %d lines in %v", len(f.Lines), f.Size.Y)
	}
}

func TestTextBoxTrimColumns(t *testing.T) {
	got := layBroken(t, `<div id=col style="columns:2;column-fill:auto;line-height:60px;height:90px;orphans:1;widows:1;text-box-trim:trim-both">A<br>B<br>C<br>D</div>`, false)
	lines := got["col"].Lines
	if len(lines) != 4 || lines[0].Top >= 0 || lines[0].Top != lines[2].Top || lines[2].Left <= lines[0].Left || lines[1].Left != lines[0].Left {
		t.Errorf("unexpected column lines %d", len(lines))
	}
}

func TestTextBoxTrimAroundBlock(t *testing.T) {
	got := layBroken(t, `<style>p,div{line-height:60px;text-box-trim:trim-start}</style><p id=plain>X</p><div id=split><span><section>X</section></span></div><div id=float><i style="float:left;width:5px;height:40px"></i>X<br style="clear:both"></div>`, false)
	if got["split"].Size.Y != got["plain"].Size.Y || got["plain"].Size.Y >= px(60) {
		t.Errorf("split inline height %v, plain %v", got["split"].Size.Y, got["plain"].Size.Y)
	}
	if f := got["float"]; len(f.Children) != 1 || f.Children[0].Pos.Y != f.Lines[0].Top {
		t.Error("float did not follow trimmed line")
	}
}
