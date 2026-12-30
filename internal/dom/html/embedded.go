package html

import (
	"encoding/base64"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Drawing reports whether an object seems to show an SVG file. It is shown as
// a picture, but scripts can also reach its document.
func Drawing(n *html.Node) bool {
	if n.DataAtom != atom.Object || n.Namespace != "" {
		return false
	}
	src, _ := state.Attr(n, "data")
	src = strings.TrimSpace(src)
	kind, _ := state.Attr(n, "type")
	if kind = strings.TrimSpace(kind); kind != "" {
		return src != "" && strings.EqualFold(kind, "image/svg+xml")
	}
	u, err := url.Parse(src)
	return err == nil && u.Scheme != "data" && strings.EqualFold(path.Ext(u.Path), ".svg")
}

// Embedded returns the address of the picture that an image input, object or embed element
// shows, if it seems to be one.
func Embedded(n *html.Node) string {
	if n.DataAtom == atom.Input {
		kind, _ := state.Attr(n, "type")
		if strings.EqualFold(kind, "image") {
			src, _ := state.Attr(n, "src")
			return strings.TrimSpace(src)
		}
		return ""
	}
	key := "src"
	if n.DataAtom == atom.Object {
		key = "data"
	} else if n.DataAtom != atom.Embed {
		return ""
	}
	if changed, ok := state.Attr(n, state.FrameMark); ok && Drawing(n) {
		return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(changed))
	}
	src, _ := state.Attr(n, key)
	kind, _ := state.Attr(n, "type")
	src, kind = strings.TrimSpace(src), strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		if media, ok := strings.CutPrefix(strings.ToLower(src), "data:"); ok {
			kind = media
		} else if u, err := url.Parse(src); err == nil && slices.Contains([]string{".svg", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif"}, strings.ToLower(path.Ext(u.Path))) {
			return src
		}
	}
	if !strings.HasPrefix(kind, "image/") {
		return ""
	}
	return src
}
