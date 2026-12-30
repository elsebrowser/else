// Command reduce lays out HTML from stdin and prints the box of each element
// that has an id. Usage: reduce WIDTH < page.html
package main

import (
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/layout"
)

func main() {
	width, _ := strconv.Atoi(os.Args[1])
	src, _ := io.ReadAll(os.Stdin)
	page, err := html.Parse(src)
	if err != nil {
		panic(err)
	}
	p := layout.Prepared{Page: &page}
	boxes, err := p.Measure(width, 800)
	if err != nil {
		panic(err)
	}
	for n := range page.DOM.Descendants() {
		if id, ok := state.Attr(n, "id"); ok {
			g := boxes[n]
			fmt.Printf("%-8s %v w=%d rects=%v\n", id, g.Bounds, g.Bounds.Dx(), g.Rects)
		}
	}
}
