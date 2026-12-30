package source

import (
	"fmt"
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/ipc"

	"golang.org/x/net/html"
)

// Node returns a syntax-highlighted label for the inspector tree.
func Node(n *html.Node) (string, []ipc.SourceSpan, bool) {
	var label string
	var ranges syntaxRanges
	switch n.Type {
	case html.ElementNode:
		var b strings.Builder
		fmt.Fprintf(&b, "<%s", n.Data)
		for _, a := range n.Attr {
			b.WriteByte(' ')
			if a.Namespace != "" {
				b.WriteString(a.Namespace + ":")
			}
			fmt.Fprintf(&b, `%s="%s"`, a.Key, html.EscapeString(a.Val))
		}
		b.WriteByte('>')
		label = b.String()
		writeStartTag([]byte(label), ranges.add)
	case html.TextNode:
		if strings.TrimSpace(n.Data) == "" {
			return "", nil, false
		}
		label = n.Data
		if tag := n.Parent.Data; tag == "style" || tag == "script" {
			media, _ := state.Attr(n.Parent, "type")
			if language := sourceLanguage(tag, media); language != "" {
				writeEmbedded([]byte(label), language, ranges.add)
			}
		}
	case html.CommentNode:
		label = "<!--" + n.Data + "-->"
		ranges.add([]byte(label), "comment")
	case html.DoctypeNode:
		label = "<!DOCTYPE " + n.Data + ">"
		ranges.add([]byte(label), "comment")
	default:
		return "", nil, false
	}

	return label, ranges.spans, true
}

func Declarations(css string) ipc.SourceView {
	var ranges syntaxRanges
	writeEmbedded([]byte(css), "declarations", ranges.add)
	return ipc.SourceView{Text: css, Spans: ranges.spans}
}
