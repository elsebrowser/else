package protocol

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	limits "github.com/elsebrowser/else/internal/dom/html"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func TestSnapshotChanges(t *testing.T) {
	root, _ := html.Parse(strings.NewReader("<main id=a><p>one</p><p>two</p></main><script>" + strings.Repeat(" ", 3<<20) + "</script>"))
	input := Snapshot(root)
	doc, err := input.Document()
	if err != nil {
		t.Fatal(err)
	}
	before := input.Baseline(doc)
	main := doc.FirstChild.LastChild.FirstChild
	main.Attr[0].Val = "b"
	first := main.FirstChild
	main.RemoveChild(first)
	main.AppendChild(first)
	main.FirstChild.FirstChild.Data = "changed"
	main.AppendChild(&html.Node{Type: html.TextNode, Data: "more"})
	wire, err := json.Marshal(before.Changes(doc))
	if err != nil || len(wire) > 1024 {
		t.Fatal(len(wire), err)
	}
	var out Tree
	if err := json.Unmarshal(wire, &out); err != nil {
		t.Fatal(err)
	}
	got, err := out.Expand(input)
	if err != nil || !reflect.DeepEqual(got, Snapshot(doc)) {
		t.Fatal("snapshot mismatch", err)
	}
	if main.Attr[0].Val == root.FirstChild.LastChild.FirstChild.Attr[0].Val {
		t.Fatal("input mutated")
	}
	if _, err := got.Document(); err != nil {
		t.Fatal(err)
	}
}
func TestInvalidSnapshotRanges(t *testing.T) {
	input := Tree{{Depth: 1, Type: html.ElementNode, Data: "main"}, {Depth: 2, Type: html.TextNode, Data: "test"}}
	for _, bad := range []Tree{
		{{Count: -1}}, {{Start: -1, Count: 1}}, {{Start: 1, Count: 2}}, {{Start: 1, Count: int(^uint(0) >> 1)}},
		{{Count: 1, Depth: 1}}, {{Count: 2}, {Count: 1}}, {{Start: 1, Count: 1}, {Count: 1}},
	} {
		if _, err := bad.Expand(input); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

func TestSnapshotSubtree(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<main><div><i>x</i><b>y</b></div><p>z</p></main><aside>outside</aside>"))
	main := doc.FirstChild.LastChild.FirstChild
	var depths []int
	for _, node := range Snapshot(main) {
		depths = append(depths, node.Depth)
	}
	if !reflect.DeepEqual(depths, []int{1, 2, 3, 2, 3, 1, 2}) {
		t.Fatalf("subtree depths %v", depths)
	}
}

func TestSnapshotBounds(t *testing.T) {
	original := Tree{{Depth: 1, Type: html.ElementNode, Data: "p"}}
	for _, s := range []string{
		`[{"Count":1,"Unknown":0}]`, `[{"Count":0,"Count":1}]`, `[{"count":1}]`,
		`[null]`, `[{"Count":1}]` + "[]", `[{"Count":1}`, `[{"Count":1},]`,
		"[{\"Depth\":1,\"Type\":1,\"Data\":\"\xff\"}]",
	} {
		if _, err := ExpandReply([]byte(s), original); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
	over := Tree{{Count: limits.MaxNodes}, {Depth: 1, Type: html.TextNode, Data: "extra"}}
	if _, err := over.Expand(make(Tree, limits.MaxNodes)); err == nil {
		t.Fatal("expanded beyond DOM budget")
	}
	doc := &html.Node{Type: html.DocumentNode}
	original.Apply(doc)
	deep := make(Tree, limits.MaxDepth+1)
	for i := range deep {
		deep[i] = Node{Depth: i + 1, Type: html.ElementNode, Data: "div"}
	}
	if err := deep.Apply(doc); err == nil || doc.FirstChild.Data != "p" {
		t.Fatal("replaced original with over-deep tree")
	}
}

func TestRepeatedText(t *testing.T) {
	sheet := strings.Repeat("p { color: green } ", 20)
	page := func(src string) *html.Node {
		doc, err := html.Parse(strings.NewReader(src))
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	doc := page("<!doctype html><p>one")
	original := Snapshot(doc)
	base := original.Baseline(doc)
	body := doc.LastChild.LastChild
	for range 3 {
		style := &html.Node{Type: html.ElementNode, Data: "style", DataAtom: atom.Style}
		style.AppendChild(&html.Node{Type: html.TextNode, Data: sheet})
		body.AppendChild(style)
	}
	changes := base.Changes(doc)
	raw, err := json.Marshal(changes)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), "color: green"); n != 20 {
		t.Fatalf("the sheet was sent %d times", n/20)
	}
	got, err := ExpandReply(raw, original)
	if err != nil || !reflect.DeepEqual(got, Snapshot(doc)) {
		t.Fatal(got, err)
	}
	for _, bad := range []Node{{Depth: 1, Type: html.TextNode, Same: 9}, {Depth: 1, Type: html.TextNode, Same: -1}, {Depth: 1, Type: html.TextNode, Same: 1}, {Depth: 1, Type: html.TextNode, Same: 2, Data: "x"}, {Depth: 1, Type: html.CommentNode, Same: 2}} {
		reply := Tree{{Depth: 1, Type: html.ElementNode, Data: "p"}, {Depth: 2, Type: html.TextNode, Data: "text"}, bad}
		if _, err := reply.Expand(nil); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	long := Tree{{Depth: 1, Type: html.TextNode, Data: strings.Repeat("x", 1<<20)}}
	for range 60 {
		long = append(long, Node{Depth: 1, Type: html.TextNode, Same: 1})
	}
	if _, err := long.Expand(nil); err == nil {
		t.Fatal("accepted a reply that expands without limit")
	}
}

func TestPackedWorkerText(t *testing.T) {
	doc := &html.Node{Type: html.DocumentNode}
	base := Tree{}.Baseline(doc)
	text := strings.Repeat("long text ✓", MaxReply/10)
	for range 2 {
		doc.AppendChild(&html.Node{Type: html.TextNode, Data: text})
	}
	changes := base.Changes(doc)
	raw, err := json.Marshal(changes)
	if err != nil || len(raw) >= MaxReply || changes[0].Packed != len(text) || changes[1].Same != 1 {
		t.Fatal(len(raw), err)
	}
	got, err := ExpandReply(raw, nil)
	if err != nil || !reflect.DeepEqual(got, Snapshot(doc)) {
		t.Fatal("text changed", err)
	}
	for _, size := range []int{-1, len(text) - 1, len(text) + 1, MaxRequest + 1} {
		bad := changes[0]
		bad.Packed = size
		if _, err := (Tree{bad}).Expand(nil); err == nil {
			t.Errorf("accepted size %d", size)
		}
	}
	changes[0].Data = changes[0].Data[:len(changes[0].Data)-8]
	if _, err := changes.Expand(nil); err == nil {
		t.Error("accepted truncated stream")
	}
}

func TestPackedWorkerAttribute(t *testing.T) {
	doc := &html.Node{Type: html.DocumentNode}
	base := Tree{}.Baseline(doc)
	value := strings.Repeat(" repeat(1000, 12345px)", 100000)
	elem := &html.Node{Type: html.ElementNode, Data: "div", Attr: []html.Attribute{{Key: "id", Val: "grid"}, {Key: "style", Val: value}}}
	doc.AppendChild(elem)
	changes := base.Changes(doc)
	raw, err := json.Marshal(changes)
	if err != nil || len(raw) >= MaxReply || changes[0].PackedAttr != 2 || elem.Attr[1].Val != value {
		t.Fatal(len(raw), err)
	}
	got, err := ExpandReply(raw, nil)
	if err != nil || !reflect.DeepEqual(got, Snapshot(doc)) {
		t.Fatal("attribute changed", err)
	}
	for _, index := range []int{-1, 0, 1, 3} {
		bad := changes[0]
		bad.PackedAttr = index
		if _, err := (Tree{bad}).Expand(nil); err == nil {
			t.Errorf("accepted index %d", index)
		}
	}
}

func TestLiveBaseline(t *testing.T) {
	root, _ := html.Parse(strings.NewReader("<p id=a>hello</p>"))
	original := Snapshot(root)
	b, nodes := original.LiveBaseline(root)
	keep := func(*html.Node, string) bool { return true }
	if !b.Matches(root, nodes, keep) {
		t.Fatal("pristine startup changed")
	}
	root.FirstChild.LastChild.FirstChild.Attr[0].Val = "b"
	if b.Matches(root, nodes, keep) {
		t.Fatal("startup edit changed the baseline")
	}
}

// TestChangedAttributesKeepPlace checks that an element with other attributes is
// known to be the one that was there, and that a reply can't claim another.
func TestChangedAttributesKeepPlace(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<ul><li>a</li><li class=x>b</li><li>c</li></ul>`))
	if err != nil {
		t.Fatal(err)
	}
	was := Snapshot(root)
	base := was.Baseline(root)
	place := slices.IndexFunc(was, func(n Node) bool { return len(n.Attr) > 0 })
	for n := range root.Descendants() {
		if len(n.Attr) > 0 {
			n.Attr = []html.Attribute{{Key: "class", Val: "y"}}
		}
	}
	changes := base.Changes(root)
	var from []int
	now, err := changes.expand(was, &from)
	if err != nil {
		t.Fatal(err)
	}
	for i, at := range from {
		if at != i {
			t.Errorf("node %d was at %d", i, at)
		}
	}
	if now[place].Attr[0].Val != "y" || now[place].Was != 0 {
		t.Errorf("the element is %+v", now[place])
	}
	for _, bad := range []int{-1, 1, place, place + 2, len(was) + 1} {
		i := slices.IndexFunc(changes, func(n Node) bool { return n.Was > 0 })
		wrong := slices.Clone(changes)
		wrong[i].Was = bad
		if _, err := wrong.Expand(was); err == nil {
			t.Errorf("took the element for the one at %d", bad)
		}
	}
}
