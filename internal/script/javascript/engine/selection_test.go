package engine

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

// What scripts select is marked in the page to be shown, until it is pressed.
func TestSelectionMarks(t *testing.T) {
	// Give each scroll step room so layout never clamps the offset back to zero.
	s, root := startSession(t, `<!doctype html><body style="height:5000px"><p id=a>a😀bc<img id=i>de</p><p id=b>fgh</p><button id=k style="user-select:none">x</button>`, `
const get = id => document.getElementById(id), a = get("a"), b = get("b"), s = getSelection();
const steps = [
 () => s.setBaseAndExtent(a.firstChild, 3, b.firstChild, 2),
 () => s.setBaseAndExtent(b.firstChild, 2, a.firstChild, 3),
 () => s.setBaseAndExtent(a, 1, a, 2),
 () => s.setBaseAndExtent(a.firstChild, 1, a.firstChild, 3),
 () => s.collapse(b.firstChild, 1),
 () => s.selectAllChildren(b),
 () => b.firstChild.data = "changed",
];
document.addEventListener("scroll", () => steps.shift()());
if (a.cloneNode(true).innerHTML !== a.innerHTML) throw Error("marks show");`)
	marks := func() []string {
		page, _, err := s.Page(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for n := range page.Descendants() {
			if v, ok := state.Attr(n, state.SelectionMark); ok {
				if n.Type == html.TextNode {
					var from, to int
					fmt.Sscan(v, &from, &to)
					v = n.Data[from:to]
				}
				out = append(out, v)
			}
		}
		return out
	}
	top := 0
	step := func(want ...string) {
		t.Helper()
		top++
		if _, err := s.Turn(t.Context(), protocol.Event{Top: top}, nil); err != nil {
			t.Fatal(err)
		}
		if got := marks(); !slices.Equal(got, want) {
			t.Fatalf("step %d selects %q, not %q", top, got, want)
		}
	}
	step("bc", "", "de", "fg")
	step("bc", "", "de", "fg")
	step("")
	step("😀")
	step()
	step("fgh")
	step("changed") // the paragraph is selected, whatever is in it
	for _, press := range []struct {
		on   string
		want []string
	}{{"#k", []string{"changed"}}, {"#b", nil}} {
		target := selector.QueryAll(root, press.on)[0]
		for _, down := range []bool{true, false} {
			if _, err := s.Turn(t.Context(), protocol.Event{X: 5, Y: 5, Top: top, Pressed: down, Clicked: !down}, target); err != nil {
				t.Fatal(err)
			}
		}
		if got := marks(); !slices.Equal(got, press.want) {
			t.Fatalf("a press on %s leaves %q, not %q", press.on, got, press.want)
		}
	}
}

func TestBlockCaretCluster(t *testing.T) {
	s, _ := startSession(t, `<div contenteditable style="caret-shape:block;caret-color:black white">a😀b</div>`, `
 const editor=document.querySelector("div");
 editor.focus();
 getSelection().collapse(editor.firstChild,1);
 `)
	page, _, err := s.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for n := range page.Descendants() {
		if raw, ok := state.Attr(n, state.HighlightMark); ok {
			var spans []state.HighlightSpan
			if err := json.Unmarshal([]byte(raw), &spans); err != nil {
				t.Fatal(err)
			}
			if len(spans) != 1 || spans[0].Caret == "" || spans[0].From != 1 || spans[0].To != 5 {
				t.Fatalf("block caret %v", spans)
			}
			return
		}
	}
	t.Fatal("missing block caret")
}

func TestCustomHighlightMarks(t *testing.T) {
	s, _ := startSession(t, `<p id="a">a😀bc</p><p id="b">def</p>`, `
 const r=new Range();
 r.setStart(document.querySelector("#a").firstChild,1);
 r.setEnd(document.querySelector("#b").firstChild,2);
 const upper=new Highlight(r); upper.priority=5;
 CSS.highlights.set("upper",upper);
 CSS.highlights.set("lower",new Highlight(r));
 document.addEventListener("scroll",()=>CSS.highlights.clear());
 `)
	check := func(want []string) {
		page, _, err := s.Page(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for n := range page.Descendants() {
			raw, ok := state.Attr(n, state.HighlightMark)
			if !ok {
				continue
			}
			var spans []state.HighlightSpan
			if err := json.Unmarshal([]byte(raw), &spans); err != nil {
				t.Fatal(err)
			}
			for _, span := range spans {
				got = append(got, span.Name+":"+n.Data[span.From:span.To])
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("highlights %v, want %v", got, want)
		}
	}
	check([]string{"lower:😀bc", "upper:😀bc", "lower:de", "upper:de"})
	if _, err := s.Turn(t.Context(), protocol.Event{Top: 1}, nil); err != nil {
		t.Fatal(err)
	}
	check(nil)
}
