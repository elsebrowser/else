package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

// Scripts are given sizes and offsets without any zoom, but for the rectangles
// that place an element on the page.
func TestMeasureZoomed(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!DOCTYPE html><style>*{margin:0}#a{zoom:2;position:relative;width:100px;height:50px;border:3px solid;overflow:auto}
#b{position:absolute;left:10px;top:20px;width:50%;height:200px;padding:5px;margin-left:auto}#c{display:grid;grid-template-columns:20px 1fr;width:60px;transform:translate(50%,5px);height:10px}</style>
<div id=a><div id=b></div><div id=c></div></div><p id=d></p><div style="display:none;zoom:2"><i id=e></i></div>`))
	err := runInline(t, []string{`
 const is=(what,got,want)=>{if(String(got)!==String(want))throw Error(what+": got "+got+", want "+want)};
 const [a,b,c,d,e]=["a","b","c","d","e"].map(id=>document.getElementById(id)), s=getComputedStyle;
 is("zoom",[a,b,d,e].map(n=>n.currentCSSZoom),"2,2,1,1");
 is("rect",[a.getBoundingClientRect().width,a.getBoundingClientRect().height],"212,112");
 is("offset size",[a.offsetWidth,a.offsetHeight],"106,56");
 is("client",[a.clientWidth,a.clientHeight,a.clientTop,a.clientLeft],"100,50,3,3");
 is("scroll size",[a.scrollWidth,a.scrollHeight],"100,230");
 is("offset",[b.offsetLeft,b.offsetTop],"10,20");
 is("computed",[s(a).width,s(a).borderTopWidth,s(b).width,s(b).left,s(b).paddingTop],"100px,3px,50px,10px,5px");
 is("grid",s(c).gridTemplateColumns,"20px 40px");
 is("transform",s(c).transform,"matrix(1, 0, 0, 1, 30, 5)");
 const top=b.getBoundingClientRect().top;
 a.scrollTop=15;
 is("scrolled",a.scrollTop,15);
 is("moved",top-b.getBoundingClientRect().top,30);
 a.scrollTop=1000;
 is("the end",a.scrollTop,180);
 a.scrollTop=15; a.style.zoom=3;
 is("zoomed again",a.scrollTop,15);
 is("moved further",a.getBoundingClientRect().top+9+60-b.getBoundingClientRect().top,45);
 `}, doc, protocol.Window{URL: "https://example.invalid/", Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}
