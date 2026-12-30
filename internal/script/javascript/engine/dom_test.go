package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

func TestDOM(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<main id="root"><input type=checkbox><div>old</div></main>`))
	if err != nil {
		t.Fatal(err)
	}
	err = runInline(t, []string{`
 const main=document.getElementById("root");
 if(main!==document.body.firstChild||main.parentElement!==document.body) throw Error("identity");
 main.querySelector("input").checked=true;
 const link=document.createElement("a");
 link.href="next"; link.classList.add("new","selected"); link.classList.remove("new");
 link.textContent="<strong>literal</strong>";
 main.append(link);
 const div=main.querySelector("div");
 div.innerHTML="<p>title</p><p>subtitle</p>";
 div.insertBefore(link,div.firstChild);
 div.removeChild(div.children[2]);
 div.children[1].append(document.createTextNode("!"));
 `, `
 if(link.href!=="https://example.invalid/book/next"||main.querySelectorAll(".selected, p").length!==2||
 div.textContent!=="<strong>literal</strong>title!"||!div.innerHTML.includes("&lt;strong&gt;"))throw Error("mutation");
 `}, doc, protocol.Window{URL: "https://example.invalid/book/doc"})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"main > input:checked", "div > a.selected:first-child", "div > p:last-child"} {
		if len(selector.QueryAll(doc, query)) != 1 {
			t.Error(query)
		}
	}
	if err := runInline(t, []string{"document.body.appendChild(document.body)"}, doc, protocol.Window{}); err == nil {
		t.Error("allowed cycle")
	}
}

func TestInnerHTMLRawText(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<script type="text/template"><li class="metric"><%= count %> & more</li></script><ul></ul>`))
	if err != nil {
		t.Fatal(err)
	}
	err = runInline(t, []string{`
 const source = document.querySelector("script").innerHTML;
 if (source !== '<li class="metric"><%= count %> & more</li>') throw Error(source);
 const list = document.querySelector("ul");
 list.innerHTML = source.replace("<%= count %>", "42");
 if (list.querySelector(".metric")?.textContent !== "42 & more") throw Error(list.innerHTML);

 const style = document.createElement("style");
 style.textContent = 'a > b { content: "<&" }';
 if (style.innerHTML !== style.textContent) throw Error(style.innerHTML);
 const textarea = document.createElement("textarea");
 textarea.textContent = "<b>&";
 if (textarea.innerHTML !== "&lt;b&gt;&amp;") throw Error(textarea.innerHTML);
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCustomElementStartup(t *testing.T) {
	root, err := html.Parse(strings.NewReader("<book-index></book-index><input id=toggle type=checkbox>"))
	if err != nil {
		t.Fatal(err)
	}
	err = runInline(t, []string{`
 class Index extends HTMLElement {
   constructor(){ super(); this.classList.add("initialized") }
   connectedCallback(){
     this.innerHTML='<a href="chapter?x=1#top">Read</a>';
     const link = this.querySelector("a");
     if(link.pathname!=="/book/chapter"||link.hash!=="#top"||link.search!=="?x=1")throw Error("url");
     link.after(link.cloneNode(true));
   }
 }
 customElements.define("book-index", Index);
 document.addEventListener("DOMContentLoaded",()=>{
    document.getElementById("toggle").checked=document.body.clientWidth>=900;
 });
 window.addEventListener("load",()=>{
    if(document.readyState!=="complete") throw Error("not ready");
    document.body.className="loaded";
 });
 `}, root, protocol.Window{URL: "https://example.invalid/book/index", Width: 1280})
	if err != nil {
		t.Fatal(err)
	}
	if len(selector.QueryAll(root, "body.loaded book-index.initialized a")) != 2 || len(selector.QueryAll(root, "input:checked")) != 1 {
		t.Error("custom element or lifecycle failed")
	}
}

func runInline(t *testing.T, scripts []string, root *html.Node, w protocol.Window) error {
	t.Helper()
	return RunScripts(t.Context(), protocol.Inline(scripts), root, w, func(err error) { t.Error(err) })
}

func TestHeadScriptAppendsBeforeBody(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><head><script></script><script defer src="later.js"></script></head><body></body>`))
	err := RunScripts(t.Context(), []protocol.Script{
		{Element: 1, Code: `document.documentElement.append("early")`},
		{Element: 2, Code: `document.documentElement.append("late")`},
	}, doc, protocol.Window{}, func(err error) { t.Error(err) })
	if err != nil {
		t.Fatal(err)
	}
	body := selector.QueryAll(doc, "body")[0]
	if body.PrevSibling == nil || body.PrevSibling.Data != "early" || body.NextSibling == nil || body.NextSibling.Data != "late" {
		t.Fatal("root contents out of parser order")
	}
}

func TestExternalException(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p>original"))
	var warnings []error
	err := RunScripts(t.Context(), []protocol.Script{
		{Code: `document.querySelector("p").textContent="one"`},
		{Name: "bad.js", Code: "throw Error('failed')"},
		{Code: `document.querySelector("p").append("two")`},
	}, doc, protocol.Window{}, func(err error) { warnings = append(warnings, err) })
	if err != nil || len(warnings) != 1 || selector.QueryAll(doc, "p")[0].LastChild.Data != "two" {
		t.Fatal(err, warnings)
	}
}

func TestNodeStream(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<code>one<!--skip--><span class="keyword">two</span>three</code>`))
	err := runInline(t, []string{`
 const code=document.querySelector('code');
 const sheet=document.createElement('link');
 sheet.disabled=true;
 if(!sheet.hasAttribute('disabled'))throw Error('disabled');
 sheet.disabled=false;
 if(sheet.hasAttribute('disabled'))throw Error('enabled');
 console.warn('isolated warning', sheet);
 let text='';
 for(let n=code.firstChild;n;n=n.nextSibling){
   if(n.nodeType===3)text+=n.nodeValue;
   if(n.nodeType===1){
     if(n.previousSibling.nodeType!==8||n.nodeValue!==null||n.attributes[0].nodeName!=="class"||n.attributes[0].value!=="keyword")throw Error("attributes");
     text+=n.firstChild.nodeValue;
   }
 }
 if(text!=="onetwothree")throw Error(text);
 code.firstChild.nodeValue='changed';
 if(code.textContent!=="changedtwothree")throw Error("nodeValue");
 const t=document.createTextNode('abcd');
 t.appendData('e'); t.insertData(1,'X'); t.deleteData(0,1); t.replaceData(1,2,'-');
 if(t.data!=='X-de'||t.substringData(1,2)!=='-d')throw Error("character data "+t.data);
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestScopedSelectors(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<main><p><b></b></p><b></b></main>"))
	err := runInline(t, []string{`
 const m=document.querySelector("main"), b=m.querySelector("b");
 if(!b.matches("p > b, i")||b.matches("main > b")||b.closest("main")!==m||b.closest(":scope")!==b)throw Error("ancestor");
 const list=m.querySelectorAll(":is(:scope) > b");
 if(list.length!==1||list.item(0)!==m.lastChild||list.item(1)!==null||document.querySelector(":scope")!==document.documentElement)throw Error("scope");
 b.remove();
 if(b.closest("main")||!b.matches("b")||b.closest("b")!==b)throw Error("detached");
 for(const op of ["querySelector","querySelectorAll","matches","closest"]){
 let caught=false;try{m[op]("[")}catch(e){caught=e.name==="SyntaxError"}
 if(!caught)throw Error(op);
 }
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTraversalAndData(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<main data-test-id="abc"><i></i> gap <!--c--><b></b></main>`))
	err := runInline(t, []string{`
 const m=document.querySelector("main"), a=m.firstElementChild, b=m.lastElementChild;
 const children=m.children, all=m.childNodes, old=m.querySelectorAll("*"), tags=m.getElementsByTagName("I"), classes=m.getElementsByClassName("a:b second");
 if(a.nextElementSibling!==b||b.previousElementSibling!==a||!m.contains(a)||!m.contains(m)||a.ownerDocument!==document||a.getRootNode()!==document)throw Error("relations");
 b.remove();a.className="second a:b";
 if(m.childElementCount!==1||all.length!==3||children.item(1)!==null||old.length!==2||b.isConnected||b.getRootNode()!==b||!a.isConnected)throw Error("detach");
 m.append(document.createElement("i"));
 if(tags.length!==2||classes[0]!==a||Array.from(children).length!==2||children!==m.children)throw Error("live");
 const data=m.dataset;
 if(data.testId!=="abc"||Object.keys(data)[0]!=="testId")throw Error("read");
 data.maxCount=3;delete data.testId;
 if("testId" in data||m.getAttribute("data-max-count")!=="3")throw Error("write");
 m.setAttribute("data-max-count","4");
 if(data.maxCount!=="4")throw Error("reflect");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSelectorEscapes(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<div></div>"))
	err := runInline(t, []string{`
 const el=document.querySelector("div");
 for(const id of ["1234","-9x","-","a:b",".foo[bar]","a,b","\\\\","hello world ","x💡","a\t5", "a'b"]){
 el.id=id;
 const q="#"+CSS.escape(id);
 if(document.querySelector(q)!==el || !el.matches(q))throw Error(q);
 }
 if(CSS.escape("0a")!=="\\30 a"||CSS.escape("\0")!=="\uFFFD")throw Error("serialization");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestIDEncodingBoundary(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<div></div>"))
	err := runInline(t, []string{`
 const div=document.querySelector("div");
 for(const id of ["a\0b","a\ud800b","a\udfffb"]){
 div.id=id;
 if(div.id!==id||div.attributes[0].value!==id||document.getElementById(id)!==div)throw Error("lost DOM ID");
 if(div.matches("#a\ufffdb")||document.getElementById("a\ufffdb"))throw Error("false match");
 }
 if(div.outerHTML!=='<div id="a\ufffdb"></div>')throw Error("serialization");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
	if id, _ := state.Attr(selector.QueryAll(doc, "div")[0], "id"); id != "a\ufffdb" {
		t.Fatalf("snapshot ID %q", id)
	}
}

func TestLiveIterationAfterMutation(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<main><b id=first></b><i></i><b id=last></b></main>"))
	err := runInline(t, []string{`
 const m=document.querySelector("main"), nodes=m.childNodes, children=m.children;
 const fixed=m.querySelectorAll("b"), first=children.first, last=children.last;
 const entries=nodes.entries(), item=nodes.item;
 if(entries.next().value[1]!==first)throw Error("first");
 first.remove();
 if(entries.next().value[1]!==last||item.call(nodes,1)!==last||fixed[0]!==first||children.first!==undefined)throw Error("stale index");
 last.id="item";
 if(typeof children.item!=="function"||children.namedItem("item")!==last||children.last!==undefined)throw Error("name collision");
 const visited=[];
 nodes.forEach((n,i,list)=>{
   if(list!==nodes)throw Error("forEach receiver");
   visited.push(n.localName);
   if(i===0)m.append(document.createElement("em"));
 });
 if(visited.join()!=="i,b"||Array.from(nodes.keys()).join()!=="0,1,2")throw Error("iteration length");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAnonymousDocument(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p>anonymous"))
	err := runInline(t, []string{`"use strict"; document.cookie="foo=bar"; if(document.cookie!=="" || document.referrer!=="" || navigator.cookieEnabled!==false) throw Error("unexpected credentials")`}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestToggleAttribute(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p data-test=original>"))
	err := runInline(t, []string{`
 const p=document.querySelector("p")
 if(document.defaultView!==window || document.implementation.createHTMLDocument().defaultView!==null) throw Error("view")
 if(!p.toggleAttribute("data-test",true)||p.getAttribute("data-test")!=="original") throw Error("overwrite")
 if(p.toggleAttribute("data-test")||p.hasAttribute("data-test")) throw Error("remove")
 if(!p.toggleAttribute("data-test")||p.getAttribute("data-test")!=="") throw Error("add")
 if(p.toggleAttribute("data-test",false)) throw Error("force")
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestHTMLAnchorElement(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<a href="#target">Jump</a><div id="target"></div>`))
	if err != nil {
		t.Fatal(err)
	}
	err = runInline(t, []string{`
 const link=document.querySelector("a");
 if (!(link instanceof HTMLAnchorElement) || !(link instanceof HTMLElement) ||
     !(document.createElement("A") instanceof HTMLAnchorElement) ||
     document.getElementById("target") instanceof HTMLAnchorElement) throw Error("anchor interface");
 if (link.hash !== "#target") throw Error("fragment");
 `}, doc, protocol.Window{URL: "https://example.org/"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestHarnessPrerequisites(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>#box{color:green;background-color:transparent}</style><div id="box"><b id="inner">x</b></div><input id="field">`))
	err := runInline(t, []string{`
 function check(ok, name) { if (!ok) throw Error(name); }
 check(window.parent === window && window.top === window && window.opener === null, "frames");
 check(box === document.getElementById("box") && inner.localName === "b", "named access");
 box = 1; check(box === 1, "named access is replaceable");
 const el = document.getElementById("box"), style = getComputedStyle(el);
 check(style.color === "rgb(0, 128, 0)" && style.backgroundColor === "rgba(0, 0, 0, 0)", "colours " + style.color + " " + style.backgroundColor);
 let error;
 try { document.querySelector(":not()"); } catch (e) { error = e; }
 check(error instanceof DOMException && error.name === "SyntaxError" && error.code === 12, "selector error");
 check(CSS.supports("color", "red") && CSS.supports("(color: red)") && CSS.supports("color: red") && !CSS.supports("color", "nonsense"), "supports");
 const a = document.createElementNS("http://www.w3.org/1999/xhtml", "i"), c = document.createElement("u");
 inner.before(a, "one"); el.prepend(c);
 check(el.firstChild === c && inner.previousSibling.data === "one" && inner.previousSibling.previousSibling === a, "before and prepend");
 check(el.insertAdjacentElement("afterend", document.createElement("p")).previousSibling === el, "insertAdjacentElement");
 el.insertAdjacentText("beforeend", "tail"); check(el.lastChild.data === "tail", "insertAdjacentText");
 el.replaceChildren("only"); check(el.childNodes.length === 1 && el.textContent === "only", "replaceChildren");
 let events = [];
 for (const type of ["focus", "blur", "click"]) field.addEventListener(type, e => events.push(e.type));
 field.focus(); check(document.activeElement === field, "focus");
 field.click(); field.blur();
 check(document.activeElement === document.body && events.join() === "focus,click,blur", "events " + events);
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestOpenSelectOptions(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><select id="menu" style="appearance:base-select;width:150px"><option>first<option id="second">second</select>`))
	err := runInline(t, []string{`
 const menu = document.querySelector("select"), option = menu.options[1];
 const closed = menu.getBoundingClientRect();
 menu.dispatchEvent(new MouseEvent("click", {detail:1, bubbles:true}));
 if (!menu.matches(":open")) throw Error("closed");
 const r = option.getBoundingClientRect();
 if (r.width <= 0 || r.height <= 0 || r.top < closed.bottom) throw Error("picker geometry " + JSON.stringify(r));
 option.focus();
 if (!option.matches(":focus-within") || document.body.matches(":focus-within")) throw Error("picker focus");
 option.click();
 if (menu.selectedIndex !== 1 || menu.matches(":open")) throw Error("selection");
 `}, doc, protocol.Window{Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestFocusState(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>:focus{color:red}:focus-within{background-color:green}</style><section><div id="plain">x</div><div id="tab" tabindex="0"><b>y</b></div><input id="field" disabled></section>`))
	err := runInline(t, []string{`
 function check(ok, name) { if (!ok) throw Error(name); }
 const tab = document.getElementById("tab"), section = document.querySelector("section");
 plain.focus(); field.focus();
 check(document.activeElement === document.body && !document.querySelector(":focus"), "not focusable");
 tab.focus();
 check(tab.matches(":focus:focus-visible:focus-within") && section.matches(":focus-within:not(:focus)"), "focus matches");
 check(getComputedStyle(tab).color === "rgb(255, 0, 0)" && getComputedStyle(section).backgroundColor === "rgb(0, 128, 0)", "focus styles");
 check(tab.attributes.length === 2 && !tab.outerHTML.includes("focus") && !tab.cloneNode().matches(":focus"), "marks are hidden");
 check(tab.tabIndex === 0 && plain.tabIndex === -1, "tabIndex");
 tab.remove();
 check(document.activeElement === document.body && !section.matches(":focus-within"), "removal");
 section.append(tab); tab.focus(); tab.blur();
 check(!document.querySelector(":focus, :focus-within"), "blur");
 section.append(tab); tab.focus();
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
	// The marks survive into the tree the page is laid out from.
	if found := selector.QueryAll(doc, ":focus"); len(found) != 1 || len(selector.QueryAll(doc, ":focus-within")) < 2 {
		t.Fatal("focus not kept in the document")
	}
}

func TestStyleSheetRules(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style id="s">@media all { b { color: red } } DIV  >  .a:NOT( [x=y] ){color:red;margin:0 !important} %bad { color: red }</style><div><p class="a">x</p></div>`))
	err := runInline(t, []string{`
 function check(ok, name) { if (!ok) throw Error(name); }
 function same(got, want) { if (got !== want) throw Error(JSON.stringify(got) + " is not " + JSON.stringify(want)); }
 const sheet = document.getElementById("s").sheet, rules = sheet.cssRules, p = document.querySelector("p");
 same(rules.length, 2);
 const pages = new CSSStyleSheet();
 pages.replaceSync('@page auto { @bottom-center { content: "Page" } padding-left:10px; size: portrait a4; }');
 const page = pages.cssRules[0];
 same(page.style.paddingLeft,"10px");
 same(page.style.size,"a4");
 same(page.cssRules[0].name,"bottom-center");
 same(page.cssRules[0].parentRule,page);
 page.insertRule("@top-left {}",0);
 page.cssRules[0].style.color="red";
 check(page.cssText.includes("@top-left { color: red; }"),"margin rule update");
 page.deleteRule(0);
 same(page.cssRules.length,1);
 const sheetTry = new CSSStyleSheet();
 sheetTry.replaceSync("@position-try --below { top: anchor(bottom); color: red; left: 1px !important; }");
 const fallback = sheetTry.cssRules[0];
 check(fallback instanceof CSSPositionTryRule && fallback.style instanceof CSSPositionTryDescriptors, "position try");
 check(fallback.style instanceof CSSStyleDeclaration && !(p.style instanceof CSSPositionTryDescriptors), "descriptor inheritance");
 same(fallback.style.length, 1);
 same(fallback.style.top, "anchor(bottom)");
 fallback.style.marginBlock = "2px";
 same(fallback.style.getPropertyValue("margin-block"), "2px");
 same(rules[1].selectorText, 'DIV > .a:not([x="y"])');
 same(rules[1].cssText, 'DIV > .a:not([x="y"]) { color: red; margin: 0px !important; }');
 same(rules[1].style.color, "red");
 same(getComputedStyle(p).color, "rgb(255, 0, 0)");
 rules[1].style.color = "green";
 same(getComputedStyle(p).color, "rgb(0, 128, 0)");
 rules[1].selectorText = "#none";
 check(getComputedStyle(p).color !== "rgb(0, 128, 0)", "selectorText applies");
 rules[1].selectorText = "!";
 same(rules[1].selectorText, "#none");
 same(sheet.insertRule("p{color:blue}", 2), 2);
 check(rules === sheet.cssRules && rules.length === 3, "list is live");
 same(getComputedStyle(p).color, "rgb(0, 0, 255)");
 sheet.deleteRule(2);
 same(rules.length, 2);
 for (const bad of ["p{} b{}", "!{}", "p"]) {
   try { sheet.insertRule(bad); throw Error("accepted " + bad); } catch (e) { same(e.name, "SyntaxError"); }
 }
 try { sheet.insertRule("p{}", 9); throw Error("accepted index"); } catch (e) { same(e.name, "IndexSizeError"); }
 const style = document.createElement("style");
 same(style.sheet, null);
 document.head.append(style);
 const detached = style.sheet;
 style.remove();
 detached.insertRule("a{}");
 same(detached.cssRules[0].cssText, "a { }");
 for (const [from, to] of [["*|*:has(*)", ":has(*)"], [":not(*|*)", ":not(*)"], ["a[hreflang|='en']", 'a[hreflang|="en"]'], [".a:has(~ .b)", ".a:has(~ .b)"],
   [":nth-child( ODD  of  .a,.b )", ":nth-child(2n+1 of .a, .b)"], [":nth-child(-n+3)", ":nth-child(-n+3)"], [":is(a, !, b)", ":is(a, !, b)"], ["[a='b' I]", '[a="b" i]'],
   [".\\31 a", ".\\31 a"], ["a+b~c>d  e", "a + b ~ c > d e"], ["*", "*"], ["*.a", ".a"], [":lang(en,'fr')", ':lang(en, "fr")']]) {
   detached.cssRules[0].selectorText = from;
   same(detached.cssRules[0].selectorText, to);
 }
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestNestedStyleRules(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style id="s">.a { color: red; > .b { color: blue } --x: 1; @media all { --y: 2 } @font-face { color: red } %bad { color: red } .c { content: "}" } }
.a::before { content: "x"; --x: before }</style><div class="a"><p class="b">x</p></div>`))
	err := runInline(t, []string{`
 function same(got, want) { if (got !== want) throw Error(JSON.stringify(got) + " is not " + JSON.stringify(want)); }
 function throws(name, run) { try { run(); } catch (e) { return same(e.name, name); } throw Error("no " + name); }
 const outer = document.getElementById("s").sheet.cssRules[0], rules = outer.cssRules;
 const a = document.querySelector(".a"), b = document.querySelector(".b");
 same(outer.cssText, '.a {\n  color: red;\n  & > .b { color: blue; }\n  --x: 1;\n  @media all {\n  --y: 2;\n}\n  & .c { content: "}"; }\n}');
 same(outer.style.length, 1);
 same(rules[0].parentRule, outer);
 same(rules[1] instanceof CSSNestedDeclarations, true);
 rules[0].style.color = "green";
 same(getComputedStyle(b).color, "rgb(0, 128, 0)");
 rules[0].selectorText = ".none";
 same(rules[0].selectorText, "& .none");
 same(getComputedStyle(b).color, "rgb(255, 0, 0)");
 rules[1].style.setProperty("--x", "5");
 same(getComputedStyle(a).getPropertyValue("--x"), "5");
 same(getComputedStyle(a, "::before").getPropertyValue("--x"), "before");
 rules[2].media.mediaText = "not all";
 same(getComputedStyle(a).getPropertyValue("--y"), "");
 outer.insertRule("color: blue", 1);
 same(getComputedStyle(a).color, "rgb(0, 0, 255)");
 const gone = rules[1];
 outer.deleteRule(1);
 same(gone.parentRule, null);
 same(gone.parentStyleSheet, null);
 gone.style.color = "green";
 same(getComputedStyle(a).color, "rgb(255, 0, 0)");
 throws("HierarchyRequestError", () => outer.insertRule("@font-face {}"));
 throws("SyntaxError", () => outer.insertRule("unknown: 1px"));
 throws("SyntaxError", () => outer.parentStyleSheet.insertRule("color: red"));
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTranslucentComputedColours(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<div><p>x</p></div>`))
	err := runInline(t, []string{`
 const div = document.querySelector("div"), p = document.querySelector("p");
 function check(property, value, want, el = div) {
   el.style.setProperty(property, value);
   const got = getComputedStyle(el).getPropertyValue(property);
   if (got !== want) throw Error(property + ": " + value + " gave " + got + ", not " + want);
 }
 for (const property of ["color", "background-color", "border-top-color", "outline-color"]) {
   check(property, "hsl(120 30% 50% / 0.5)", "rgba(89, 166, 89, 0.5)");
   check(property, "rgba(2, 3, 4, 0.5)", "rgba(2, 3, 4, 0.5)");
   check(property, "#01020380", "rgba(1, 2, 3, 0.5)");
   check(property, "rgb(200 100 50 / 0.1)", "rgba(200, 100, 50, 0.1)");
   check(property, "rgb(1 2 3 / 0)", "rgba(1, 2, 3, 0)");
   check(property, "#0102037f", "rgba(1, 2, 3, 0.498)");
   check(property, "transparent", "rgba(0, 0, 0, 0)");
   check(property, "green", "rgb(0, 128, 0)");
 }
 check("color", "rgba(2, 3, 4, 0.5)", "rgba(2, 3, 4, 0.5)");
 if (getComputedStyle(p).color !== "rgba(2, 3, 4, 0.5)") throw Error("inherited " + getComputedStyle(p).color);
 check("background-color", "currentcolor", "rgba(2, 3, 4, 0.5)", p);
 check("border-top-color", "currentcolor", "rgba(2, 3, 4, 0.5)", p);
 p.style.background = "none, rgba(5, 6, 7, 0.2)";
 if (getComputedStyle(p).backgroundColor !== "rgba(5, 6, 7, 0.2)") throw Error("layered " + getComputedStyle(p).backgroundColor);
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestHighlightStyles(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>
div { color: lime; font-size: 10px }
::selection { background: navy }
.outer::selection { color: cyan; background: blue; text-shadow: green 1em 0; font-size: 90px; display: none; --x: outer }
.own::selection { color: currentcolor; background-color: currentcolor }
.none { color: red }
#mix::selection { color: color-mix(in srgb, currentcolor, black) }
::highlight(Foo) { color: teal }
a:visited { color: cyan }
a::selection { color: currentcolor }
a:visited::selection { background: red }
</style><div class="outer"><span></span></div><div class="own"></div><div id="mix"><p style="color: white"></p></div><a href="" style="color: lime"></a><b style="color: rgb(1 2 3 / 0.5)"></b>`))
	err := runInline(t, []string{`
 function same(got, want, name) { if (got !== want) throw Error(name + ": " + JSON.stringify(got) + " is not " + JSON.stringify(want)); }
 const style = (selector, pseudo = "::selection") => getComputedStyle(document.querySelector(selector), pseudo);
 same(style(".outer").color, "rgb(0, 255, 255)", "color");
 same(style(".outer").backgroundColor, "rgb(0, 0, 255)", "background");
 same(style(".outer").textShadow, "rgb(0, 128, 0) 10px 0px 0px", "shadow");
 same(style(".outer").fontSize, "10px", "font size does not apply");
 same(style(".outer").display !== "none", true, "display does not apply");
 same(style(".outer").getPropertyValue("--x"), "outer", "custom property");
 same(style("span").color, "rgb(0, 255, 255)", "inherited color");
 same(style("span").textShadow, "rgb(0, 128, 0) 10px 0px 0px", "inherited shadow");
 same(style("span").backgroundColor, "rgb(0, 0, 128)", "own background");
 same(style(".own").color, "rgb(0, 255, 0)", "currentcolor");
 same(style(".own").backgroundColor, "rgb(0, 255, 0)", "currentcolor background");
 same(style("p").color, "rgb(128, 128, 128)", "currentcolor follows the element that inherits it");
 same(style("b").color, "rgba(1, 2, 3, 0.5)", "no color set");
 same(style("a").color, "rgb(0, 255, 0)", "link");
 same(style("a").backgroundColor, "rgb(0, 0, 128)", "visited links are private");
 same(style("b", "::HIGHLIGHT( Foo )").color, "rgb(0, 128, 128)", "highlight");
 same(style("b", "::highlight(foo)").color, "rgba(1, 2, 3, 0.5)", "highlight names keep their case");
 for (const bad of ["::selection:", "::selection(", ":::selection", ":selection", "::highlight()", "::highlight(a b)", "::nothing"])
   same(style("b", bad).color, "", bad);
 same(style("b", "selection").color, "rgba(1, 2, 3, 0.5)", "no colon");
 document.querySelector(".outer").style.fontSize = "40px";
 same(style("span").textShadow, "rgb(0, 128, 0) 40px 0px 0px", "shadow after a change");
 let refused = false;
 try { document.querySelector("::selection:hover"); } catch { refused = true; }
 same(refused, true, "::selection:hover");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestStyleValues(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<p style="width: 5px">x</p>`))
	if err := runInline(t, []string{`
 const p = document.querySelector("p");
 function same(got, want) { if (got !== want) throw Error(JSON.stringify(got) + " is not " + JSON.stringify(want)); }
 p.style.width = "10"; same(p.style.width, "5px");
 p.style.width = "red"; same(p.style.width, "5px");
 p.style.setProperty("WIDTH", "0"); same(p.style.width, "0px");
 p.style.color = "#F00"; same(p.style.color, "rgb(255, 0, 0)");
 same(getComputedStyle(p).color, "rgb(255, 0, 0)");
 p.style.setProperty("--x", " A  b"); same(p.style.getPropertyValue("--x"), "A  b");
 p.style.margin = "var(--x)"; same(p.style.margin, "var(--x)");
 p.style.width = ""; same(p.style.width, "");
 same(CSS.supports("width", "10"), false);

 p.style.cssText = "margin: 1px 2px; color: red";
 same(p.style.marginTop, "1px"); same(p.style["margin-left"], "2px"); same(p.style.length, 5); same(p.style.item(0), "margin-top"); same(p.style[4], "color");
 p.style.marginLeft = "3px"; same(p.style.margin, "1px 2px 1px 3px"); same(p.getAttribute("style"), "margin: 1px 2px 1px 3px; color: red;");
 p.style.removeProperty("margin-top"); same(p.style.margin, ""); same(p.style.marginRight, "2px");
 p.style.margin = "red"; same(p.style.marginRight, "2px");
 p.style.margin = ""; same(p.style.cssText, "color: red;");
 p.style.setProperty("border", "1px solid red", "important"); same(p.style.getPropertyPriority("border-top-width"), "important"); same(p.style.borderTopColor, "red");
 p.style.cssText = "margin: var(--x)"; same(p.style.marginTop, ""); p.style.marginTop = "1px"; same(p.style.margin, "");
 p.setAttribute("style", "padding:4px"); same(p.style.paddingLeft, "4px"); same(p.getAttribute("style"), "padding:4px");

 const sheet = document.head.appendChild(document.createElement("style"));
 sheet.textContent = "p { margin: 1px }";
 const rule = sheet.sheet.cssRules[0];
 same(rule.style.marginTop, "1px"); rule.style.marginTop = "2px"; same(rule.style.margin, "2px 1px 1px"); same(rule.cssText, "p { margin: 2px 1px 1px; }");
`}, doc, protocol.Window{}); err != nil {
		t.Fatal(err)
	}
}

func TestComputedProperties(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>
#a { font-size: 20px; margin: 1em 5px; border: 2px solid red; box-shadow: 0.5em 1px red; background: linear-gradient(red, blue) }
#a { place-content: center space-between; float: left; overflow: auto visible; color: green; visibility: hidden }
#a { align-items: center; align-items: nonsense; justify-content: var(--no); gap: 1em; line-height: 2 }
#a { margin-block-end: 7px }
#a { grid-area: 1 / 2 / span 3 / auto; counter-reset: x }
#b { align-items: inherit; float: inherit; visibility: visible }
#c { container: box / inline-size; width: 100px }
#c p { align-self: end; padding: 1px 2px }
</style><div id="a"><div id="b"><i></i></div></div><div id="c"><p></p></div><a href="">x</a><ol></ol>`))
	err := runInline(t, []string{`
 function same(got, want, name) { if (got !== want) throw Error(name + ": " + JSON.stringify(got) + " is not " + JSON.stringify(want)); }
 const all = selector => getComputedStyle(document.querySelector(selector));
 const a = all("#a"), b = all("#b"), p = all("#c p");
 same(a.margin, "20px 5px 7px", "margin");
 same(a.marginBlock, "20px 7px", "logical margin");
 same(a.marginInlineStart, "5px", "logical side");
 same(a.borderBlockStartColor, "rgb(255, 0, 0)", "logical border");
 same(a.borderWidth, "2px", "border width");
 same(a.border, "2px solid rgb(255, 0, 0)", "border");
 same(a.boxShadow, "rgb(255, 0, 0) 10px 1px 0px 0px", "shadow");
 same(a.backgroundImage, "linear-gradient(rgb(255, 0, 0), rgb(0, 0, 255))", "gradient");
 same(a.alignContent, "center", "shorthand");
 same(a.alignItems, "center", "invalid value");
 same(a.justifyContent, "normal", "invalid when computed");
 same(a.cssFloat, "left", "float");
 same(a.overflow, "auto", "overflow");
 same(a.gridGap, "20px", "old name");
 same(a.lineHeight, "40px", "line height");
 same(a.gridArea, "1 / 2 / span 3", "grid area");
 same(a.counterReset, "x 0", "counter");
 same(b.alignItems, "center", "inherit");
 same(b.alignContent, "normal", "not inherited");
 same(b.cssFloat, "left", "inherited float");
 same(all("i").visibility, "visible", "nearest visibility");
 same(all("a").textDecorationLine, "underline", "browser style");
 const line = document.createElement("u"), ink = value => { line.style.cssText = value; return getComputedStyle(line); };
 document.body.append(line);
 same(ink("color:blue;text-decoration:underline").textDecoration, "underline", "its own colour is left out");
 same(ink("text-decoration:underline wavy red").textDecoration, "underline wavy rgb(255, 0, 0)", "coloured line");
 same(ink("color:blue").textDecorationColor + ink("").textDecorationStyle, "rgb(0, 0, 255)solid", "line in the text's colour");
 same(all("ol").listStyleType, "decimal", "browser list");
 same(p.alignSelf, "end", "inside a container");
 same(p.padding, "1px 2px", "padding inside a container");
 same(all("#c").containerName + all("#c").containerType, "boxinline-size", "container");
 same(p.minWidth, "0px", "automatic minimum");
 const flexParent = document.createElement("div");
 flexParent.style.display = "flex";
 flexParent.innerHTML = '<div style="position:absolute"></div><div style="display:contents"><i></i></div>';
 document.body.append(flexParent);
 same(getComputedStyle(flexParent.firstChild).minWidth, "0px", "out of flow");
 same(getComputedStyle(flexParent.lastChild).minHeight, "0px", "no principal box");
 same(getComputedStyle(flexParent.querySelector("i")).minWidth, "auto", "item through contents");
 same(p.cursor + p.pointerEvents + p.userSelect, "autoautoauto", "interaction");
 const names = [...a];
 same(names.length, a.length, "length");
 same(names[0] + a[0] + a.item(0), names[0].repeat(3), "index");
 same(names.includes("margin-top") && names.includes("inline-size") && !names.includes("margin"), true, "names");
 same(names.every(name => name in a), true, "every name is a member: " + names.filter(name => !(name in a)));
 same(names.filter(name => !a.getPropertyValue(name)).join(), "", "every name has a value");
 same(getComputedStyle(document.createElement("p")).length, 0, "detached");
 same(getComputedStyle(document.body, "::nothing").length, 0, "bad pseudo-element");
 let error;
 try { a.color = "red"; } catch (e) { error = e.name; }
 same(error, "NoModificationAllowedError", "read only");
 document.querySelector("#a").style.alignItems = "normal";
 same(a.alignItems + b.alignItems, "normalnormal", "after a change");
`}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

// A page's own promises can take the place of the built-in ones, and settle by
// queueing microtasks.
func TestMicrotaskWithReplacedPromise(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<!doctype html><p>"))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := RunScripts(ctx, protocol.Inline([]string{`
 const p = document.querySelector("p");
 let made = 0;
 function Mine(run) { made++; run(() => queueMicrotask(() => {}), () => {}); }
 Mine[Symbol.species] = Mine;
 Promise.prototype.constructor = Mine;
 queueMicrotask(() => { p.textContent = "ran " + made; });`}), doc, protocol.Window{}, func(err error) { t.Error(err) })
	if err != nil {
		t.Fatal(err)
	}
	if got := selector.QueryAll(doc, "p")[0].FirstChild; got == nil || got.Data != "ran 0" {
		t.Error(got)
	}
}
