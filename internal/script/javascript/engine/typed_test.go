package engine

import (
	"testing"
)

func TestConstructedSheetOwnership(t *testing.T) {
	interopScript(t, `<body><iframe></iframe><div id="target"></div>`, `
 const frame=document.querySelector("iframe").contentWindow;
 const target=document.getElementById("target");
 const styles=document.adoptedStyleSheets, sheet=new CSSStyleSheet();
 sheet.replaceSync("#target{color:red}");
 document.adoptedStyleSheets=[sheet];
 const later=document.createElement("style");
 later.textContent="#target{color:blue}";
 document.body.appendChild(later);
 if(styles!==document.adoptedStyleSheets || getComputedStyle(target).color!=="rgb(255, 0, 0)")throw Error("sheet order");
 const local=new frame.CSSStyleSheet();
 try { document.adoptedStyleSheets=[local]; throw Error("adopted foreign sheet") }
 catch(e){if(e.name!=="NotAllowedError" || styles[0]!==sheet)throw e}
 local.replaceSync("body{color:red}");
 const body=frame.document.body;
 getComputedStyle(body).color;
 frame.document.adoptedStyleSheets.push(local);
 if(getComputedStyle(body).color!=="rgb(255, 0, 0)")throw Error("stale frame");
 const root=target.attachShadow({mode:"open"});
 root.adoptedStyleSheets=[sheet];
 const saved=root.adoptedStyleSheets;
 document.createElement("template").content.append(target);
 if(saved.length!==1)throw Error("inert owner");
 body.append(target);
 if(saved.length || root.adoptedStyleSheets!==saved)throw Error("moved host");
 `)
}

func TestRestrictedPseudoStyles(t *testing.T) {
	interopScript(t, `<style>
        li::first-line { color:green; border:solid red; transform:scale(2) }
        li::marker { color:red; opacity:0.5 }
    </style><ul><li>Item</li></ul>`, `
        const li = document.querySelector("li");
        const line = getComputedStyle(li, "::first-line");
        if (line.color !== "rgb(0, 128, 0)" || line.transform !== "none" || line.borderTopWidth !== "0px") throw Error("first line");
        const marker = getComputedStyle(li, "::marker");
        if (marker.color !== "rgb(255, 0, 0)" || marker.opacity !== "1" || marker.display !== "inline-block") throw Error("marker");
        li.style.listStylePosition = "inside";
        if (marker.display !== "inline") throw Error("inside");
    `)
}

func TestComputedPseudoStyles(t *testing.T) {
	interopScript(t, `<style>
		#item { width:100px }
		#item::before { content:"test";display:block;width:50% }
		#item::view-transition-new(*) { color:red }
		#item::view-transition-new(Card) { color:green }
		#item::picker-icon { width:13px }
	</style><div id=item></div>`, `
		const item = document.getElementById("item");
		const width = p => getComputedStyle(item,p).width;
		if (width("before") !== "100px" || width("::before ") !== "") throw Error("pseudo syntax");
		if (width(":bef\\oRE") !== "50px" || width("::before") !== "50px") throw Error("pseudo width");
		if (width("::picker-icon") !== "13px" || width(":picker-icon") !== "") throw Error("picker");
		if (getComputedStyle(item, "::view-transition-new(*)").length) throw Error("wildcard style read");
		const color = name => getComputedStyle(item, "::view-transition-new("+name+")").color;
		if (color("Card") !== "rgb(0, 128, 0)" || color("card") !== "rgb(255, 0, 0)") throw Error("transition name");
		item.style.display = "none";
		if (getComputedStyle(item, "::before").content !== '"test"') throw Error("hidden pseudo");
	`)
}

func TestTypedPropertyShapes(t *testing.T) {
	interopScript(t, "<div></div>", `
		const element = document.querySelector("div");
		const inline = element.attributeStyleMap, computed = element.computedStyleMap();
		inline.set("touch-action", new CSSKeywordValue("pan-x"));
		if (computed.get("touch-action").value !== "pan-x") throw Error("touch action");
		inline.set("border-image-width", CSS.px(3));
		if (inline.get("border-image-width").unit !== "px" ||
		    computed.get("border-image-width").constructor !== CSSStyleValue) throw Error("quad");
		inline.set("grid-template-columns", CSS.fr(2));
		try { inline.set("grid-template-columns", CSS.fr(-1)); throw Error("negative fr"); }
		catch (err) { if (!(err instanceof TypeError)) throw err; }
		if (inline.get("grid-template-columns").value !== 2) throw Error("changed grid");
	`)
}

func TestTypedComputedUnits(t *testing.T) {
	interopScript(t, "<div></div>", `
		const el = document.querySelector("div");
		const computed = el.computedStyleMap();
		el.style.cssText = "font-size:20px;line-height:1.5;color:currentcolor;shape-margin:calc(-2%)";
		if (computed.get("line-height").unit !== "number" || computed.get("line-height").value !== 1.5)
			throw Error("line height");
		if (getComputedStyle(el).lineHeight !== "30px") throw Error("resolved height");
		if (computed.get("color").value !== "currentcolor") throw Error("ink");
		if (computed.get("shape-margin").toString() !== "0%") throw Error("clamp");
		el.attributeStyleMap.set("line-height", CSS.percent(150));
		if (computed.get("line-height").toString() !== "30px") throw Error("percentage line height");
	`)
}

func TestTypedColors(t *testing.T) {
	interopScript(t, "<div></div>", `
		const red = CSSColorValue.parse("#ff0000");
		if (!(red instanceof CSSRGB) || red.r.value !== 255 || red.alpha.value !== 100) throw Error("rgb");
		const hue = CSSColorValue.parse("hsl(120 50% 25% / 0.5)");
		if (!(hue instanceof CSSHSL) || hue.s.value !== 50 || hue.alpha.value !== 50) throw Error("hsl");
		try { hue.s = CSS.px(2); throw Error("accepted a length"); }
		catch (err) { if (err.name !== "SyntaxError" || hue.s.value !== 50) throw err; }
		const el = document.querySelector("div");
		el.attributeStyleMap.set("color", new CSSRGB(1, 0, 0));
		if (getComputedStyle(el).color !== "rgb(255, 0, 0)") throw Error("color assignment");
	`)
}

func TestStyleMapRoundTrips(t *testing.T) {
	interopScript(t, "<div style='color-scheme:bar/*comment*/var(--theme)'></div>", `
		const el = document.querySelector("div"), map = el.attributeStyleMap;
		const parts = map.get("color-scheme");
		if (parts.length !== 2 || parts.toString() !== "bar/**/var(--theme)") throw Error("token boundary");
		map.set("opacity", CSS.percent(25));
		el.style.width = "10px";
		if (map.get("opacity").toString() !== "25%" || el.style.opacity !== "0.25" ||
		    el.computedStyleMap().get("opacity").value !== .25) throw Error("alpha unit");
		el.style.opacity = ".5";
		if (map.get("opacity").unit !== "number" || map.get("opacity").value !== .5) throw Error("stale unit");
	`)
}

func TestComputedBackgroundAndTiming(t *testing.T) {
	interopScript(t, "<div></div>", `
		const el = document.querySelector("div");
		el.style.background = "blue";
		const style = el.computedStyleMap();
		if (style.get("background").toString() !== "rgb(0, 0, 255) none repeat scroll 0% 0% / auto padding-box border-box")
			throw Error("background layers");
		el.attributeStyleMap.set("transition-timing-function", new CSSKeywordValue("step-end"));
		if (el.attributeStyleMap.get("transition-timing-function").value !== "step-end" ||
		    style.get("transition-timing-function").toString() !== "steps(1)") throw Error("easing");
	`)
}

func TestTypedTransformAndBorder(t *testing.T) {
	interopScript(t, "<div style='border-left-width:thick'></div>", `
		const el = document.querySelector("div");
		if (el.computedStyleMap().get("border-left-width").value !== 5 ||
		    getComputedStyle(el).borderLeftWidth !== "0px") throw Error("border");
		const sum = new CSSMathSum(CSS.px(1), CSS.em(2));
		const translate = new CSSTranslate(sum,CSS.px(0));
		if (String(translate) !== "translate(calc(2em + 1px), 0px)" ||
		    String(sum) !== "calc(1px + 2em)") throw Error("sum");
		const product = new CSSMathProduct(CSS.turn(1), 2);
		if (String(new CSSRotate(product)) !== "rotate(calc(2 * 360deg))") throw Error("rotation");
	`)
}

func TestTypedInterfaces(t *testing.T) {
	interopScript(t, "<div></div>", `
		if (!(window instanceof Window) || !(window instanceof EventTarget)) throw Error("window");
		const sum = new CSSMathSum(CSS.px(1), CSS.em(1));
		if (Object.getPrototypeOf(CSSMathSum) !== CSSMathValue || [...sum.values].length !== 2) throw Error("numeric prototype");
		const color = CSSColorValue.parse("color(display-p3 1 0.5 0 / 0.25)");
		if (!(color instanceof CSSColor) || color.channels[1].value !== 50 || color.alpha.value !== .25) throw Error("color");
		const channels = color.channels;
		color.channels = [0, 1, 0];
		if (channels !== color.channels || channels[1].value !== 100) throw Error("live channels");
	`)
}

func TestTypedSpecifiedNumbers(t *testing.T) {
	interopScript(t, "<div></div>", `
		const el = document.querySelector('div'), map = el.attributeStyleMap, computed = el.computedStyleMap();
		map.set('stroke-width', CSS.number(0));
		if (map.get('stroke-width').unit !== 'number' || computed.get('stroke-width').unit !== 'px') throw Error('SVG units');
		map.set('column-count', new CSSMathSum(2, 3));
		if (map.get('column-count').values.length !== 2 || computed.get('column-count').value !== 5) throw Error('column count');
		map.set('scroll-snap-type', 'inline proximity');
		if (String(map.get('scroll-snap-type')) !== 'inline proximity') throw Error('snap type');
        if (el.style.scrollSnapType !== 'inline') throw Error('canonical snap type');
	`)
}

func TestTypedLogicalPairs(t *testing.T) {
	interopScript(t, "<div></div>", `
		const el = document.querySelector('div'), map = el.attributeStyleMap, computed = el.computedStyleMap();
		map.set('margin-inline', CSS.px(7));
		if (computed.get('margin-inline').value !== 7) throw Error('equal sides');
		map.set('margin-inline-end', CSS.px(9));
		if (String(map.get('margin-inline')) !== '7px 9px') throw Error('unequal sides');
		map.set('white-space-collapse', 'preserve-spaces');
		if (computed.get('white-space-collapse').value !== 'preserve-spaces') throw Error('collapse');
	`)
}
