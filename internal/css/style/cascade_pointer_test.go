package style

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

// Styling only the elements that a move of the pointer affects has to give what
// styling the whole page does.
func TestPointerMatchesWholePage(t *testing.T) {
	const body = `<nav id=nav class=nav><ul id=ul><li id=one><a id=a href=x><i id=i>x</i></a><b id=b>y</b></li><li id=two>z</li></ul></nav>
		<p id=p><button id=button><span id=span>go</span></button></p>`
	for _, css := range []string{
		`a:hover{color:red}`,
		`a:hover{background:red}`,
		`a:hover{background:red} i{background:inherit}`,
		`li:hover b{color:red}`,
		`li:hover > a > i{color:red}`,
		`a:hover + b{color:red}`,
		`li:hover ~ li{color:red}`,
		`a:not(:hover){color:red}`,
		`:where(li:hover) > a{color:red}`,
		`li:nth-child(1 of :hover, #two){color:red}`,
		`:is(li:hover, p) :is(a, span){color:red}`,
		`:is(.nav li:hover) i{color:red}`,
		`ul:has(a:hover) li{color:red}`,
		`nav:has(a:hover) ~ p{color:red}`,
		`a:hover::before{content:"x";color:red}`,
		`ul{&:hover{color:red;b{color:blue}}}`,
		`button:active{color:red}`,
	} {
		m := movingPage(t, css, body)
		var over, pressed *html.Node
		for _, id := range []string{"i", "a", "b", "two", "", "span", "p", "i", ""} {
			var to *html.Node
			if id != "" {
				to = m.node(id)
			}
			list := slices.Concat(m.again.Point(state.HoverMark, over, to), m.again.Point(state.ActiveMark, pressed, to))
			over, pressed = to, to
			if _, ok := m.again.Advance(m.styles, nil, list); !ok {
				t.Fatalf("%s: the whole page had to be styled", css)
			}
			run, _ := CompileMoving(m.root, nil, 800, 600, nil, &Motion{}, false)
			want, _ := run(nil)
			for n, c := range want {
				got := m.styles[n]
				if n.Parent != nil && strings.HasPrefix(n.Data, "::") {
					continue
				}
				if got.Colour != c.Colour || got.Background != c.Background || (got.Before == nil) != (c.Before == nil) {
					name, _ := state.Attr(n, "id")
					t.Errorf("%s with the pointer on %q: %s is %v %v, want %v %v", css, id, name, got.Colour, got.Background, c.Colour, c.Background)
				}
			}
		}
	}
}

func TestPointerLeavesOthersAlone(t *testing.T) {
	m := movingPage(t, `a:hover{opacity:.5} li:hover b{color:red}`, `<ul><li><a id=a>x</a><b id=b>y</b><li id=c>z</ul>`)
	got := m.again.Point(state.HoverMark, nil, m.node("a"))
	slices.SortFunc(got, func(x, y Restyle) int { return strings.Compare(x.Node.Data, y.Node.Data) })
	if want := []Restyle{{m.node("a"), true}, {m.node("b"), false}}; !reflect.DeepEqual(got, want) {
		t.Errorf("styles %v again", got)
	}
	if got := m.again.Point(state.HoverMark, m.node("a"), m.node("a")); got != nil {
		t.Errorf("a pointer that stays styles %v again", got)
	}
}

func TestHoverStartsTransition(t *testing.T) {
	m := movingPage(t, `div{background-color:rgb(0,0,0);transition:background-color 1s linear} div:hover{background-color:rgb(200,0,0)}`, `<div id=a>x</div>`)
	m.motion.Now = 5
	if _, ok := m.again.Advance(m.styles, nil, m.again.Point(state.HoverMark, nil, m.node("a"))); !ok {
		t.Fatal("the whole page had to be styled")
	}
	m.red("a", 0)
	m.at(5.5)
	m.red("a", 100)
	m.again.Advance(m.styles, nil, m.again.Point(state.HoverMark, m.node("a"), nil))
	m.red("a", 100)
	m.at(6)
	m.red("a", 0)
}
