package box_test

import (
	"image"
	"testing"
)

func TestAnchorGeometry(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0}
 main {position:relative;border:5px solid;width:300px;height:150px}
 #menu {position:absolute;position-anchor:--Button;left:anchor(left);top:calc(anchor(bottom) + 4px);width:anchor-size(width);height:12px}
 #button {anchor-name:--Button; margin-left:25px;width:70px;height:20px}
 #badge {position:absolute;right:anchor(--Button left);bottom:anchor(--Button top);width:8px;height:8px}
 </style><main><div id=menu></div><div id=button></div><div id=badge></div></main>`, 400)
	expect(t, g, map[string]image.Rectangle{"menu": image.Rect(30, 29, 100, 41), "badge": image.Rect(22, -3, 30, 5)})
}

func TestAnchorScopeAndFallback(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0;position:relative}
 section {anchor-scope:--button}
 b {display:block;anchor-name:--button;height:25px}
 i {position:absolute;position-anchor:--button;left:anchor(--missing right, 10px);top:anchor(bottom, 5px);width:10px;height:10px}
 </style><section><b></b><i id=a></i></section><section><b></b><i id=b></i></section><i id=c></i>`, 400)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(10, 25, 20, 35), "b": image.Rect(10, 50, 20, 60), "c": image.Rect(10, 5, 20, 15)})
}

func TestAnchorInline(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0}
 span {anchor-name:--link;padding:0 20px}
 i {position:absolute;left:anchor(--link right);top:0;width:10px;height:10px}
 </style><span></span><i id=badge></i>`, 400)
	expect(t, g, map[string]image.Rectangle{"badge": image.Rect(40, 0, 50, 10)})
}

func TestAnchorArea(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0;position:relative;width:300px;height:200px}
 b {display:block;anchor-name:--a;margin-left:80px;width:40px;height:30px}
 i {position:absolute;position-anchor:--a;width:60px;height:20px}
 #menu {position-area:bottom}
 #tip {position-area:bottom span-right}
 #panel {position-area:right center;place-self:stretch;width:auto;height:auto;left:10%}
 </style><b></b><i id=menu></i><i id=tip></i><i id=panel></i>`, 400)
	expect(t, g, map[string]image.Rectangle{"menu": image.Rect(70, 30, 130, 50), "tip": image.Rect(80, 30, 140, 50), "panel": image.Rect(138, 0, 300, 30)})
}

func TestAnchorTry(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0;position:relative;width:200px;height:100px}
 b {display:block;anchor-name:--a;margin-left:160px;width:40px;height:30px}
 i {position:absolute;position-anchor:--a;width:60px;height:20px;left:anchor(right);position-try-fallbacks:--missing,--wide,--before}
 @position-try --wide {left:0;width:300px}
 @position-try --before {inset:auto;right:anchor(left);top:anchor(top)}
 </style><b></b><i id=menu></i>`, 400)
	expect(t, g, map[string]image.Rectangle{"menu": image.Rect(100, 0, 160, 20)})
}

func TestAnchorFlip(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0;position:relative;width:200px;height:100px}
 b {display:block;anchor-name:--a;margin-left:160px;width:40px;height:30px}
 i {position:absolute;position-anchor:--a;width:60px;height:20px;position-try:flip-inline}
 #menu {left:anchor(right);top:0;margin-left:5px}
 #tip {position-area:right}
 </style><b></b><i id=menu></i><i id=tip></i>`, 400)
	expect(t, g, map[string]image.Rectangle{"menu": image.Rect(95, 0, 155, 20), "tip": image.Rect(100, 5, 160, 25)})
}

func TestAnchorVisibility(t *testing.T) {
	r, _ := lay(t, `<style>
 body {margin:0;position:relative;width:200px;height:100px}
 b {display:block;anchor-name:--a;width:40px;height:80px}
 i {position:absolute;position-anchor:--a;position-area:bottom;width:40px;height:60px;background:red;position-visibility:no-overflow}
 em {position:absolute;z-index:1;background:red;width:20px;height:20px}
 </style><b></b><i><em></em></i>`, 400)
	for _, cmd := range r.Paint(nil).Commands {
		if cmd.Node != nil && (cmd.Node.Data == "i" || cmd.Node.Data == "em") {
			t.Errorf("painted hidden %s", cmd.Node.Data)
		}
	}
}

func TestPositionTryLayers(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0;position:relative;width:200px;height:100px}
 i {position:absolute;left:999999px;top:0;width:10px;height:10px}
 #target {position-try-fallbacks:--try}
 @position-try --try {left:20px}
 @layer base {@position-try --try {left:50px}}
 </style><i id=target></i><i id=offscreen></i>`, 400)
	expect(t, g, map[string]image.Rectangle{"target": image.Rect(20, 0, 30, 10), "offscreen": image.Rect(999999, 0, 1000009, 10)})
}

func TestPositionTryPrecedence(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0;position:relative;width:100px;height:100px}
 i {position:absolute;left:10px!important;top:0;width:150px;height:10px;position-try:--small}
 @position-try --small {inset:30px auto auto 20px;width:50px}
 </style><i id=target></i>`, 400)
	expect(t, g, map[string]image.Rectangle{"target": image.Rect(10, 30, 60, 40)})
}

func TestInFlowAnchorFallback(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0}
 b {display:block;anchor-name:--a;height:40px}
 i {display:block;position:relative;top:anchor(--a bottom,5px);width:anchor-size(--a width,20px);height:10px}
 </style><b></b><i id=target></i>`, 400)
	expect(t, g, map[string]image.Rectangle{"target": image.Rect(0, 45, 20, 55)})
}

func TestAnchorInEmptyColumn(t *testing.T) {
	_, g := lay(t, `<style>
 body{margin:0}
 section{columns:2;column-fill:auto;column-gap:10px;width:210px;height:100px}
 div{position:relative}
 aside{position:absolute}
 b{display:block;height:10px}
 i{display:block;margin-left:10px;anchor-name:--a;width:40px;height:60px}
 em{position:absolute;position-anchor:--a;left:anchor(left);top:anchor(top);width:anchor-size(width);height:anchor-size(height)}
 </style><section><div><div><aside><b></b><i></i></aside></div><em id=t></em></div></section>`, 800)
	expect(t, g, map[string]image.Rectangle{"t": image.Rect(10, 10, 50, 70)})
}

func TestAnchorColumnSpanner(t *testing.T) {
	_, g := lay(t, `<style>
 body{margin:0}
 section{position:relative;columns:2;column-fill:auto;column-gap:10px;width:210px;height:100px}
 div{position:relative}
 aside{column-span:all}
 i{display:block;margin-left:10px;anchor-name:--a;width:40px;height:20px}
 em{position:absolute;position-anchor:--a;left:anchor(left);top:anchor(top);width:anchor-size(width);height:anchor-size(height)}
 </style><section><div style="height:40px"></div><div><aside><div><i></i></div><em id=inside></em></aside><em id=outside></em></div><div style="height:80px"></div></section>`, 800)
	expect(t, g, map[string]image.Rectangle{"inside": image.Rect(10, 20, 50, 40), "outside": image.Rect(0, 40, 0, 40)})
}

func TestAnchorMatchParent(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0;position:relative}
 .anchor{anchor-name:--a;width:30px;height:10px}
 .parent{position:fixed;inset:0;position-anchor:--a}
 .child{position:fixed;position-anchor:match-parent;left:anchor(right,1px);top:anchor(bottom,2px);width:8px;height:9px}
 </style><div class=anchor></div><div class=parent><div id=hit class=child></div><div id=outside class=child style="position:absolute"></div></div><div class=parent style="position-anchor:none"><div id=miss class=child></div></div>`, 300)
	expect(t, g, map[string]image.Rectangle{"hit": image.Rect(30, 10, 38, 19), "outside": image.Rect(1, 2, 9, 11), "miss": image.Rect(1, 2, 9, 11)})
}

func TestAnchorInheritedLengths(t *testing.T) {
	_, g := lay(t, `<style>
 body{margin:0;position:relative}
 main{anchor-name:--a;margin-left:20px;width:90px;height:40px}
 aside{position:absolute;position-anchor:--a;left:anchor(left);top:anchor(top);height:anchor-size(height);width:anchor-size(width)}
 section,div{position:relative;position-anchor:--missing;left:inherit;height:inherit;width:inherit}
 </style><main></main><aside><section id=child><div id=grandchild></div></section></aside>`, 400)
	expect(t, g, map[string]image.Rectangle{"child": image.Rect(40, 0, 130, 40), "grandchild": image.Rect(60, 0, 150, 40)})
}

func TestAnchorAnimatedInset(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0}
 #a {anchor-name:--a;height:40px}
 #b {anchor-name:--b;height:60px}
 #target,#invalid {position:absolute;top:42px;width:10px;height:10px;animation:move 1s steps(2,start) paused}
 #invalid {animation-name:missing}
 @keyframes move {from{top:anchor(--a top)} to{top:anchor(--b bottom)}}
 @keyframes missing {from{top:anchor(--missing top)} to{top:anchor(--missing bottom)}}
 </style><div id=a></div><div id=b></div><div id=target></div><div id=invalid></div>`, 400)
	if y := g["target"].Bounds.Min.Y; y != 50 {
		t.Errorf("interpolated top = %d, want 50", y)
	}
	if y := g["invalid"].Bounds.Min.Y; y != 100 {
		t.Errorf("invalid animated top = %d, want static position 100", y)
	}
}

func TestAnchorNestedTransforms(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0}
 main {transform:scale(2);transform-origin:0 0}
 section {anchor-name:--a; transform:translate(5px,10px);width:30px;height:20px}
 #target {position:absolute;position-anchor:--a;left:anchor(left);top:anchor(bottom);width:anchor-size(width);height:10px}
 </style><main><section></section></main><div id=target></div>`, 400)
	expect(t, g, map[string]image.Rectangle{"target": image.Rect(10, 60, 70, 70)})
}
