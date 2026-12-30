package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

func TestFragments(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<template><b id="item">Hi</b></template><main>end</main>`))
	err := runInline(t, []string{`
 const main=document.querySelector("main"), t=document.querySelector("template");
 const f=document.createDocumentFragment(), list=f.childNodes;
 if(!(f instanceof DocumentFragment)||f.nodeType!==11||f.nodeName!=="#document-fragment")throw Error("fragment");
 if(t.firstChild||document.getElementById("item")||!t.content.getElementById("item")||t.content.isConnected)throw Error("inert");
 const copy=document.importNode(t.content,true), item=copy.firstChild;
 f.append("start",copy,document.createComment("ok"));
 if(copy.firstChild||item.parentElement||item.parentNode!==f||f.querySelector("b")!==item||list.length!==3)throw Error("move");
 if(main.insertBefore(f,main.firstChild)!==f||list.length||item.parentNode!==main||main.textContent!=="startHiend")throw Error("insert");
 const nested=document.createElement("template");
 nested.innerHTML="<template><i>inner</i></template>";
 const clone=nested.cloneNode(true);
 if (![t,nested,clone].every(el => el instanceof HTMLTemplateElement && el.content instanceof DocumentFragment))
    throw Error("template interface");
 if(clone.content.firstChild.content.firstChild.textContent!=="inner"||!clone.innerHTML.includes("<i>inner</i>"))throw Error("nested");
 const other=new DocumentFragment();
 other.textContent="new";
 if(other.firstChild.nodeValue!=="new")throw Error("text");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
	if len(selector.QueryAll(doc, "template > b, main > b")) != 2 {
		t.Fatal("snapshot lost template or inserted content")
	}
}

func TestFragmentCycles(t *testing.T) {
	for _, script := range []string{"const f=new DocumentFragment();f.append(f)", "const t=document.createElement('template');t.content.append(t)"} {
		if err := runInline(t, []string{script}, nil, protocol.Window{}); err == nil {
			t.Error("accepted cycle", script)
		}
	}
}

func TestDetachedTemplateDocument(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<main></main>"))
	err := runInline(t, []string{`
 const other=document.implementation.createHTMLDocument("<title>");
 other.body.innerHTML="<template><template><i>first</i></template></template>";
 const template=other.querySelector("template"), nested=template.content.firstChild;
 const copy=document.importNode(template.content,true);
 nested.innerHTML="<b>second</b>";
 if(other.ownerDocument!==null||template.ownerDocument!==other||copy.ownerDocument!==document)throw Error("owner");
 if(!nested.content.hasChildNodes()||copy.firstChild.content.textContent!=="first")throw Error("shared nested clone");
 if(other.head.innerHTML!=="<title>&lt;title&gt;</title>"||document.querySelector("template"))throw Error("isolation");
 nested.innerHTML="";
 if(nested.content.hasChildNodes())throw Error("clear");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestFormElements(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<form><input name="q"><button>Go</button></form>`))
	err := runInline(t, []string{`
 const form = document.querySelector("form"), fields = form.elements;
 if (!(form instanceof HTMLFormElement) || form.length !== 2 || fields.namedItem("q") !== fields[0])
    throw Error("form elements");
 fields[0].remove();
 if (form.elements !== fields || fields.length !== 1 || fields.namedItem("q")) throw Error("stale controls");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}
