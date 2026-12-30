package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
)

func TestPopoverInvoker(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<button></button><div popover id="other"></div>`))
	err := runInline(t, []string{`
 const b=document.querySelector("button"), p=document.createElement("div");
 p.popover="hint";
 b.popoverTargetElement=p;
 if(b.popoverTargetElement!==null || b.getAttribute("popovertarget")!=="") throw Error("detached");
 document.body.append(p);
 b.popoverTargetAction="ShOw";
 b.onclick=e=>e.preventDefault();
 b.click();
 if(p.matches(":popover-open")) throw Error("cancelled click");
 b.onclick=null;
 b.click();
 if(!p.matches(":popover-open")) throw Error("show");
 b.setAttribute("popovertarget","other");
 if(b.popoverTargetElement!==document.getElementById("other")) throw Error("attribute override");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDialogCloseRequests(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<button>Outside</button><dialog>Inside</dialog>`))
	err := runInline(t, []string{`
 const d=document.querySelector("dialog"), b=document.querySelector("button");
 d.showModal();
 if(d.closedBy!=="closerequest" || document.elementFromPoint(1,1)!==d) throw Error("modal backdrop");
 d.closedBy="AnY";
 if(d.closedBy!=="any") throw Error("reflection");
 d.addEventListener("cancel",e=>e.preventDefault(),{once:true});
 d.requestClose();
 if(!d.open) throw Error("cancel");
 d.requestClose("done");
 if(d.open || d.returnValue!=="done" || d.matches(":modal")) throw Error("close");
 d.open=true;
 if(document.elementFromPoint(1,1)===d) throw Error("stale backdrop");
 d.removeAttribute("closedby");
 if(d.closedBy!=="none") throw Error("modeless default");
 `}, doc, protocol.Window{Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestHintPopoverChain(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<div popover></div><div popover=hint><div popover></div></div><div popover=manual></div>`))
	err := runInline(t, []string{`
 const [a,h,n,m]=document.querySelectorAll("div");
 const showing=()=>[a,h,n,m].map(x=>Number(x.matches(":popover-open"))).join("");
 a.showPopover(); h.showPopover(); n.showPopover(); m.showPopover();
 if(showing()!=="1111") throw Error("open chains");
 a.hidePopover();
 if(showing()!=="0111") throw Error("unrelated hint");
 h.addEventListener("beforetoggle",()=>h.hidePopover(),{once:true});
 a.showPopover();
 if(showing()!=="1001") throw Error("nested dismissal");
 a.popover=null;
 if(a.popover!==null || showing()!=="0001") throw Error("attribute removal");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDialogPopoverEscapeOrder(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<dialog><div popover></div></dialog>`))
	s, err := Start(t.Context(), protocol.Inline([]string{`
 var d=document.querySelector("dialog"), p=d.firstElementChild;
 d.showModal();
 p.showPopover();`}), doc, protocol.Window{Width: 800, Height: 600}, func(err error) { t.Error(err) }, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range []string{`if(!d.open || p.matches(":popover-open")) throw Error("first Escape");`, `
 if(d.open) throw Error("second Escape");
 const hint=document.createElement("div");
 hint.popover="hint";
 document.body.append(hint);
 hint.showPopover();
 d.showModal();
 if(hint.matches(":popover-open")) throw Error("unrelated hint");`} {
		if err := s.call(t.Context(), "event.js", `host.deliverKey("Escape", false, false, false, false)`); err != nil {
			t.Fatal(err)
		}
		if err := evaluate(t.Context(), &s.vm, "check.js", check); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPopoverSourceAnchor(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>body{margin:0}button{position:relative;left:100px;top:100px}
 div{position-area:bottom span-right;margin:0;inset:auto;width:20px;height:10px}</style>
 <button>Open</button><div popover=manual></div>`))
	err := runInline(t, []string{`
 const source=document.querySelector("button"), menu=document.querySelector("div");
 menu.showPopover({source});
 if(menu.offsetLeft!==source.offsetLeft || menu.offsetTop!==source.offsetTop+source.offsetHeight) throw Error("missing anchor");
 menu.hidePopover();
 menu.showPopover();
 if(menu.offsetLeft===source.offsetLeft) throw Error("stale anchor");
 `}, doc, protocol.Window{Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAnchorNameTreeScope(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>body{margin:0}</style><div></div><div style="margin-left:100px"></div>`))
	err := runInline(t, []string{`
 const hosts=document.querySelectorAll("div");
 for(const host of hosts) {
   host.attachShadow({mode:"open"}).innerHTML='<style>b{display:block;anchor-name:--a;width:20px}i{position:fixed;left:anchor(--a right)}</style><b></b><i></i>';
 }
 for(const host of hosts) {
   if(host.shadowRoot.querySelector("i").offsetLeft!==host.offsetLeft+20) throw Error("anchor escaped shadow root");
 }
 `}, doc, protocol.Window{Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAnchorDialogOpeningOrder(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>
 dialog{margin:0;padding:0;border:none;inset:auto;top:0;width:20px;height:20px}
 #a{anchor-name:--a;left:100px}
 #b{left:anchor(--a right,10px)}
 </style><dialog id=a></dialog><dialog id=b></dialog>`))
	err := runInline(t, []string{`
 const [a,b]=document.querySelectorAll('dialog');
 b.showModal();a.showModal();
 if(b.offsetLeft!==10) throw Error("later modal used as anchor");
 b.close();b.showModal();
 if(b.offsetLeft!==120) throw Error("earlier modal not found");
 `}, doc, protocol.Window{Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAnchorFallbackHistory(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>
 body{margin:0;position:relative;width:400px;height:400px}
 b{display:block;anchor-name:--a;position:relative;top:100px;width:100px;height:100px}
 i{position:absolute;position-anchor:--a;position-area:top center;position-try-fallbacks:flip-block;width:100px;height:200px}
 </style><b></b><i></i>`))
	err := runInline(t, []string{`
 const a=document.querySelector("b"),p=document.querySelector("i");
 if(p.offsetTop!==200) throw Error("first fallback "+p.offsetTop);
 requestAnimationFrame(()=>requestAnimationFrame(()=>{
    a.style.top="200px";
    if(p.offsetTop!==0) throw Error("temporary fit "+p.offsetTop);
    a.style.top="150px";
    if(p.offsetTop!==200) throw Error("forgot fallback "+p.offsetTop);
    p.style.positionTryFallbacks="flip-block, --other";
    if(p.offsetTop!==0) throw Error("kept obsolete fallback "+p.offsetTop);
    a.style.top="100px";
    if(p.offsetTop!==200) throw Error("expected new fallback "+p.offsetTop);
    requestAnimationFrame(()=>requestAnimationFrame(()=>{
       a.style.top="150px";
       if(p.offsetTop!==200) throw Error("lost new fallback "+p.offsetTop);
       p.style.display="none";
       requestAnimationFrame(()=>requestAnimationFrame(()=>{
          p.style.display="block";
          if(p.offsetTop!==0) throw Error("kept fallback after redisplay "+p.offsetTop);
       }));
    }));
 }));
 `}, doc, protocol.Window{Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}
