package engine

import (
	"fmt"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/script/protocol"
	"github.com/hajimehoshi/ekuma"
	"golang.org/x/net/html"
)

func TestLiveCollectionFiltering(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<main class="a b"><i class="a a"></i><p class="b a"></p><svg><linearGradient/></svg></main>`))
	err := runInline(t, []string{`
 const main = document.querySelector("main"), first = main.firstElementChild;
 const both = main.getElementsByClassName("b\ta a"), all = main.getElementsByTagName("*");
 if (both.length !== 1 || both[0] !== main.querySelector("p") || all.length !== 4) throw Error("filter");
 if (main.getElementsByClassName(" ").length || main.getElementsByTagName("P")[0] !== both[0]) throw Error("HTML");
 if (main.getElementsByTagName("linearGradient").length !== 1 || main.getElementsByTagName("lineargradient").length) throw Error("SVG");
 first.className = "a\fb";
 if (both.length !== 2 || both[0] !== first) throw Error("attribute edit");
 first.remove();
 if (both.length !== 1 || all.length !== 3 || main.contains(first) || main.contains(null)) throw Error("removal");
 const host = document.createElement("div"); main.append(host);
 const shadow = host.attachShadow({mode:"open"});
 shadow.append(first);
 if (main.contains(first) || !shadow.contains(first) || first.getRootNode() !== shadow ||
     first.getRootNode({composed:true}) !== document) throw Error("shadow");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRootClientSizeWithoutLayout(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<body>test"))
	d := newDOM(doc, protocol.Window{Width: 390, Height: 844})
	for key, want := range map[string]int{"clientWidth": 390, "clientHeight": 844, "clientLeft": 0, "clientTop": 0} {
		got, err := d.measure(doc.FirstChild, key)
		if err != nil || got != want || d.boxes != nil || d.styles != nil {
			t.Fatalf("%s = %v, %v", key, got, err)
		}
	}
}

func TestNestedSheetNamespaceRefresh(t *testing.T) {
	err := runInline(t, []string{`
 const sheet = new CSSStyleSheet();
 sheet.replaceSync('@namespace svg url("http://www.w3.org/2000/svg"); @media screen { svg|rect {} }');
 if (sheet.cssRules[1].cssRules.length !== 1) throw Error("namespace");
 sheet.replaceSync('@media screen { svg|rect {} }');
 if (sheet.cssRules[0].cssRules.length !== 0) throw Error("stale namespace");
 `}, nil, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLookupAfterEdits(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<main><p id="same"></p><i id="same"></i></main>`))
	err := runInline(t, []string{`
 const main = document.querySelector("main"), p = main.firstElementChild, i = main.lastElementChild;
 if (document.getElementById("same") !== p || p.className !== "") throw Error("first ID");
 main.insertBefore(i,p);
 if (document.getElementById("same") !== i) throw Error("reordered");
 i.setAttribute("ID","other");
 if (document.getElementById("same") !== p || document.getElementById("other") !== i) throw Error("renamed");
 p.className="one";
 if (p.getAttribute("class") !== "one") throw Error("assigned");
 p.setAttributeNS(null,"class","two");
 if (p.className !== "two") throw Error("updated");
 p.removeAttribute("CLASS");
 if (p.getAttribute("class") !== null) throw Error("removed");
 document.createDocumentFragment().append(p);
 if (document.getElementById("same") !== null) throw Error("detached");
 main.innerHTML='<b id="same"></b>';
 if (document.getElementById("other") || document.getElementById("same") !== main.firstElementChild) throw Error("replaced");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestHiddenMeasurementDoesNotCacheEmptyLayout(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<div style="display:none"><div style="width:42px"></div></div><div style="width:50px"></div>`))
	d := newDOM(doc, protocol.Window{Width: 390, Height: 844})
	first := doc.FirstChild.LastChild.FirstChild
	for _, hidden := range []*html.Node{first, first.FirstChild} {
		if got, err := d.measure(hidden, "offsetWidth"); err != nil || got != 0 || d.boxes != nil {
			t.Fatal(got, err)
		}
		if d.styles != nil {
			t.Fatal("styled the whole page to measure something hidden")
		}
	}
	if got, err := d.measure(first.NextSibling, "offsetWidth"); err != nil || got != 50 {
		t.Fatal(got, err)
	}
}

func TestShadowAttributeInvalidation(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>.active{display:block;height:70px}</style><x-card clickable><template shadowrootmode="open"><slot></slot></template></x-card>`))
	d := newDOM(doc, protocol.Window{Width: 390, Height: 844})
	host := doc.LastChild.LastChild.FirstChild
	var vm ekuma.VM
	ctx := t.Context()
	if err := vm.Global().Set(ctx, "dom", vm.FuncOf("dom", d.call)); err != nil {
		t.Fatal(err)
	}
	if err := vm.Global().Set(ctx, "card", d.id(host)); err != nil {
		t.Fatal(err)
	}
	edit := func(src string) {
		t.Helper()
		if err := evaluate(ctx, &vm, "edit.js", src); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.layout(nil); err != nil {
		t.Fatal(err)
	}
	shown := d.copies[host]
	edit(`dom("removeAttr",card,"missing","")`)
	if d.boxes == nil {
		t.Fatal("absent attribute invalidated geometry")
	}
	edit(`dom("removeAttr",card,"clickable","")`)
	if shown == nil || d.copies[host] != shown || d.cascade == nil || d.styles != nil || d.boxes != nil {
		t.Fatal("expected rematching in the existing composed tree")
	}
	edit(`dom("set",card,"class","unused")`)
	if d.cascade == nil {
		t.Fatal("a class that no rule has dropped the selector index")
	}
	edit(`dom("set",card,"class","active")`)
	if d.cascade != nil {
		t.Fatal("class change retained selector index")
	}
	if got, err := d.measure(host, "offsetHeight"); err != nil || got != 70 {
		t.Fatal(got, err)
	}
	edit(`dom("set",card,"slot","title")`)
	if d.tree != nil {
		t.Fatal("slot change retained composed tree")
	}
}

func TestCustomElementDefinitionInvalidation(t *testing.T) {
	for _, css := range []string{"", "x-box:defined {width:20px}", "main:has(x-box:not(:defined)) {width:40px}"} {
		doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>` + css + `</style><main><x-box></x-box></main>`))
		d := newDOM(doc, protocol.Window{Width: 390, Height: 844})
		box := doc.LastChild.LastChild.FirstChild.FirstChild
		if err := d.layout(box); err != nil {
			t.Fatal(err)
		}
		var vm ekuma.VM
		call := vm.FuncOf("dom", d.call)
		if _, err := call.Invoke(t.Context(), "flag", d.id(box), "defined", "1"); err != nil {
			t.Fatal(err)
		}
		if (d.styles == nil) != (css != "") || (d.boxes == nil) != (css != "") {
			t.Errorf("wrong invalidation for %q", css)
		}
	}
}

func TestRememberingCheckedStateKeepsLayout(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>:default {width:50px}</style><input type=checkbox checked>`))
	d := newDOM(doc, protocol.Window{Width: 390, Height: 844})
	input := doc.LastChild.LastChild.FirstChild
	if err := d.layout(input); err != nil {
		t.Fatal(err)
	}
	var vm ekuma.VM
	call := vm.FuncOf("dom", d.call)
	for _, flag := range []string{"default-checked", "dirty-checked"} {
		if _, err := call.Invoke(t.Context(), "flag", d.id(input), flag, "1"); err != nil || d.boxes == nil {
			t.Fatal(flag, err)
		}
	}
	if _, err := call.Invoke(t.Context(), "flag", d.id(input), "default-checked", ""); err != nil || d.styles != nil {
		t.Fatal("changed default retained styles", err)
	}
}

func TestUnchangedInputAttributesKeepLayout(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<input type="text" value="same">`))
	d := newDOM(doc, protocol.Window{Width: 390, Height: 844})
	input := doc.LastChild.LastChild.FirstChild
	if err := d.layout(input); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	var vm ekuma.VM
	set := vm.FuncOf("dom", d.call)
	if _, err := set.Invoke(ctx, "set", d.id(input), "type", "text"); err != nil || d.boxes == nil || d.styles == nil {
		t.Fatal("identical type discarded layout", err)
	}
	if _, err := set.Invoke(ctx, "set", d.id(input), "value", "same"); err != nil || d.boxes == nil || d.styles == nil {
		t.Fatal("identical value discarded layout", err)
	}
	if _, err := set.Invoke(ctx, "set", d.id(input), "value", "different"); err != nil || d.boxes != nil {
		t.Fatal("changed value retained layout", err)
	}
	if err := d.layout(input); err != nil {
		t.Fatal(err)
	}
	if _, err := set.Invoke(ctx, "set", d.id(input), "type", "hidden"); err != nil || d.boxes != nil {
		t.Fatal("changed type retained layout", err)
	}
}

func TestContainerMeasurementAfterResize(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>
 main {container-type:inline-size;width:200px}
 div {width:50cqw;height:20px}
 @container (min-width: 300px) {div {height:40px}}
 </style><main><div></div></main>`))
	err := runInline(t, []string{`
 const box=document.querySelector("div");
 const main=document.querySelector("main");
 for (const width of [200,400,240]) {
   main.style.width=width+"px";
   if (box.offsetWidth!==width/2 || box.offsetHeight!==(width>=300?40:20))
     throw Error("container "+width+": "+box.offsetWidth+"x"+box.offsetHeight);
 }
 `}, doc, protocol.Window{Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestInsertionRestyle(t *testing.T) {
	for _, tc := range []struct {
		name, body, css string
		before, after   int
	}{
		{"siblings", "<div><span></span></div>", "span:last-child{width:30px} span:first-child:not(:last-child){width:40px}", 30, 40},
		{"ancestor", "<main><div></div></main><p></p>", "main:is(:has(.added)) + p{width:40px}", 10, 40},
		{"empty", "<div></div><p></p>", "div:empty + p{width:30px}", 30, 10},
		{"nested", "<div></div><p></p>", "div:not(:empty) + p{width:40px}", 10, 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>span,p{display:block;width:10px}.added{width:50px}` + tc.css + `</style>` + tc.body))
			err := runInline(t, []string{fmt.Sprintf(`
 const parentNode = document.querySelector("div"), target = document.querySelector("p,span");
 if(target.offsetWidth!==%d) throw Error("initial "+target.offsetWidth);
 const frag = document.createDocumentFragment(), newNode = document.createElement("span");
 newNode.className = "added";
 frag.appendChild(newNode);
 parentNode.appendChild(frag);
 parentNode.appendChild(document.createElement("i"));
 if(target.offsetWidth!==%d || newNode.offsetWidth!==50) throw Error("insert "+target.offsetWidth+" "+newNode.offsetWidth);
 const rules = document.createElement("style");
 rules.textContent = ".added {width:60px}";
 parentNode.appendChild(rules);
 if(newNode.offsetWidth!==60) throw Error("stylesheet");
 `, tc.before, tc.after)}, doc, protocol.Window{Width: 390, Height: 844})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Typing effects replace a label or edit its text node on each frame.
func TestTextEditsKeepStyles(t *testing.T) {
	for _, child := range []bool{false, true} {
		doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>span:empty {display:none}</style><main><span>A</span></main>`))
		d := newDOM(doc, protocol.Window{Width: 600, Height: 400})
		span := doc.LastChild.LastChild.FirstChild.FirstChild
		target := span
		if child {
			target = span.FirstChild
		}
		if err := d.layout(span); err != nil {
			t.Fatal(err)
		}
		cascade, width := d.cascade, d.boxes[span].Bounds.Dx()
		var vm ekuma.VM
		call := vm.FuncOf("dom", d.call)
		for _, text := range []string{"A label", "A longer label", ""} {
			if _, err := call.Invoke(t.Context(), "setText", d.id(target), text, ""); err != nil {
				t.Fatal(err)
			}
			if text != "" && (d.cascade != cascade || d.styles == nil || d.boxes != nil) {
				t.Fatal("expected new geometry with the same styles", child)
			}
			if err := d.layout(span); err != nil {
				t.Fatal(err)
			}
			next := d.boxes[span].Bounds.Dx()
			if text == "" && next != 0 || text != "" && next <= width {
				t.Fatal(text, width, next)
			}
			width = next
		}
	}
}

func TestTextEditsThatAffectStyle(t *testing.T) {
	for _, page := range []string{
		`<style>main::first-letter{color:red}</style><main><span>old</span></main>`,
		`<main dir=auto><span>old</span></main>`,
		`<main><span><b>old</b></span></main>`,
		`<main><style>span{color:red}</style></main>`,
	} {
		doc, _ := html.Parse(strings.NewReader(page))
		d := newDOM(doc, protocol.Window{Width: 600, Height: 400})
		target := doc.LastChild.LastChild.FirstChild.FirstChild
		if err := d.layout(target); err != nil {
			t.Fatal(err)
		}
		var vm ekuma.VM
		if _, err := vm.FuncOf("dom", d.call).Invoke(t.Context(), "setText", d.id(target), "חדש", ""); err != nil || d.styles != nil {
			t.Fatal("retained text-dependent styles", page, err)
		}
	}
}

func TestHasAttributeRestyle(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>b { display:block; width:10px } .card:has(.error) b {width:30px} .card:has([data-open]) b {width:50px}</style><s class=error></s><article class=card><b></b><span></span></article>`))
	d := newDOM(doc, protocol.Window{Width: 600, Height: 400})
	card := doc.LastChild.LastChild.LastChild
	b, n := card.FirstChild, card.LastChild
	if err := d.layout(b); err != nil {
		t.Fatal(err)
	}
	var vm ekuma.VM
	call := vm.FuncOf("dom", d.call)
	for _, step := range []struct {
		op, name, value string
		width           int
	}{
		{"set", "class", "error", 30}, {"set", "data-open", "", 50}, {"removeAttr", "data-open", "", 30}, {"removeAttr", "class", "", 10},
	} {
		if _, err := call.Invoke(t.Context(), step.op, d.id(n), step.name, step.value); err != nil {
			t.Fatal(err)
		}
		if d.styles == nil || len(d.restyled) != 1 || d.restyled[0] != card {
			t.Fatalf("%v did not retain the card as restyle root", step)
		}
		if err := d.layout(b); err != nil {
			t.Fatal(err)
		}
		if got := d.boxes[b].Bounds.Dx(); got != step.width {
			t.Fatalf("%v got width %d", step, got)
		}
	}
}

func TestBatchedHasEdits(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>article {width:10px} .card:has(.error) {width:30px}</style><s class="card error"></s><article><span></span></article>`))
	d := newDOM(doc, protocol.Window{Width: 600, Height: 400})
	card := doc.LastChild.LastChild.LastChild
	if err := d.layout(card); err != nil {
		t.Fatal(err)
	}
	var vm ekuma.VM
	call := vm.FuncOf("dom", d.call)
	for _, n := range []*html.Node{card, card.FirstChild} {
		value := "card"
		if n != card {
			value = "error"
		}
		if _, err := call.Invoke(t.Context(), "set", d.id(n), "class", value); err != nil {
			t.Fatal(err)
		}
	}
	if d.styles == nil || len(d.restyled) != 1 || d.restyled[0] != card {
		t.Fatal("did not coalesce the two edits on the new anchor")
	}
	if err := d.layout(card); err != nil {
		t.Fatal(err)
	}
	if got := d.boxes[card].Bounds.Dx(); got != 30 {
		t.Fatalf("got width %d", got)
	}
}

func TestHasTreeEdits(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>article{width:30px}article:has(.flag){width:50px}.flag::before{content:"!"}</style><article><div></div></article><article><div></div></article>`))
	d := newDOM(doc, protocol.Window{Width: 600, Height: 400})
	left, right := doc.LastChild.LastChild.FirstChild, doc.LastChild.LastChild.LastChild
	frag, _ := html.Parse(strings.NewReader("<span><b class=flag></b></span>"))
	child := frag.LastChild.LastChild.FirstChild
	child.Parent.RemoveChild(child)
	if err := d.layout(left); err != nil {
		t.Fatal(err)
	}
	var vm ekuma.VM
	call := vm.FuncOf("dom", d.call)
	var generated *html.Node
	for i, parent := range []*html.Node{left.FirstChild, right.FirstChild, nil} {
		op, id, arg := "remove", d.id(child), 0
		if parent != nil {
			op, id, arg = "insert", d.id(parent), d.id(child)
		}
		if _, err := call.Invoke(t.Context(), op, id, arg, 0); err != nil {
			t.Fatal(err)
		}
		if !d.treeEdited || d.styles == nil {
			t.Fatalf("step %d lost incremental styles", i)
		}
		if err := d.layout(left); err != nil {
			t.Fatal(err)
		}
		for j, card := range []*html.Node{left, right} {
			want := 30
			if i == j {
				want = 50
			}
			if got := d.boxes[card].Bounds.Dx(); got != want {
				t.Fatalf("step %d card %d width %d want %d", i, j, got, want)
			}
		}
		if parent != nil {
			generated = d.styles[child.FirstChild].Before
			if generated == nil {
				t.Fatal("no generated content")
			}
		} else {
			for _, n := range []*html.Node{child, child.FirstChild, generated} {
				if _, ok := d.styles[n]; ok {
					t.Fatal("retained detached style", n.Data)
				}
			}
		}
	}
}

func TestSiblingRestyle(t *testing.T) {
	for _, tc := range []struct{ sel, name, value string }{
		{"input:checked + b", "checked", ""},
		{".on ~ b", "class", "on"},
		{"b:has(+ .on)", "class", "on"},
		{"b:has(~ [data-on])", "data-on", ""},
		{"div:has(.on) + b", "class", "on"},
	} {
		t.Run(tc.sel, func(t *testing.T) {
			doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>b{display:block;width:10px}` + tc.sel + `{width:30px}</style><s class=on></s><section><div><b></b><input type=checkbox><b></b></div><b></b></section>`))
			d := newDOM(doc, protocol.Window{Width: 600, Height: 400})
			section := doc.LastChild.LastChild.LastChild
			parent := section.FirstChild
			n, target := parent.FirstChild.NextSibling, parent.LastChild
			if strings.HasPrefix(tc.sel, "b:") {
				target = parent.FirstChild
			}
			if strings.HasPrefix(tc.sel, "div:") {
				parent, target = section, section.LastChild
			}
			if err := d.layout(target); err != nil {
				t.Fatal(err)
			}
			var vm ekuma.VM
			call := vm.FuncOf("dom", d.call)
			for _, op := range []string{"set", "removeAttr"} {
				if _, err := call.Invoke(t.Context(), op, d.id(n), tc.name, tc.value); err != nil {
					t.Fatal(err)
				}
				if d.styles == nil || len(d.restyled) != 1 || d.restyled[0] != parent {
					t.Fatalf("%s did not select common parent", op)
				}
				if err := d.layout(target); err != nil {
					t.Fatal(err)
				}
				want := 30
				if op == "removeAttr" {
					want = 10
				}
				if got := d.boxes[target].Bounds.Dx(); got != want {
					t.Fatalf("%s got %d want %d", op, got, want)
				}
			}
		})
	}
}

func TestLastHasMatchInBatch(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>article{width:10px}article:has(.error){width:20px}</style><article><i class=error></i><i class=error></i></article>`))
	d := newDOM(doc, protocol.Window{Width: 600, Height: 400})
	card := doc.LastChild.LastChild.LastChild
	if err := d.layout(card); err != nil {
		t.Fatal(err)
	}
	var vm ekuma.VM
	call := vm.FuncOf("dom", d.call)
	for _, n := range []*html.Node{card.FirstChild, card.LastChild} {
		if _, err := call.Invoke(t.Context(), "removeAttr", d.id(n), "class", ""); err != nil {
			t.Fatal(err)
		}
		want := n
		if n == card.LastChild {
			want = card
		}
		if len(d.restyled) == 0 || d.restyled[len(d.restyled)-1] != want {
			t.Fatal("wrong scope after removing match", n == card.LastChild)
		}
	}
	if err := d.layout(card); err != nil {
		t.Fatal(err)
	}
	if got := d.boxes[card].Bounds.Dx(); got != 10 {
		t.Fatalf("last match still applied, width %d", got)
	}
}
