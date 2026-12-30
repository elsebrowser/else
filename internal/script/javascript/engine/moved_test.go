package engine

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

func TestDetachedAnimationKeepsLayout(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<main></main><div></div>`))
	d := newDOM(doc, protocol.Window{Width: 600, Height: 400})
	body := doc.LastChild.LastChild
	target := body.LastChild
	body.RemoveChild(target)

	// The animation cleanup pass reads a removed target before cancelling it.
	rows, err := d.animationRows(target, "::after")
	if err != nil || len(rows) != 2 || rows[0] != false || rows[1] != "" {
		t.Fatal(rows, err)
	}
	if d.styles != nil {
		t.Error("reading a detached animation styled the page")
	}
	if err := d.layout(doc); err != nil {
		t.Fatal(err)
	}
	const cancelled = `[{"pseudo":"::after","name":"fade","off":true}]`
	if err := d.play(target, cancelled); err != nil {
		t.Fatal(err)
	}
	if d.boxes == nil || len(d.motion.Script.Played[target]) != 1 {
		t.Fatal("cancelling a detached animation lost the layout or animation state")
	}
	if err := d.play(body.FirstChild, cancelled); err != nil {
		t.Fatal(err)
	}
	if d.boxes != nil {
		t.Fatal("kept stale boxes for a connected animation")
	}
}

// Other animations advance the timeline even when this one stays cancelled.
func TestRepeatedAnimationSampleKeepsLayout(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<nav>links</nav>`))
	d := newDOM(doc, protocol.Window{Width: 600, Height: 400})
	nav := doc.LastChild.LastChild.FirstChild
	for _, sample := range []string{
		`[{"name":"pulse","off":true,"frames":[]}]`,
		`[{"name":"pulse","at":0.5,"frames":[{"at":0,"values":{"opacity":"0"}}]}]`,
		`[]`,
	} {
		if err := d.play(nav, sample); err != nil || d.boxes != nil {
			t.Fatal("changed sample retained layout", sample, err)
		}
		if err := d.layout(nav); err != nil {
			t.Fatal(err)
		}
		if err := d.play(nav, sample); err != nil || d.boxes == nil {
			t.Fatal("identical sample dropped layout", sample, err)
		}
	}
}

func TestSizesLeaveTransformsOut(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>#a{width:100px;height:40px;transform:scale(.5)}#b{position:absolute;width:50%}</style><div id="a"></div><div id="c" style="width:80px"><div id="b"></div></div>`))
	err := runInline(t, []string{`
 const a = document.getElementById("a"), b = document.getElementById("b"), c = document.getElementById("c");
 const is = (what, got, want) => { if (String(got) !== String(want)) throw Error(what + ": " + got + ", not " + want); };
 is("offset", [a.offsetWidth, a.offsetHeight, a.clientWidth], [100, 40, 100]);
 is("bounds", [a.getBoundingClientRect().width], [50]);
 a.style.transform = "translate(50%, 10px) scale(.5)";
 is("percentage", getComputedStyle(a).transform, "matrix(0.5, 0, 0, 0.5, 50, 10)");
 is("still", [a.offsetWidth, a.getBoundingClientRect().width], [100, 50]);
 a.style.transform = "translateX(10%)";
 a.style.width = "200px";
 is("wider", [a.offsetWidth, getComputedStyle(a).transform], [200, "matrix(1, 0, 0, 1, 20, 0)"]);
 const wide = b.offsetWidth;
 c.style.transform = "translateX(1px)";
 is("held", b.offsetWidth, 40);
 if (wide === 40) throw Error("held before");
 c.style.transform = "translateX(2px)";
 is("still held", b.offsetWidth, 40);
 c.style.transform = "none";
 is("let go", b.offsetWidth, wide);
 a.style.opacity = ".5"; a.style.display = "none";
 is("hidden", a.offsetWidth, 0);
 `}, doc, protocol.Window{Width: 600, Height: 400})
	if err != nil {
		t.Fatal(err)
	}
}

// The pointer has to leave the styles that a whole cascade gives.
func TestPointedStyles(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>li:hover>p{color:red}li:hover+li{color:blue}ul:not(:hover) i{color:green}a:active{color:lime}</style>
<ul><li id="a"><p>1</p><a>2</a></li><li id="b"><p>3</p><i>4</i></li></ul><section id="s"><b>5</b></section>`))
	d := newDOM(doc, protocol.Window{Width: 600, Height: 400})
	find := func(name string) *html.Node {
		for n := range doc.Descendants() {
			if n.Data == name {
				return n
			}
		}
		return nil
	}
	colours := func() map[*html.Node]style.Computed {
		if _, _, err := d.computed(find("b"), ""); err != nil {
			t.Fatal(err)
		}
		return maps.Clone(d.styles)
	}
	colours()
	for _, step := range []struct {
		name, key string
	}{{"p", state.HoverMark}, {"a", state.HoverMark}, {"a", state.ActiveMark}, {"i", state.HoverMark}, {"", state.ActiveMark}, {"b", state.HoverMark}, {"", state.HoverMark}} {
		var n *html.Node
		if step.name != "" {
			n = find(step.name)
		}
		d.point(n, step.key)
		if d.styles == nil {
			t.Fatal("the whole page was styled for", step)
		}
		got := colours()
		d.changed()
		want := colours()
		for n, c := range want {
			if got[n].Colour != c.Colour {
				t.Errorf("%v: %s is %v, not %v", step, n.Data, got[n].Colour, c.Colour)
			}
		}
	}
}

func TestLateTimers(t *testing.T) {
	var q timers
	if q.late(0) {
		t.Fatal("none")
	}
	q.pending = []timer{{due: time.Now().Add(time.Hour)}, {due: time.Now().Add(-time.Second)}}
	if !q.late(lateSlice) || q.late(time.Minute) {
		t.Fatal("late")
	}
	now := time.Now()
	q.since, q.until = now.Add(-10*time.Second), now
	q.prolong(3*time.Second, 30*time.Second)
	if left := time.Until(q.until); left < 2*time.Second || left > 3*time.Second {
		t.Fatal("prolonged", left)
	}
	q.since = now.Add(-29 * time.Second)
	q.until = now
	q.prolong(3*time.Second, 30*time.Second)
	if left := time.Until(q.until); left > time.Second {
		t.Fatal("no limit", left)
	}
}

// What a click sets off ends even if the scripts are busy until long after.
func TestClickOutlastsBusyScripts(t *testing.T) {
	s, _ := startSession(t, `<button>go</button><p></p>`, `
const busy = ms => { const end = performance.now() + ms; while (performance.now() < end); };
document.querySelector("button").addEventListener("click", () => {
 for (let i = 0; i < 8; i++) setTimeout(() => busy(450), 0);
 setTimeout(() => setTimeout(() => { document.querySelector("p").textContent = "done"; }, 300), 0);
});`)
	button, p := s.dom.nodes[1], s.dom.nodes[1]
	for n := range s.dom.nodes[1].Descendants() {
		switch n.Data {
		case "button":
			button = n
		case "p":
			p = n
		}
	}
	s.timers.until = time.Now() // the page loaded a while ago
	event := protocol.Event{Clicked: true}
	for start := time.Now(); p.FirstChild == nil; event = (protocol.Event{Tick: true}) {
		turn, err := s.Turn(t.Context(), event, button)
		if err != nil {
			t.Fatal(err)
		}
		if p.FirstChild == nil && (turn.Wake == 0 || time.Since(start) > 10*time.Second) {
			t.Fatal("it was never done, after", time.Since(start))
		}
		time.Sleep(time.Duration(turn.Wake * float64(time.Second)))
	}
}
