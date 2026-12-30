package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

func TestTraversal(t *testing.T) {
	for name, script := range map[string]string{
		"walker": `
 const w=document.createTreeWalker(m,F.SHOW_ELEMENT,filter);
 if(!(w instanceof TreeWalker)||w.currentNode!==m||w.root!==m)throw Error("root");
 if(w.firstChild()!==a||w.nextSibling()!==b||w.previousSibling()!==a||w.parentNode()!==m)throw Error("skip");
 if(w.lastChild()!==d||w.previousNode()!==b||w.nextNode()!==d||w.nextNode()!==null)throw Error("reject");
 w.currentNode=m;
 if(w.nextNode()!==a||w.nextNode()!==b||w.previousNode()!==a||w.previousNode()!==m||w.previousNode())throw Error("backward");
 `,
		"iterator": `
 const it=document.createNodeIterator(m,F.SHOW_ELEMENT,{acceptNode:filter});
 if(!(it instanceof NodeIterator)||it.referenceNode!==m||!it.pointerBeforeReferenceNode)throw Error("initial");
 if(it.nextNode()!==m||it.nextNode()!==a||it.nextNode()!==b||it.nextNode()!==c)throw Error("reject still descends");
 if(it.previousNode()!==c||it.previousNode()!==b||it.nextNode()!==b||it.pointerBeforeReferenceNode)throw Error("direction");
 `,
		"edits": `
 const it=document.createNodeIterator(m,F.SHOW_ELEMENT,filter);
 it.nextNode();it.nextNode();it.nextNode();
 b.parentNode.remove();
 if(it.referenceNode!==a.firstChild||it.nextNode()!==c)throw Error("removed ancestor");
 it.previousNode();c.remove();
 if(it.referenceNode!==d||!it.pointerBeforeReferenceNode||it.nextNode()!==d)throw Error("before");
 m.textContent="changed";
 if(it.referenceNode!==m||it.nextNode())throw Error("replace");
 `,
		"positions": `
 if(!(a instanceof Node)||a.nodeType!==Node.ELEMENT_NODE||m.compareDocumentPosition(a)!==20||a.compareDocumentPosition(m)!==10||a.compareDocumentPosition(a)!==0)throw Error("parent");
 if(c.compareDocumentPosition(b)!==2||b.compareDocumentPosition(c)!==4)throw Error("cousins");
 a.remove();
 if(!(a.compareDocumentPosition(b)&Node.DOCUMENT_POSITION_DISCONNECTED))throw Error("detached");
 `,
		"mask": `
 const f=new DocumentFragment();f.append("start",a,document.createComment("hi"));
 const it=document.createNodeIterator(f,F.SHOW_TEXT|F.SHOW_COMMENT);
 if(it.nextNode().nodeValue!=="start"||it.nextNode().nodeValue!=="x"||it.nextNode().nodeType!==8||it.nextNode())throw Error("mask");
 const w=document.createTreeWalker(f,F.SHOW_TEXT);
 if(w.firstChild().nodeValue!=="start"||w.nextSibling().nodeValue!=="x"||w.nextSibling())throw Error("skip without filter");
 `,
	} {
		t.Run(name, func(t *testing.T) {
			doc, _ := html.Parse(strings.NewReader(`<main><b id=a>x</b><section><i id=b></i></section><aside><i id=c></i></aside><b id=d></b></main>`))
			err := runInline(t, []string{`
 const m=document.querySelector("main"),[a,b,c,d]=document.querySelectorAll("[id]"),F=NodeFilter;
 const filter=n=>n.localName==="aside"?F.FILTER_REJECT:n.localName==="section"?F.FILTER_SKIP:F.FILTER_ACCEPT;
 `, script}, doc, protocol.Window{})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
