package layout

import (
	"image"
	"net/url"
	"reflect"
	"strings"
	"testing"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/render/box"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

func movingPrepared(t testing.TB, css, body string) *Prepared {
	t.Helper()
	root, err := html.Parse(strings.NewReader("<!doctype html><style>" + css + "</style>" + body))
	if err != nil {
		t.Fatal(err)
	}
	p := &Prepared{Page: &document.Page{DOM: root}, Width: 400, ViewportHeight: 300, Motion: &styles.Motion{}}
	p.PrepareRenderStyles()
	return p
}

// A frame has to be what laying the whole page out again would give, whether
// it was only painted again or not.
func TestAdvanceMatchesLayout(t *testing.T) {
	for _, tt := range []struct {
		name, css, body string
		painted         bool // the layout is kept
	}{
		{"opacity", `@keyframes k{from{opacity:0}to{opacity:1}} div{animation:k 1s}`, `<div>one <b>two</b></div>`, true},
		{"colour", `@keyframes k{from{color:red}to{color:blue}} div{animation:k 1s}`, `<div>one<p>two</p><u>three</u><button>four</button></div>`, true},
		{"spin", `@keyframes k{from{transform:rotate(0)}to{transform:rotate(360deg)}} div{animation:k 1s linear;width:50px;height:50px;border:3px solid red}`, `<div>x</div>`, true},
		{"before", `@keyframes k{from{background:red}to{background:blue}} div::before{content:"a";animation:k 1s}`, `<div>x</div>`, true},
		{"button", `@keyframes k{from{background:red}to{background:blue}} button{animation:k 1s;border-radius:4px}`, `<button>go</button>`, true},
		{"border", `@keyframes k{from{border-color:red}to{border-color:blue}} td{animation:k 1s;border:1px solid}table{border-collapse:collapse}`, `<table><tr><td>x</table>`, false},
		{"width", `@keyframes k{from{width:10px}to{width:300px}} div{animation:k 1s;background:red}`, `<div>one two three</div><p>after`, false},
		{"numbers", `@keyframes k{from{color:red}to{color:blue}} ol{animation:k 1s}`, `<ol><li>one<li>two</ol>`, false},
		{"display", `@keyframes k{from{display:none}to{display:block}} div{animation:k 1s;height:50px;background:red}`, `<div>x</div>`, true},
	} {
		p := movingPrepared(t, tt.css, tt.body)
		if _, err := p.LayoutViewport(400, 300, 1); err != nil {
			t.Fatal(err)
		}
		var last *box.Result
		for _, now := range []float64{0.2, 0.5, 0.7, 1.5} {
			list, err := p.Advance(now, nil, 400, 300, 1)
			if err != nil || list == nil {
				t.Fatalf("%s: no frame at %v: %v", tt.name, now, err)
			}
			if last != nil && now < 1 && (last == p.kept.laid) != tt.painted {
				t.Errorf("%s at %v: layout kept is %v, want %v", tt.name, now, !tt.painted, tt.painted)
			}
			last = p.kept.laid
			fresh, err := p.layoutViewport(400, 300, 1, recordNone)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(list.Commands, fresh.Commands) || !reflect.DeepEqual(list.Links, fresh.Links) {
				t.Errorf("%s at %v: the frame differs from a new layout", tt.name, now)
			}
		}
		if list, _ := p.Advance(5, nil, 400, 300, 1); list != nil {
			t.Errorf("%s: the page still moves once it is at rest", tt.name)
		}
	}
}

func TestStillPageHasNoFrames(t *testing.T) {
	p := movingPrepared(t, `p{color:red}`, `<p>x`)
	if _, err := p.LayoutViewport(400, 300, 1); err != nil {
		t.Fatal(err)
	}
	if list, err := p.Advance(3, nil, 400, 300, 1); list != nil || err != nil || p.kept != nil {
		t.Errorf("a page at rest gave %v, %v", list, err)
	}
}

// A pointer repaint and a subsequent script edit should both use the layout
// of the displayed page, without keeping a second full set of boxes.
func TestScriptedPageKeepsOneLayout(t *testing.T) {
	page := func() *Prepared {
		p := movingPrepared(t, "a:hover{color:red}", "<a href=x>toggle</a>")
		p.Scripted = true
		return p
	}
	p := page()
	list, err := p.LayoutViewport(400, 300, 1)
	if err != nil || p.kept == nil {
		t.Fatalf("initial layout not retained: %v", err)
	}
	first := p.kept.laid
	edits := p.Point(list, Pointer{Page: image.Pt(12, 14)})
	if next, err := p.Advance(1, edits, 400, 300, 1); err != nil || next == nil || p.kept.laid != first {
		t.Fatalf("hover did not repaint the initial layout: %v", err)
	}
	after := page()
	after.Follow(p, nil)
	if p.kept != nil || after.before == nil || after.before.laid != first {
		t.Fatal("did not transfer the displayed layout")
	}
	if _, err := after.LayoutViewport(400, 300, 1); err != nil || p.Styles != nil {
		t.Fatalf("old styles still retained after relayout: %v", err)
	}
	after.Forget()
	if after.kept != nil {
		t.Fatal("layout still retained")
	}
}

func BenchmarkAdvance(b *testing.B) {
	root, _ := html.Parse(strings.NewReader(`<!doctype html><style>@keyframes k{from{transform:rotate(0)}to{transform:rotate(360deg)}} #a{animation:k 1s linear infinite}</style><div id=a>x</div>` + strings.Repeat("<p>Some <a href=x>words</a> to lay out</p>", 2000)))
	p := &Prepared{Page: &document.Page{DOM: root}, Width: 400, ViewportHeight: 300, Motion: &styles.Motion{}}
	p.PrepareRenderStyles()
	var list *paint.List
	now := 0.
	for b.Loop() {
		now += 1. / 60
		list, _ = p.Advance(now, nil, 400, 300, 1)
	}
	if list == nil || list.Bounds == (image.Rectangle{}) {
		b.Fatal("no frame")
	}
}

// A gradient that refers to a registered custom property turns with it.
func TestAnimatedPropertyMovesGradient(t *testing.T) {
	const property = `@property --angle{syntax:"<angle>";inherits:false;initial-value:0deg} div{width:50px;height:50px;background:linear-gradient(var(--angle),red,blue)} `
	for name, css := range map[string]string{
		"keyframes":    `@keyframes k{to{--angle:360deg}} div{animation:k 1s linear infinite}`,
		"pseudo":       `@keyframes k{to{--angle:360deg}} div::before{content:"";display:block;width:9px;height:9px;background:conic-gradient(from var(--angle),red,blue);animation:k 1s linear infinite}`,
		"unregistered": `@keyframes k{to{--other:360deg}} div{animation:k 1s linear infinite;background:linear-gradient(var(--other,0deg),red,blue)}`,
	} {
		p := movingPrepared(t, property+css, `<div></div>`)
		if _, err := p.LayoutViewport(400, 300, 1); err != nil {
			t.Fatal(err)
		}
		var frames []*paint.List
		for _, now := range []float64{0.1, 0.2, 0.3} {
			list, err := p.Advance(now, nil, 400, 300, 1)
			if err != nil {
				t.Fatal(err)
			}
			if list != nil {
				frames = append(frames, list)
			}
		}
		moves := len(frames) == 3 && !reflect.DeepEqual(frames[0], frames[1]) && !reflect.DeepEqual(frames[1], frames[2])
		if moves != (name != "unregistered") {
			t.Errorf("%s: %d frames, moving %v", name, len(frames), moves)
		}
	}
}

func TestRetainedLinksFollowChanges(t *testing.T) {
	p := movingPrepared(t, "", "")
	p.Page.URL = &url.URL{Scheme: "https", Host: "example.org"}
	p.Page.BaseURL = p.Page.URL
	link := p.resolveLinks(true)
	n := &html.Node{Type: html.ElementNode, Data: "a", Attr: []html.Attribute{{Key: "href", Val: "one"}}}
	first := link(n)
	if first == nil || link(n) != first {
		t.Fatal("link was not retained")
	}
	n.Attr[0].Val = "two"
	if u := link(n); u == nil || u.Path != "/two" {
		t.Fatal(u)
	}
	p.Page.BaseURL.Path = "/next/"
	if u := link(n); u == nil || u.Path != "/next/two" {
		t.Fatal(u)
	}
	if first.Path != "/one" {
		t.Fatal("old frame changed")
	}
}
