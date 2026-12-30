package svg

import (
	"bytes"
	"image"
	"testing"

	"golang.org/x/net/html"
)

func TestTurbulence(t *testing.T) {
	node := &html.Node{Type: html.ElementNode, Namespace: "svg", Data: "feTurbulence", Attr: []html.Attribute{{Key: "baseFrequency", Val: "0.05"}, {Key: "numOctaves", Val: "2"}, {Key: "seed", Val: "3"}}}
	work := 100000
	area := image.Rect(-2, 0, 32, 32)
	a := Turbulence(node, nil, area, &work)
	b := Turbulence(node, nil, area, &work)
	if a == nil || b == nil || !bytes.Equal(a.Pix, b.Pix) {
		t.Fatal("not repeatable")
	}
	if bytes.Equal(a.Pix, bytes.Repeat(a.Pix[:4], len(a.Pix)/4)) {
		t.Fatal("flat output")
	}
	node.Attr[2].Val = "4"
	other := Turbulence(node, nil, area, &work)
	if other == nil || bytes.Equal(a.Pix, other.Pix) {
		t.Fatal("seed ignored")
	}
	work = 1
	if Turbulence(node, nil, area, &work) != nil {
		t.Fatal("exceeded work budget")
	}
}
