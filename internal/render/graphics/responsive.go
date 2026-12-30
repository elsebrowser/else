package graphics

import (
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Without playback, use the first direct img or picture as a still.
// Keep the video as the layout box and the img as the responsive source.
func videoFallback(video *html.Node) *html.Node {
	if poster, _ := state.Attr(video, "poster"); strings.TrimSpace(poster) != "" {
		return nil
	}
	for child := range video.ChildNodes() {
		switch child.DataAtom {
		case atom.Img:
			return child
		case atom.Picture:
			for img := range child.ChildNodes() {
				if img.DataAtom == atom.Img {
					return img
				}
			}
		}
	}
	return nil
}
