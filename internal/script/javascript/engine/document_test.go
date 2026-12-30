package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

func TestDocumentsAndNodeTypes(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><main>one</main>`))
	err := runInline(t, []string{`
 const same = (got, want) => { if (got !== want) throw Error(got + " is not " + want); };
 const fails = (name, run) => { try { run(); } catch (error) { return same(error.name, name); } throw Error("no " + name); };
 same(document.doctype.name, "html");
 same(document.doctype instanceof DocumentType, true);
 const text = document.querySelector("main").firstChild;
 same(text instanceof Text && text instanceof CharacterData && !(text instanceof Element), true);
 same(text.splitText(1).data, "ne");
 same(text.wholeText, "one");
 same(new Comment("a").data + new Text("b").length, "a1");
 const type = document.implementation.createDocumentType("svg", "p", "s");
 const made = document.implementation.createDocument("http://www.w3.org/2000/svg", "s:svg", type);
 same(made.contentType + made.documentElement.prefix + made.documentElement.localName, "image/svg+xmlssvg");
 same(made.doctype, type);
 fails("HierarchyRequestError", () => made.appendChild(made.createElement("b")));
 fails("HierarchyRequestError", () => document.body.appendChild(document.documentElement));
 fails("NotFoundError", () => document.body.removeChild(document.head));
 fails("NamespaceError", () => document.createElementNS(null, "a:b"));
 const source = '<?go on?><a xmlns="urn:a" xmlns:b="urn:b" b:c="1&amp;"><B/>x<!--y--></a>';
 const read = new DOMParser().parseFromString(source, "text/xml");
 same(read.firstChild.target + read.firstChild.data, "goon");
 same(read.documentElement.getAttributeNS("urn:b", "c") + read.documentElement.getAttribute("b:c"), "1&1&");
 same(read.documentElement.firstChild.tagName, "B");
 same(read.getElementsByTagName("b").length, 0);
 same(new XMLSerializer().serializeToString(read), source);
 same(new DOMParser().parseFromString("<a><b></a>", "text/xml").querySelector("parsererror") !== null, true);
 const custom = document.createEvent("CustomEvent");
 custom.initCustomEvent("go", true, false, 7);
 same(custom.type + custom.detail, "go7");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDocumentDomain(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<base href="https://assets.example.org/"><iframe srcdoc="<p>child"></iframe>`))
	err := runInline(t, []string{`
 "use strict";
 const host = "page.example.org";
 if (document.domain !== host) throw Error("domain: " + document.domain);
 document.domain = "example.org";
 if (document.domain !== host || location.origin !== "https://page.example.org:8443")
     throw Error("domain assignment changed the origin");
 window.addEventListener("load", () => {
     if (document.querySelector("iframe").contentDocument.domain !== host)
         throw Error("srcdoc lost the parent domain");
 });
 `}, doc, protocol.Window{URL: "https://page.example.org:8443/path"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMetaElement(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<meta name="description" content="example">`))
	err := runInline(t, []string{`
 const meta = document.querySelector("meta");
 if (!(meta instanceof HTMLMetaElement) || !(meta instanceof HTMLElement) ||
     meta.name !== "description" || meta.content !== "example" || document.head instanceof HTMLMetaElement)
     throw Error("parsed metadata");
 const observer = new MutationObserver(records => {
     for (const record of records) for (const node of record.addedNodes)
         if (node instanceof HTMLMetaElement) document.body.id = node.content;
 });
 observer.observe(document.head, {childList:true});
 const added = document.createElement("meta");
 added.httpEquiv = "refresh";
 added.content = "updated";
 if (added.getAttribute("http-equiv") !== "refresh") throw Error("http-equiv");
 document.head.append(added);
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
	if len(selector.QueryAll(doc, "body#updated")) != 1 {
		t.Fatal("observer missed the inserted meta element")
	}
}

func TestListsAttributesAndTokens(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><main><b name=one></b><i class="a b a" id=two></i></main>`))
	err := runInline(t, []string{`
 const same = (got, want) => { if (got !== want) throw Error(got + " is not " + want); };
 const fails = (name, run) => { try { run(); } catch (error) { return same(error.name, name); } throw Error("no " + name); };
 const main = document.querySelector("main"), all = main.getElementsByTagName("*"), found = document.querySelectorAll("b, i");
 same(all instanceof HTMLCollection && found instanceof NodeList && !Array.isArray(found), true);
 same(Object.getOwnPropertyNames(all).join(), "0,1,one,two");
 same(all.namedItem("one"), found[0]);
 same([...found].length + found.item(1).id, "2two");
 const el = document.createElement("div");
 el.setAttribute("Foo", "bar");
 const attr = el.attributes[0];
 same(attr, el.getAttributeNode("foo"));
 same(attr.nodeType + attr.name + attr.value, "2foobar");
 el.removeAttribute("foo");
 same(attr.ownerElement + attr.value, "nullbar");
 found[0].setAttributeNode(attr);
 fails("InUseAttributeError", () => el.setAttributeNode(attr));
 el.setAttributeNS("urn:x", "p:q", "v");
 same(el.attributes[0].prefix + el.getAttributeNS("urn:x", "q") + el.getAttribute("p:q"), "pvv");
 fails("InvalidCharacterError", () => el.setAttribute("a b", ""));
 const names = document.getElementById("two").classList;
 same(names.length + names[1] + names, "2ba b a");
 names.add("c");
 same(names.value, "a b c");
 same(names, document.getElementById("two").classList);
 fails("SyntaxError", () => names.add(""));
 fails("InvalidCharacterError", () => names.toggle("a b"));
 main.append(found[1], "x", found[0]);
 same(main.innerHTML, '<i class="a b c" id="two"></i>x<b name="one" foo="bar"></b>');
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRangesEditAndFollow(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><main><p>abcdef</p><p>ghi<b>jkl</b></p></main>`))
	err := runInline(t, []string{`
 const same = (got, want) => { if (got !== want) throw Error(got + " is not " + want); };
 const main = document.querySelector("main"), [one, two] = main.children, b = main.querySelector("b");
 const range = new Range(), held = new Range();
 range.setStart(one.firstChild, 2);
 range.setEnd(b.firstChild, 1);
 held.setStart(one.firstChild, 4);
 held.setEnd(main, 2);
 same(range.toString(), "cdefghij");
 same(range.comparePoint(two, 0), 0);
 const copy = document.createElement("div");
 copy.append(range.cloneContents());
 same(copy.innerHTML, "<p>cdef</p><p>ghi<b>j</b></p>");
 copy.replaceChildren(range.extractContents());
 same(copy.innerHTML, "<p>cdef</p><p>ghi<b>j</b></p>");
 same(main.innerHTML, "<p>ab</p><p><b>kl</b></p>");
 same(held.startOffset, 2);
 range.insertNode(document.createElement("hr"));
 same(main.innerHTML, "<p>ab</p><hr/><p><b>kl</b></p>");
 same(held.endOffset, 3);
 range.selectNodeContents(b);
 range.surroundContents(document.createElement("u"));
 same(b.innerHTML, "<u>kl</u>");
 one.firstChild.insertData(0, "xx");
 same(held.startOffset, 4);
 one.remove();
 same(held.startContainer === main && held.startOffset === 0 && held.endOffset === 2, true);
 const chosen = getSelection();
 chosen.setBaseAndExtent(two, 1, two, 0);
 same(chosen.toString() + chosen.direction + chosen.anchorOffset, "klbackward1");
 chosen.removeAllRanges();
 same(chosen.rangeCount, 0);
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestGeometry(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><p style="transform:skewX(45deg)">x</p>`))
	err := runInline(t, []string{`
 const same = (got, want) => { if (String(got) !== String(want)) throw Error(got + " is not " + want); };
 same(SVGMatrix === DOMMatrix && SVGRect === DOMRect && SVGPoint === DOMPoint, true);
 same(Object.hasOwn(DOMMatrix, "fromMatrix"), true);
 same(Object.keys(DOMMatrix.prototype).includes("m11"), true);
 const affine = new DOMMatrix([1,-.5,.5,0,.5,2,-.5,0,0,0,1,0,10,20,10,1]);
 same(affine.multiply(affine.inverse()).isIdentity, true);
 same(new DOMMatrix("scale(2) translateX(5px)"), "matrix(2, 0, 0, 2, 10, 0)");
 same(new DOMMatrix().rotate(90).inverse().transformPoint({x: 0, y: 1}).x.toFixed(6), "1.000000");
 same(new DOMMatrix([1, 2, 2, 4, 0, 0]).inverse().is2D, false);
 same(DOMMatrix.fromMatrix({m34: 1}).is2D, false);
 same(new DOMPoint(5, 4).matrixTransform(new DOMMatrix([2, 0, 0, 2, 10, 10])).x, 20);
 same(DOMQuad.fromRect({x: 2, y: 3, width: 4, height: -5}).getBounds().y, -2);
 same(JSON.stringify(new DOMRect(1, 2, -3, 4)), '{"x":1,"y":2,"width":-3,"height":4,"top":2,"right":1,"bottom":6,"left":-2}');
 same(new DOMRect(1) instanceof DOMRectReadOnly, true);
 same(structuredClone(new DOMMatrix([1, 0, 0, 1, 7, 8])).e, 7);
 for (const text of ["translateX(5em)", "scale(2 2)", "rotate(5)", "none;"]) {
   let name;
   try { new DOMMatrix(text); } catch (error) { name = error.name; }
   same(name, "SyntaxError");
 }
 const style = getComputedStyle(document.querySelector("p")).transform;
 same(new DOMMatrix(style).c.toFixed(6), "1.000000");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRegisterProperty(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>@property --gap { syntax: "<length>"; inherits: true; initial-value: 1px }</style><p style="--gap: 2em; font-size: 10px"><i></i></p>`))
	err := runInline(t, []string{`
 const same = (got, want) => { if (String(got) !== String(want)) throw Error(got + " is not " + want); };
 const thrown = f => { try { f(); } catch (error) { return error.name; } };
 const p = document.querySelector("p"), i = document.querySelector("i");
 same(getComputedStyle(i).getPropertyValue("--gap"), "20px");
 CSS.registerProperty({name: "--gap", syntax: "<length>", inherits: false, initialValue: "3px"});
 same(getComputedStyle(p).getPropertyValue("--gap"), "20px");
 same(getComputedStyle(i).getPropertyValue("--gap"), "3px");
 same(thrown(() => CSS.registerProperty({name: "--gap", inherits: false})), "InvalidModificationError");
 same(thrown(() => CSS.registerProperty({name: "--em", syntax: "<length>", inherits: false, initialValue: "2em"})), "SyntaxError");
 same(thrown(() => CSS.registerProperty({name: "gap", inherits: false})), "SyntaxError");
 same(thrown(() => CSS.registerProperty({inherits: false})), "TypeError");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTypedValues(t *testing.T) {
	const page = `<style id="s">p { width: 50%; columns: 3 }</style><p id="p" style="color: currentcolor; transform: translateX(10px)">x</p>`
	doc, _ := html.Parse(strings.NewReader("<!doctype html>" + page))
	err := runInline(t, []string{`
const is = (got, want) => { if (String(got) !== String(want)) throw Error(got + " is not " + want); };
const p = document.getElementById("p"), own = p.attributeStyleMap, all = p.computedStyleMap();
is(CSS.px(5) + " " + CSS.percent(2) + " " + CSS.px(1).add(CSS.em(2)), "5px 2% calc(1px + 2em)");
is(CSS.in(1).to("px").value + " " + CSSNumericValue.parse("calc(1px + 1in)"), "96 calc(97px)");
own.set("height", CSS.px(20)); own.set("opacity", 0.5);
is(p.style.height + " " + p.style.opacity, "20px 0.5");
own.set("margin-top", new CSSMathSum(CSS.px(1), CSS.percent(2)));
is(p.style.marginTop, "calc(2% + 1px)");
is(own.get("transform")[0].x + " " + own.get("color").constructor.name, "10px CSSKeywordValue");
is(all.get("width") + " " + all.get("height") + " " + all.get("column-count"), "50% 20px 3");
let threw = 0;
for (const run of [() => own.set("width", CSS.deg(1)), () => own.set("lemon", 1), () => own.set("width", CSS.number(0)), () => new CSSStyleValue])
    try { run(); } catch (e) { threw += e instanceof TypeError; }
is(threw, 4);
document.styleSheets[0].cssRules[0].styleMap.set("width", CSS.percent(25));
is(all.get("width") + "", "25%");
own.set("transition-duration", CSS.s(1)); own.append("transition-duration", CSS.ms(5));
is(own.getAll("transition-duration").join(), "1s,5ms");
is(own.has("--a") + " " + (own.set("--a", new CSSUnparsedValue(["x ", new CSSVariableReferenceValue("--b")])), own.get("--a")), "false x var(--b)");
own.clear();
is(own.size + " " + p.getAttribute("style"), "0 ");
is("textOverflow" in p.style && getComputedStyle(p).columnCount, "3");
`}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTextControlSelection(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<input value="a😀bc"><textarea></textarea>`))
	err := runInline(t, []string{`
 const input = document.querySelector("input"), area = document.querySelector("textarea");
 input.setSelectionRange(1, 3, "backward");
 input.value = input.value;
 if (input.selectionDirection !== "backward") throw Error("same value lost direction");
 input.setRangeText("ok");
 if (input.value !== "aokbc" || input.selectionStart !== 1 || input.selectionEnd !== 3) throw Error("replacement");
 input.type = "number";
 if (input.selectionEnd !== null) throw Error("number selected");
 try { input.select(); input.setSelectionRange(0, 1); throw Error("allowed"); }
 catch (e) { if (e.name !== "InvalidStateError") throw e; }
 area.value = "ab\r\ncd";
 area.setRangeText("X", 1, 3, "end");
 if (area.value !== "aXcd" || area.selectionStart !== 2 || area.selectionEnd !== 2) throw Error("textarea");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestClickActivationPath(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<label for="a"><span>click</span></label><label for="b"></label><input id="a" type="checkbox"><input id="b" type="checkbox"><input name="g" type="radio" checked><input name="g" type="radio">`))
	err := runInline(t, []string{`
		const [a,b,c,d] = document.querySelectorAll("input");
		const span = document.querySelector("span");
		span.onclick = () => document.querySelectorAll("label")[1].append(span);
		span.click();
		if (!a.checked || b.checked) throw Error("label changed during dispatch");
		a.indeterminate = true;
		let seen = false;
		a.onclick = e => { seen = !a.checked && !a.indeterminate; e.preventDefault(); };
		a.click();
		if (!seen || !a.checked || !a.indeterminate) throw Error("checkbox rollback");
		d.onclick = e => { seen = d.checked && !c.checked; e.preventDefault(); };
		d.click();
		if (!seen || !c.checked || d.checked) throw Error("radio rollback");
	`}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestNestedListenerException(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<body>"))
	err := runInline(t, []string{`
		const target = new EventTarget(), failure = new Error("failed"), log = [];
		window.onerror = (message, file, line, column, error) => {
			if (error === failure) log.push(window.event.type);
			return true;
		};
		target.addEventListener("inner", () => { throw failure; });
		target.addEventListener("inner", () => log.push(window.event.type));
		target.addEventListener("outer", () => {
			target.dispatchEvent(new Event("inner"));
			log.push(window.event.type);
		});
		target.dispatchEvent(new Event("outer"));
		if (window.event !== undefined || log.join() !== "error,inner,outer") throw Error(log);
	`}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRequestSubmitValidation(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<form id="f"><input required></form><button form="f" formnovalidate></button>`))
	err := runInline(t, []string{`
		const form = document.querySelector("form"), button = document.querySelector("button");
		let submissions = 0, invalid = 0;
		form.querySelector("input").addEventListener("invalid", () => { invalid++; form.requestSubmit(); });
		form.onsubmit = event => {
			event.preventDefault();
			if (event.submitter === button) submissions++;
			form.requestSubmit(button);
		};
		form.requestSubmit();
		form.requestSubmit(button);
		if (invalid !== 1 || submissions !== 1) throw Error([invalid, submissions]);
	`}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMutationReplacementRecords(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<main><b></b><i></i></main>"))
	err := runInline(t, []string{`
		const parent = document.querySelector("main"), [a,b] = parent.children;
		const frag = document.createDocumentFragment();
		frag.append("left", "right");
		const observer = new MutationObserver(() => {});
		for (const target of [parent, frag]) observer.observe(target, {childList:true});
		parent.replaceChild(frag, a);
		const [empty, replace, extra] = observer.takeRecords();
		if (extra || empty.target !== frag || empty.removedNodes.length !== 2 ||
			replace.target !== parent || replace.removedNodes.item(0) !== a ||
			replace.addedNodes[1] !== empty.removedNodes[1] || replace.nextSibling !== b)
			throw Error("fragment replacement records");
		parent.replaceChildren(b);
		const [all, more] = observer.takeRecords();
		if (more || all.removedNodes.length !== 3 || all.addedNodes[0] !== b ||
			replace.addedNodes.length !== 2) throw Error("replace all records");
		b.outerHTML = "<em>one</em><i>two</i>";
		const [html] = observer.takeRecords();
		if (html.addedNodes.length !== 2 || html.removedNodes[0] !== b) throw Error("outerHTML");
	`}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLiveValidityState(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<input required pattern="[A-Z]+">`))
	err := runInline(t, []string{`
		const input = document.querySelector("input"), state = input.validity;
		if (!(state instanceof ValidityState) || !state.valueMissing) throw Error("required");
		input.value = "abc";
		if (state.valueMissing || !state.patternMismatch) throw Error("pattern");
		input.value = "ABC";
		if (!state.valid || state !== input.validity) throw Error("stale validity");
	`}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}
