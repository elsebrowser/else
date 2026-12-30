package state

import (
	"strings"

	"golang.org/x/net/html"
)

// ControlValue is what a control holds now: what a user or script last set,
// or else what the document gave it.
func ControlValue(n *html.Node) string {
	if value, ok := Attr(n, ValueMark); ok {
		return value
	}
	if n.Data == "textarea" {
		var b strings.Builder
		for c := range n.ChildNodes() {
			if c.Type == html.TextNode {
				b.WriteString(c.Data)
			}
		}
		return strings.TrimPrefix(b.String(), "\n")
	}
	value, _ := Attr(n, "value")
	return value
}
