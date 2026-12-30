package main

import (
	"reflect"
	"slices"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
)

func TestScriptFocusEdit(t *testing.T) {
	for _, tt := range []struct {
		name, css, element, ring string
		keep                     bool
	}{
		{"plain", "a:hover{color:red}", "<a href=x>toggle</a>", "", true},
		{"ring", "", "<a href=x>toggle</a>", "visible", false},
		{"focus", "a:focus{color:red}", "<a href=x>toggle</a>", "", false},
		{"visible", "a:focus-visible{color:red}", "<a href=x>toggle</a>", "", false},
		{"scope", "@scope (div:focus-within) { a {color:red} }", "<a href=x>toggle</a>", "", false},
		{"ancestor", "div:focus-within{display:none}", "<a href=x>toggle</a>", "", false},
		{"nested", "div:has(:is(a:focus)){color:red}", "<a href=x>toggle</a>", "", false},
		{"editable", "", "<a contenteditable>text</a>", "", false},
		{"field", "", "<input>", "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e, _, _ := moving(t, "<style>"+tt.css+"</style><div>"+tt.element+"</div>")
			root := e.prepared.Page.DOM
			before := protocol.Snapshot(root)
			s := follow(before, root)
			after := slices.Clone(before)
			var target *html.Node
			for i, n := range s.nodes {
				if n.Data == "div" || n.Data == "a" || n.Data == "input" {
					after[i].Attr = append(slices.Clip(after[i].Attr), html.Attribute{Key: state.FocusWithinMark})
					if n.Data != "div" {
						target = n
						after[i].Attr = append(after[i].Attr, html.Attribute{Key: state.FocusMark, Val: tt.ring})
					}
				}
			}
			target.Attr = append(target.Attr, html.Attribute{Key: state.HoverMark})
			if edits, ok := s.edit(e.prepared, after); ok != tt.keep || len(edits) != 0 {
				t.Fatalf("kept layout = %v, got %d restyles", ok, len(edits))
			}
			check := func(focused bool) {
				t.Helper()
				_, on := state.Attr(target, state.FocusMark)
				_, within := state.Attr(target.Parent, state.FocusWithinMark)
				_, hover := state.Attr(target, state.HoverMark)
				if on != focused || within != focused || !hover {
					t.Fatalf("focus=%v within=%v hover=%v", on, within, hover)
				}
			}
			check(tt.keep)
			if tt.keep {
				mixed := slices.Clone(before)
				mixed[len(mixed)-1].Data = "changed"
				if _, ok := s.edit(e.prepared, mixed); ok {
					t.Fatal("accepted a text change with blur")
				}
				check(true)
				if _, ok := s.edit(e.prepared, before); !ok {
					t.Fatal("lost layout on blur")
				}
				check(false)
			}
		})
	}
}

// TestScriptsMoveElements checks that what scripts move or fade is painted as
// in a new page, and that other edits are left to one.
func TestScriptsMoveElements(t *testing.T) {
	const head = `<style>#a{width:90px;height:40px;background:#0a0} a:hover{color:red}</style>`
	const text = `<b>text</b><p>after</p>`
	const icon = `<svg width=20 height=20><rect width=20 height=20 /></svg>`
	for _, tt := range []struct {
		name, from, to, inside string
		edited                 bool
	}{
		{"transform", `transform: translateY(0px)`, `transform: translateY(12px)`, text, true},
		{"first style", ``, `transform: translateX(9px); opacity: .5`, text, true},
		{"last style", `opacity: .5`, ``, text, true},
		{"fade in", `opacity: 0`, `opacity: .3`, text, true},
		{"fade out", `opacity: .3`, `opacity: 0`, text, true},
		{"size", `height: 10px; color: blue`, `height: 80px; color: blue`, text, true},
		{"icon moved", `transform: scale(1)`, `transform: scale(.5)`, icon, true},
		{"icon shown", `opacity: 0`, `opacity: 1`, icon, false},
		{"icon turned", `backface-visibility: hidden`, `backface-visibility: hidden; transform: rotateY(180deg)`, icon, false},
		{"image", ``, `background: url(a.png)`, text, false},
		{"shown", `display: none`, `display: block`, text, false},
		{"custom", `--x: 1`, `--x: 2`, text, false},
	} {
		page := func(style string) *engine {
			e, _, _ := moving(t, head+`<div id=a style="`+style+`">`+tt.inside+`</div>`)
			return e
		}
		e, fresh := page(tt.from), page(tt.to)
		root := e.prepared.Page.DOM
		s := follow(protocol.Snapshot(root), root)
		now := protocol.Snapshot(fresh.prepared.Page.DOM)
		if tt.to == "" || tt.from == "" { // The attribute itself comes or goes.
			for _, tree := range []protocol.Tree{s.tree, now} {
				for i, n := range tree {
					if rest, text := unstyled(n.Attr); text == "" {
						tree[i].Attr = rest
					}
				}
			}
		}
		edits, ok := s.edit(e.prepared, now)
		if ok != tt.edited {
			t.Errorf("%s: edited in place is %v, want %v", tt.name, ok, tt.edited)
		}
		if !ok {
			continue
		}
		list, err := e.prepared.Advance(1, edits, e.list.Bounds.Dx(), e.fixedHeight, 1)
		if err != nil || list == nil {
			t.Fatalf("%s: no frame: %v", tt.name, err)
		}
		if len(list.Commands) != len(fresh.list.Commands) {
			t.Fatalf("%s: %d commands, want %d", tt.name, len(list.Commands), len(fresh.list.Commands))
		}
		for i, c := range list.Commands {
			want := fresh.list.Commands[i]
			// Each page has its own nodes, fonts and pictures.
			if (c.Image == nil) != (want.Image == nil) {
				t.Errorf("%s: command %d has another picture", tt.name, i)
			}
			for _, c := range []*paint.Command{&c, &want} {
				c.Node, c.Image = nil, nil
				if c.Style != nil {
					s := *c.Style
					s.Web = nil
					c.Style = &s
				}
			}
			if !reflect.DeepEqual(c, want) {
				t.Errorf("%s: command %d is at %v, want %v", tt.name, i, c.Bounds, want.Bounds)
			}
		}
		if !reflect.DeepEqual(s.tree, now) {
			t.Errorf("%s: the scripts' tree isn't kept", tt.name)
		}
	}
}
