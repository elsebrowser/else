package box

import (
	"image"
	"testing"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/paint"
	"golang.org/x/net/html"
)

func TestTextHitRuns(t *testing.T) {
	p := painter{list: &paint.List{}}
	link := &Box{Node: &html.Node{Type: html.ElementNode, Data: "a"}, Style: &style.Computed{}}
	other := &Box{Node: &html.Node{Type: html.ElementNode, Data: "a"}, Style: &style.Computed{}}
	// Words and spaces can arrive in either reading direction.
	for _, x := range []int{10, 20, 0} {
		p.textHit(link, image.Rect(x, 0, x+10, 10), spot{})
	}
	if len(p.list.Hits) != 1 || p.list.Hits[0].Bounds != image.Rect(0, 0, 30, 10) {
		t.Fatal("adjacent text did not form one hit")
	}
	// Preserve gaps, line breaks and the order of overlapping links.
	p.textHit(link, image.Rect(32, 0, 40, 10), spot{})
	p.textHit(link, image.Rect(32, 10, 40, 20), spot{})
	p.textHit(other, image.Rect(32, 10, 40, 20), spot{})
	p.textHit(link, image.Rect(32, 10, 35, 20), spot{})
	if len(p.list.Hits) != 5 || p.list.Hits[3].Node != other.Node || p.list.Hits[4].Node != link.Node {
		t.Fatal("merged distinct hits")
	}
}
