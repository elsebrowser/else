package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

func TestPageOffsetDefersNestedSnap(t *testing.T) {
	const page = `<!doctype html><style>
 html,body {margin:0}
 main {overflow:scroll; height:100px; scroll-snap-type:y mandatory}
 div {height:150px} section {height:100px; scroll-snap-align:start}
 </style><main><div></div><section></section></main>`
	doc, _ := html.Parse(strings.NewReader(page))
	w := protocol.Window{Width: 800, Height: 600}
	d := newDOM(doc, w)
	if moved, err := d.resnap(nil, doc.LastChild); err != nil || moved != false || d.boxes != nil || d.styles != nil {
		t.Fatal("page offset forced a full measurement", moved, err)
	}
	err := runInline(t, []string{`
 const main = document.querySelector("main");
 if (window.scrollY || window.scrollX || main.scrollTop !== 150) throw Error("initial snap");
 main.firstElementChild.style.height = "200px";
 if (window.scrollY || main.scrollTop !== 200) throw Error("snap after edit");
 `}, doc, w)
	if err != nil {
		t.Fatal(err)
	}
}

func TestPageOffsetAppliesRootSnap(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>
 html,body {margin:0}
 div {height:150px} section {height:600px; scroll-snap-align:start}
 </style><div></div><section></section>`))
	err := runInline(t, []string{`
 if (window.scrollY !== 0) throw Error("initial offset");
 document.documentElement.style.scrollSnapType = "y mandatory";
 if (window.scrollY !== 150) throw Error("missed page snap: " + window.scrollY);
 `}, doc, protocol.Window{Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

// The page itself snaps as its root element says.
func TestSnapPage(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<!doctype html><style>
html{margin:0;overflow:scroll;scroll-snap-type:both mandatory}
div{position:absolute}
.space{left:0;top:0;width:4000px;height:4000px}
.target{width:600px;height:600px;scroll-snap-align:start}
</style><body style="overflow:scroll;scroll-snap-type:both mandatory"><div class=space></div>
<div class=target style="left:0;top:0"></div><div class=target style="left:1000px;top:0"></div>
<div class=target style="left:0;top:1000px"></div><div class=target style="left:1000px;top:1000px"></div>`))
	if err != nil {
		t.Fatal(err)
	}
	if err := runInline(t, []string{`
const page=document.scrollingElement, at=()=>page.scrollLeft+" "+page.scrollTop;
const check=(want,what)=>{if(at()!==want)throw Error(what+": "+at()+" not "+want+" of "+page.scrollWidth+" "+page.clientWidth);};
window.scrollTo({left:800}); check("1000 0","across");
window.scrollTo(0,0); check("0 0","back");
page.scrollTop=900; check("0 1000","down");
window.scrollTo(900,800); check("1000 1000","both");
`}, doc, protocol.Window{URL: "https://example.invalid/", Width: 800, Height: 600}); err != nil {
		t.Fatal(err)
	}
}
