package paint

import (
	"image"
	"reflect"
	"testing"

	"golang.org/x/net/html"
)

func TestSnapshotRebind(t *testing.T) {
	document := func() (Snapshot, *List) {
		root := &html.Node{Type: html.DocumentNode}
		node := &html.Node{Type: html.ElementNode, Data: "img"}
		root.AppendChild(node)
		img := image.NewRGBA(image.Rect(0, 0, 1, 1))
		bounds := image.Rect(0, 0, 400, 300)
		return Snapshot{Root: root, Images: map[*html.Node]image.Image{node: img}}, &List{Bounds: bounds, Zoom: 1.25,
			Commands: []Command{{Node: node, Image: img, Clip: &bounds, Bounds: bounds}, {Node: node, Text: "text", Joined: true}},
			Boxes:    []ElementBox{{Node: node, Bounds: bounds, Margin: [4]int{-3, 0, 1, 4}, PaddingBasis: 0.75}},
			Hits:     []Hit{{Node: node, Bounds: bounds}}, Cursors: []Cursor{{Node: node, Kind: "pointer"}}}
	}
	first, list := document()
	next, want := document()
	data := first.Encode(list)
	got := next.Decode(data)
	if got == nil || !reflect.DeepEqual(got, want) || got.Commands[0].Node != next.Root.FirstChild || got.Commands[0].Image != want.Commands[0].Image {
		t.Fatal("did not reconstruct a local list")
	}
	for i := range data {
		if next.Decode(data[:i]) != nil {
			t.Fatalf("accepted truncated snapshot at %d", i)
		}
	}
	if next.Decode(append(data, 1)) != nil {
		t.Fatal("accepted trailing data")
	}
	list.Commands[0].Group = &Group{Alpha: .5}
	if first.Encode(list) != nil {
		t.Fatal("unsupported group cached")
	}
}
