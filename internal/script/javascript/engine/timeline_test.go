package engine

import (
	"testing"
)

func TestViewTransitionScopes(t *testing.T) {
	interopScript(t, "<body>", `
 const root=document.documentElement, child=document.body;
 const first=root.startViewTransition();
 const second=child.startViewTransition({types:["card"]});
 if (first.transitionRoot!==root || first!==document.activeViewTransition || first!==root.activeViewTransition) throw Error("document");
 if (second.transitionRoot!==child || child.activeViewTransition!==second) throw Error("element");
 first.ready.catch(()=>{});
 second.ready.catch(()=>{});
 second.skipTransition();
 if (child.activeViewTransition || document.activeViewTransition!==first) throw Error("skip");
 first.skipTransition();
 `)
}

func TestViewTransitionSkip(t *testing.T) {
	interopScript(t, "<body>hello", `
 const vt=document.startViewTransition({types:["a","a"],update:()=>document.title="ok"});
 if(document.activeViewTransition!==vt||vt.types.size!==1)throw Error("active");
 vt.ready.catch(()=>{});
 vt.skipTransition();
 if(document.activeViewTransition)throw Error("skipped");
 `)
}

func TestScrollTimelineSource(t *testing.T) {
	interopScript(t, "<body><div></div>", `
 const line=new ScrollTimeline({source:null,axis:"x"});
 if(line.currentTime!==null||line.duration.toString()!=="100%"||line.axis!=="x")throw Error("inactive");
 const el=document.querySelector("div");
 const view=new ViewTimeline({subject:el});
 const anim=el.animate([],{timeline:view,rangeStart:"contain 1in",rangeEnd:"exit 90%"});
 if(anim.rangeStart.offset.value!==96 || anim.rangeEnd.rangeName!=="exit")throw Error("range units");
 let rejected=false;
 try { anim.rangeStart="entry 2em"; } catch(e) { rejected=e instanceof TypeError; }
 if(!rejected)throw Error("font relative offset");
 if(view.source!==document.scrollingElement || el.animate([],{timeline:view}).timeline!==view)throw Error("source");
 `)
}

func TestCSSProgressTimeline(t *testing.T) {
	interopScript(t, `<style>
 @keyframes expand {from {width:0px} to {width:200px}}
 #scroller {height:100px;overflow:hidden;scroll-timeline:--reading}
 #child {height:300px;animation:expand auto linear;animation-timeline:--reading}
 </style><div id="scroller"><div id="child"></div></div>`, `
 const source=document.querySelector("#scroller"), target=source.firstElementChild;
 source.scrollTop=100;
 const a=target.getAnimations()[0];
 if(!(a.timeline instanceof ScrollTimeline)||a.timeline.source!==source)throw Error("named source");
 source.scrollTop=50;
 if(a.effect.getComputedTiming().progress!==0.5)throw Error("progress");
 `)
}

func TestScrollAnimationTasks(t *testing.T) {
	interopScript(t, `<body><div style="height:100px;overflow:hidden"><p style="height:400px"></p></div>`, `
 const source=document.querySelector("div");
 const timeline=new ScrollTimeline({source});
 const anim=new Animation(new KeyframeEffect(source.firstChild,{opacity:[0,1]}),timeline);
 anim.play();
 const ready=anim.ready;
 if(!anim.pending||anim.startTime!==null)throw Error("pending");
 anim.pause();
 if(ready!==anim.ready||anim.playState!=="paused")throw Error("pause");
 anim.startTime=CSS.percent(-110);
 if(anim.pending||anim.currentTime.value!==110||anim.playState!=="finished")throw Error("seek");
 anim.cancel();
 if(anim.currentTime!==null||anim.playState!=="idle")throw Error("cancel");
 `)
}

func TestTimelineKeyframeOffsets(t *testing.T) {
	interopScript(t, `<body><div style="height:200px;overflow:auto"><div style="height:100px;margin:800px 0"></div></div>`, `
 const target=document.querySelector("div").firstElementChild;
 const a=target.animate([{offset:"cover 0%",opacity:0},{offset:"cover 100%",opacity:1}],
   {timeline:new ViewTimeline({subject:target}),rangeStart:"contain",rangeEnd:"contain"});
 const [first,last]=a.effect.getKeyframes();
 if(Math.abs(first.computedOffset+1)>0.001 || Math.abs(last.computedOffset-2)>0.001)throw Error("range");
 a.timeline=document.timeline;
 if(a.effect.getKeyframes()[0].computedOffset!==null)throw Error("unresolved");
 `)
}

func TestClonedShadowTimeline(t *testing.T) {
	interopScript(t, `<body><template id="outer"><div><template shadowrootmode="open" shadowrootclonable><b>copy</b></template></div></template>`, `
 const original=document.getElementById("outer").content;
 const clone=original.cloneNode(true);
 if(!clone.firstChild.shadowRoot.clonable || clone.firstChild.shadowRoot.textContent!=="copy")throw Error("clonable");
 if(clone.firstChild.shadowRoot===original.firstChild.shadowRoot)throw Error("shared");
 `)
}

func TestScopedTimelineSource(t *testing.T) {
	interopScript(t, `<style>
 @keyframes fade {to {opacity:0}}
 #source {scroll-timeline:--progress x}
 #item {animation:fade 1s;animation-timeline:--progress}
 </style><div id="source"><div><template shadowrootmode="open">
 <style>:host {scroll-timeline:--progress y}</style><slot></slot>
 </template><div id="item"></div></div></div>`, `
 const a=document.querySelector("#item").getAnimations()[0];
 if(a.timeline.source!==document.querySelector("#source"))throw Error("hidden name");
 `)
}

func TestScrollTimelineReactivation(t *testing.T) {
	interopScript(t, `<div style="height:100px;overflow:auto"><div style="height:600px"></div></div>`, `
 const source=document.querySelector("div"), line=new ScrollTimeline({source});
 source.scrollTop=100;
 if(line.currentTime.value!==20)throw Error("initial");
 source.style.overflow="visible";
 if(source.scrollTop!==0||line.currentTime!==null)throw Error("inactive");
 source.style.overflow="auto";
 if(source.scrollTop!==100)throw Error("restored");
 `)
}

func TestFrameScrollTimeline(t *testing.T) {
	interopScript(t, `<iframe width="200" height="100"></iframe>`, `
 const frame=document.querySelector("iframe"), view=frame.contentWindow;
 const line=new view.ScrollTimeline(), source=view.document.scrollingElement;
 if(line.source!==source)throw Error("wrong viewport");
 view.document.body.style.height="500px";
 source.scrollTop=50;
 if(!(line.currentTime?.value>0))throw Error("inactive frame");
 frame.remove();
 if(line.currentTime!==null)throw Error("detached frame");
 `)
}

// A box that scrolls again goes on following what it was snapped to.
func TestSnapReactivation(t *testing.T) {
	interopScript(t, `<style>
 #box {height:100px;overflow:auto;position:relative;scroll-snap-type:y mandatory}
 #box div {height:100px;scroll-snap-align:start}
 #next {position:absolute;top:300px}
 </style><div id="box"><div></div><div></div><div id="next"></div><p style="height:900px"></p></div>`, `
 const box=document.querySelector("#box"), next=document.querySelector("#next");
 box.scrollTop=300;
 box.style.overflow="visible";
 if(box.scrollTop!==0)throw Error("inactive");
 box.style.overflow="auto";
 if(box.scrollTop!==300)throw Error("restored to "+box.scrollTop);
 next.style.top="400px";
 if(box.scrollTop!==400)throw Error("followed to "+box.scrollTop);
 `)
}

func TestViewTransitionDuplicate(t *testing.T) {
	interopScript(t, `<style>div{view-transition-name:card}</style><div>one</div><div>two</div>`, `
 const events=[];
 const vt=document.startViewTransition(()=>events.push("update"));
 vt.ready.then(()=>{throw Error("duplicate accepted")},e=>events.push(e.name));
 vt.updateCallbackDone.then(()=>events.push("updated"));
 vt.finished.then(()=>{
   if(events.join()!=="update,InvalidStateError,updated" || document.activeViewTransition)throw Error(events);
 });
 `)
}

func TestViewTransitionTypes(t *testing.T) {
	interopScript(t, "<body>", `
 const root=document.documentElement;
 const vt=document.startViewTransition({types:["Card","none","-UA-test"]});
 function check(selector,expected){
   if(root.matches(selector)!==expected || document.body.matches(selector)) throw Error(selector);
 }
 check(":active-view-transition",true);
 check(":active-view-transition-type(card, none, -UA-test)",false);
 check(":active-view-transition-type(card, Card)",true);
 vt.types.delete("Card");
 check(":active-view-transition-type(Card)",false);
 vt.types.add("detail");
 check(":active-view-transition-type(detail)",true);
 vt.types.clear();
 check(":active-view-transition-type(detail)",false);
 vt.ready.catch(()=>{});
 vt.skipTransition();
 vt.types.add("detail");
 check(":active-view-transition-type(detail)",false);
 check(":active-view-transition",false);
 `)
}

func TestViewTransitionOnlyChild(t *testing.T) {
	interopScript(t, `<style>
	::view-transition-new(*):only-child {opacity:.4}
	::view-transition-new(*) {animation:none}
	::view-transition-new(item) {opacity:.7}
	::view-transition-group(root):only-child {opacity:.2}
	</style><div id="item"></div>`, `
 const root=document.documentElement;
 const opacity=part=>getComputedStyle(root,"::view-transition-"+part).opacity;
 const vt=document.startViewTransition(()=>document.querySelector("div").style.viewTransitionName="item");
 vt.ready.then(()=>{
   if(opacity("new(item)")!=="0.4" || opacity("new(root)")!=="1" || opacity("group(root)")!=="1") throw Error("transition siblings");
   vt.skipTransition();
   if(opacity("new(item)")!=="0.7") throw Error("stale snapshot");
 });
 `)
}

func TestViewTransitionImageAnimations(t *testing.T) {
	interopScript(t, `<style>
	::view-transition-group(root) {animation-play-state:paused}
	::view-transition-old(root) {animation:none}
	</style><body>`, `
 const vt=document.startViewTransition();
 vt.ready.then(()=>{
   const animations=document.getAnimations();
   if(animations.length!==3 || animations.some(a=>!(a instanceof CSSAnimation) || a.playState!=="paused"))
     throw Error("snapshot timing");
   if(animations.some(a=>a.effect.pseudoElement==="::view-transition-old(root)"))
     throw Error("author override");
   vt.skipTransition();
   if(document.getAnimations().length) throw Error("leaked animation");
 });
 `)
}

func TestTransitionClassCapture(t *testing.T) {
	interopScript(t, `<style>
	#card {view-transition-name: card; view-transition-class: outgoing}
	::view-transition-old(card.incoming.featured) {left: 15px}
	::view-transition-old(*.outgoing) {left: 20px}
	::view-transition-old(*) {left: 25px}
	</style><div id="card"></div>`, `
 const root=document.documentElement;
 const vt=document.startViewTransition(()=>document.querySelector("div").style.viewTransitionClass="featured incoming");
 vt.ready.then(()=>{
   const style=getComputedStyle(root,"::view-transition-old(card)");
   if(style.left!=="15px") throw Error("class cascade: "+style.left);
   vt.skipTransition();
 });
 `)
}

func TestViewTransitionAutoReplacement(t *testing.T) {
	interopScript(t, `<style>html {view-transition-name:none}
	#card {view-transition-name:auto; width:30px; height:30px}</style>
	<div id="card"></div>`, `
 const vt=document.startViewTransition(()=>{
   const card=document.getElementById("card");
   card.replaceWith(card.cloneNode(true));
 });
 vt.ready.then(()=>{
   const groups=document.getAnimations().filter(a=>a.effect.pseudoElement?.startsWith("::view-transition-group("));
   if(groups.length!==1) throw Error("expected paired auto group, got "+groups.length);
   vt.skipTransition();
 });
 `)
}

func TestViewTransitionHitOverlay(t *testing.T) {
	interopScript(t, `<style>
	html {view-transition-name:none}
	body {margin:0}
	div {width:80px;height:80px;view-transition-name:card}
	</style><div></div>`, `
 const card = document.querySelector("div");
 const vt = document.startViewTransition();
 vt.ready.then(()=>{
   if(document.elementFromPoint(10,10)!==document.documentElement) throw Error("overlay missed");
   vt.skipTransition();
   if(document.elementFromPoint(10,10)!==card) throw Error("card still suppressed");
 });
 `)
}

func TestViewTransitionScopeClip(t *testing.T) {
	interopScript(t, `<style>
	#scope {width:80px;height:80px;overflow-x:clip}
	#child {view-transition-name:item}
	</style><div id="scope"><div id="child"></div></div>`, `
 const scope = document.getElementById("scope");
 const vt = scope.startViewTransition(()=>scope.style.overflow="visible");
 vt.ready.then(()=>{
   const clip = getComputedStyle(scope,"::view-transition-group-children(root)");
   if(clip.overflowX!=="clip" || clip.overflowY!=="visible") throw Error("clip axes "+clip.overflow);
   vt.skipTransition();
   if(getComputedStyle(scope).viewTransitionName!=="none") throw Error("scope still named");
 });
 `)
}
