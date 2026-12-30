package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

// Scrolling a box moves what is in it to where a new layout would have it.
func TestScrollMovesBoxes(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<!doctype html><style>
body{margin:0} .box{width:100px;height:100px;overflow:auto} .tall{height:400px;width:300px}
.held{position:absolute;top:20px;left:10px;width:5px;height:5px} .pinned{position:fixed;top:3px;width:5px;height:5px}
</style>
<div class=box id=plain><p>some <b>text</b></p><div class=tall></div></div>
<div class=box id=holder style="position:relative"><i class=held></i><i class=pinned></i><div class=box><div class=tall></div></div><div class=tall></div></div>
<div class=box id=passed><i class=held></i><div class=tall></div></div>
<div class=box id=back style="direction:rtl"><div class=tall></div></div>
<div class=box id=reversed style="display:flex;flex-direction:row-reverse"><div class=tall style="flex:none"></div></div>
<div class=box id=turned style="transform:scale(.5)"><div class=tall></div></div>
<div class=box id=stuck><b style="position:sticky;top:0;display:block">x</b><div class=tall></div></div>
<div class=box id=hidden style="overflow:hidden"><div class=tall></div></div>
<div class=box id=visible style="overflow:visible"><div class=tall></div></div>`))
	if err != nil {
		t.Fatal(err)
	}
	if err := runInline(t, []string{`
const all=()=>[...document.body.querySelectorAll("*")].map(e=>{const r=e.getBoundingClientRect();return [e.parentNode.id,e.className,r.x,r.y,r.width,r.height,e.offsetLeft,e.offsetTop,e.scrollWidth,e.scrollHeight].join(" ");});
const same=what=>{
  const kept=all();
  document.body.append(document.createElement("hr")); document.body.lastChild.remove();
  all().forEach((v,i)=>{if(v!==kept[i])throw Error(what+": kept "+kept[i]+", laid out "+v);});
};
all();
for (const [id,x,y,wantX,wantY] of [["plain",30,50,30,50],["plain",9999,9999,200,null],["holder",20,60,20,60],["passed",0,70,0,70],
  ["back",-40,20,-40,20],["reversed",-50,0,-50,0],["turned",10,20,10,20],["stuck",0,80,0,80],["hidden",15,25,15,25],["visible",15,25,0,0]]) {
  const box=document.getElementById(id);
  box.scrollLeft=x; box.scrollTop=y;
  if(box.scrollLeft!==wantX||wantY!==null&&box.scrollTop!==wantY)throw Error(id+" is at "+box.scrollLeft+" "+box.scrollTop);
  same(id);
}
window.scrollTo(0,40); same("page");
const host=document.createElement("div"); document.body.append(host);
host.attachShadow({mode:"open"}).innerHTML='<div style="width:50px;height:50px;overflow:auto"><p style="margin:0;height:200px"></p></div>';
const inner=host.shadowRoot.firstChild, at=()=>inner.firstChild.getBoundingClientRect().y-inner.getBoundingClientRect().y;
inner.scrollTop=30; if(at()!==-30)throw Error("in a shadow tree "+at());
`}, doc, protocol.Window{URL: "https://example.invalid/", Width: 800, Height: 600}); err != nil {
		t.Fatal(err)
	}
}

// The text of a field scrolls, though its own style has nothing that does.
func TestScrollField(t *testing.T) {
	interopScript(t, `<style>input{width:60px;font:20px monospace}</style><input id="field" value="a good deal more than fits in it">`, `
 field.scrollLeft=1000;
 if(!(field.scrollLeft>0) || field.scrollLeft>field.scrollWidth-field.clientWidth)throw Error("scrolled "+[field.scrollLeft,field.scrollWidth,field.clientWidth]);
 `)
}

// A script can replace or remove the effect of an animation that a rule gives.
func TestReplacedEffect(t *testing.T) {
	interopScript(t, `<style>@keyframes k{to{opacity:0}}div{animation:k 10s}</style><div id="box"></div>`, `
 const animation=box.getAnimations()[0];
 animation.effect=new KeyframeEffect(box,[{opacity:.5},{opacity:.5}],1000);
 if(document.getAnimations()[0]!==animation)throw Error("lost");
 animation.effect=null;
 document.getAnimations();
 `)
}

func TestViewportScrollDirection(t *testing.T) {
	for _, flow := range []string{"writing-mode:vertical-rl", "direction:rtl"} {
		t.Run(flow, func(t *testing.T) {
			doc, err := html.Parse(strings.NewReader(`<!doctype html><style>body{width:3000px;min-height:100px;` + flow + `}</style><body></body>`))
			if err != nil {
				t.Fatal(err)
			}
			if err := runInline(t, []string{`
 const el = document.scrollingElement;
 el.scrollLeft = -500;
 if (el.scrollLeft !== -500) throw Error([el.scrollLeft,el.scrollWidth,document.body.getBoundingClientRect().left]);
 el.scrollLeft = 500;
 if (el.scrollLeft !== 0) throw Error(el.scrollLeft);
 `}, doc, protocol.Window{Width: 600, Height: 400}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
