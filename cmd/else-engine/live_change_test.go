package main

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// scripted returns a page as it is while its scripts are running.
func scripted(t *testing.T, source string) (*engine, request) {
	t.Helper()
	e, r, _ := moving(t, source)
	r.DisableDomainBlocking = true
	e.prepared.Scripted, e.prepared.Page.Scripted = true, true
	e.prepared.Draw = func(*html.Node) bool { return false }
	e.list, e.shown = nil, r
	if err := e.prepareLayout(r); err != nil {
		t.Fatal(err)
	}
	root := e.prepared.Page.DOM
	e.live = follow(protocol.Snapshot(root), root)
	return e, r
}

// turned is what the renderer gets when scripts have made one page of another.
func turned(t *testing.T, was protocol.Tree, root *html.Node, edit func(find func(id string) *html.Node)) (protocol.Tree, []int) {
	t.Helper()
	copied, err := was.Document()
	if err != nil {
		t.Fatal(err)
	}
	base := was.Baseline(copied)
	edit(func(id string) *html.Node {
		for n := range copied.Descendants() {
			if v, _ := state.Attr(n, "id"); v == id {
				return n
			}
		}
		t.Fatal("no element", id)
		return nil
	})
	raw, err := json.Marshal([]any{protocol.Turn{Over: -1}, base.Changes(copied)})
	if err != nil {
		t.Fatal(err)
	}
	_, tree, from, err := protocol.ExpandTurn(raw, was)
	if err != nil || tree == nil {
		t.Fatal("no change", err)
	}
	return tree, from
}

func element(t *testing.T, source string) *html.Node {
	t.Helper()
	nodes, err := html.ParseFragment(strings.NewReader(source), &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil || len(nodes) != 1 {
		t.Fatal("not one element:", source, err)
	}
	return nodes[0]
}

// TestScriptsChangePage checks that what scripts add, take out or write is shown
// as in a new page, without one being made where the rest stays as it is.
func TestScriptsChangePage(t *testing.T) {
	const head = `<style>li{height:20px;list-style:none}li:hover{background:#eee}#n{color:red}header{position:sticky;top:0;background:#fff}</style>`
	const page = head + `<header>Shop</header><p><b id=n>3</b> things</p><ul id=list><li id=a>one <button>x</button></li><li id=b>two</li><li id=c>three</li></ul><footer id=foot>end</footer>`
	type finder = func(string) *html.Node
	write := func(n *html.Node, text string) { n.FirstChild.Data = text }
	give := func(n *html.Node, name, value string) {
		n.Attr = slices.DeleteFunc(slices.Clone(n.Attr), func(a html.Attribute) bool { return a.Key == name })
		n.Attr = append(n.Attr, html.Attribute{Key: name, Val: value})
	}
	remove := func(n *html.Node) { n.Parent.RemoveChild(n) }
	for _, tt := range []struct {
		name, css string
		edit      func(finder)
		kept      bool
	}{
		{"added", "", func(find finder) { find("list").AppendChild(element(t, `<li>four <b>new</b></li>`)) }, true},
		{"added first", "", func(find finder) { find("list").InsertBefore(element(t, `<li>zero</li>`), find("a")) }, true},
		{"removed", "", func(find finder) { remove(find("b")) }, true},
		{"written", "", func(find finder) { write(find("n"), "2") }, true},
		{"both", "", func(find finder) {
			remove(find("a"))
			write(find("n"), "3")
			find("list").AppendChild(element(t, `<li>four</li>`))
			write(find("n"), "4")
		}, true},
		{"moved", "", func(find finder) {
			b := find("b")
			remove(b)
			find("list").AppendChild(b)
		}, true},
		{"emptied", "", func(find finder) {
			for _, id := range []string{"a", "b", "c"} {
				remove(find(id))
			}
		}, true},
		{"checkbox", "", func(find finder) { find("list").AppendChild(element(t, `<li><input type=checkbox> four</li>`)) }, true},
		{"focus lost", "", func(find finder) {
			for n := find("a"); n.Type == html.ElementNode; n = n.Parent {
				n.Attr = withoutFocus(n.Attr)
			}
			remove(find("a"))
		}, true},
		{"new class", ".new{color:blue}", func(find finder) { find("list").AppendChild(element(t, `<li class=new>four</li>`)) }, true},
		{"last child", "li:last-child{color:blue}", func(find finder) { remove(find("c")) }, false},
		{"follows", "li+li{color:blue}", func(find finder) { remove(find("a")) }, false},
		{"has", "ul:has(#b){color:blue}", func(find finder) { remove(find("b")) }, false},
		{"picture", "", func(find finder) { find("list").AppendChild(element(t, `<li><img src=a.png></li>`)) }, false},
		{"style sheet", "", func(find finder) { find("foot").AppendChild(element(t, `<style>li{color:blue}</style>`)) }, false},
		{"class", "", func(find finder) { give(find("list"), "class", "x") }, true},
		{"class of a rule", ".on{background:blue;height:50px}", func(find finder) { give(find("b"), "class", "on") }, true},
		{"class of a button", ".on{width:90px;background:blue}", func(find finder) { give(find("a").LastChild, "class", "on") }, true},
		{"hidden", ".off{display:none}", func(find finder) { give(find("b"), "class", "off") }, true},
		{"style", "", func(find finder) { give(find("b"), "style", "height:44px;color:blue") }, true},
		{"state", "li[aria-selected=true]{color:blue}", func(find finder) { give(find("b"), "aria-selected", "true") }, true},
		{"class of the page", ".on #list{color:blue}.on footer{padding:9px}", func(find finder) { give(find("list").Parent, "class", "on") }, true},
		{"class and has", "ul:has(.on){color:blue}", func(find finder) { give(find("b"), "class", "on") }, true},
		{"class and more", ".on{height:50px}", func(find finder) {
			give(find("b"), "class", "on")
			write(find("n"), "4")
			find("list").AppendChild(element(t, `<li class=on>four</li>`))
			remove(find("a"))
		}, true},
		{"class with a picture", ".on{background:url(a.png)}", func(find finder) { give(find("b"), "class", "on") }, false},
		{"id", "", func(find finder) { give(find("b"), "id", "z") }, false},
		{"reparented", "", func(find finder) {
			b := find("b")
			remove(b)
			find("foot").AppendChild(b)
		}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e, r := scripted(t, "<style>"+tt.css+"</style>"+page)
			if tt.name == "focus lost" {
				for i, n := range e.live.nodes {
					if n.Type == html.ElementNode && slices.Contains([]string{"html", "body", "ul"}, n.Data) {
						mark := html.Attribute{Key: state.FocusWithinMark}
						n.Attr = append(n.Attr, mark)
						e.live.tree[i].Attr = append(slices.Clip(e.live.tree[i].Attr), mark)
					}
				}
			}
			was, id := e.prepared, e.layoutID
			tree, from := turned(t, e.live.tree, e.prepared.Page.DOM, tt.edit)
			ok, err := e.change(r, tree, from)
			if err != nil || ok != tt.kept {
				t.Fatalf("changed in place is %v, want %v: %v", ok, tt.kept, err)
			}
			if !ok {
				return
			}
			if e.prepared != was || (e.layoutID == id) != (tt.name == "class") {
				t.Error("the page was replaced, or has a new frame if and only if it looks the same")
			}
			if !reflect.DeepEqual(e.live.tree, tree) || len(e.live.nodes) != len(tree) || len(e.live.places) != len(tree) {
				t.Error("the scripts' tree isn't kept")
			}
			for i, n := range e.live.nodes {
				if n.Data != tree[i].Data || e.live.places[n] != i {
					t.Fatalf("node %d is %q, want %q", i, n.Data, tree[i].Data)
				}
			}
			root, err := tree.Document()
			if err != nil {
				t.Fatal(err)
			}
			var source strings.Builder
			if err := html.Render(&source, root); err != nil {
				t.Fatal(err)
			}
			fresh, _ := scripted(t, strings.TrimPrefix(source.String(), "<!DOCTYPE html>"))
			sameLists(t, e.list, fresh.list)
			if e.list.Fixed != nil || fresh.list.Fixed != nil {
				sameLists(t, e.list.Fixed, fresh.list.Fixed)
			}
			// It can go on from there.
			if edits, ok := e.live.edit(e.prepared, tree); !ok || len(edits) != 0 {
				t.Error("the page doesn't match the scripts' tree")
			}
		})
	}
}

func sameLists(t *testing.T, got, want *paint.List) {
	t.Helper()
	if got == nil || want == nil {
		t.Fatalf("only one of the frames has this layer")
	}
	if got.Bounds != want.Bounds || len(got.Commands) != len(want.Commands) || len(got.Hits) != len(want.Hits) || len(got.Links) != len(want.Links) {
		t.Fatalf("the frame has bounds %v, %d commands, %d hits and %d links, want %v, %d, %d and %d", got.Bounds, len(got.Commands), len(got.Hits), len(got.Links),
			want.Bounds, len(want.Commands), len(want.Hits), len(want.Links))
	}
	for i, c := range got.Commands {
		w := want.Commands[i]
		// Each page has its own nodes and fonts.
		c.Node, w.Node = nil, nil
		for _, c := range []*paint.Command{&c, &w} {
			if c.Style != nil {
				s := *c.Style
				s.Web = nil
				c.Style = &s
			}
		}
		if !reflect.DeepEqual(c, w) {
			t.Fatalf("command %d is %q at %v, want %q at %v", i, c.Text, c.Bounds, w.Text, w.Bounds)
		}
	}
	if len(got.Boxes) != len(want.Boxes) {
		t.Fatalf("%d boxes, want %d", len(got.Boxes), len(want.Boxes))
	}
	for i := range got.Boxes {
		if got.Boxes[i].Bounds != want.Boxes[i].Bounds {
			t.Fatalf("box %d is at %v, want %v", i, got.Boxes[i].Bounds, want.Boxes[i].Bounds)
		}
	}
	for i := range got.Hits {
		if got.Hits[i].Bounds != want.Hits[i].Bounds {
			t.Fatalf("hit %d is at %v, want %v", i, got.Hits[i].Bounds, want.Hits[i].Bounds)
		}
	}
}
