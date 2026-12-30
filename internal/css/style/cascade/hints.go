package cascade

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/property"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

// DrawingStyle adds the attributes of an SVG that are styles, which any rule
// overrides, including the size of the drawing and the font of its text.
func DrawingStyle(n *html.Node, out []Declaration, properties map[string]property.Definition) []Declaration {
	if n == nil || n.Namespace != "svg" {
		return out
	}
	for _, attr := range n.Attr {
		if attr.Namespace != "" {
			continue
		}
		switch attr.Key {
		case "clip", "fill", "stroke", "alignment-baseline", "dominant-baseline", "baseline-shift", "clip-rule", "fill-rule",
			"text-anchor", "color-interpolation-filters", "stop-opacity", "flood-opacity",
			"stop-color", "lighting-color", "flood-color", "glyph-orientation-vertical", "kerning", "pointer-events", "writing-mode":
		default:
			if properties[attr.Key].SVGInitial == "" {
				continue
			}
		}

		out = append(out, Declaration{Declaration: parser.Declaration{Name: attr.Key, Value: strings.TrimSpace(attr.Val)}})
	}
	var names []string
	switch n.Data {
	case "foreignObject":
		return append(out, Declaration{Declaration: parser.Declaration{Name: "overflow", Value: "hidden"}})
	case "svg":
		names = []string{"width", "height", "font-size", "font-family", "font-weight", "font-style"}
	case "g", "a", "text", "tspan", "textPath", "filter":
		names = []string{"font-size", "font-family", "font-weight", "font-style", "letter-spacing"}
	}
	fills := false
	if n.Data == "svg" && n.Parent != nil && n.Parent.Type == html.DocumentNode {
		_, fills = state.Attr(n.Parent, state.FillMark)
	}
	for _, name := range names {
		v, _ := state.Attr(n, name)
		if fills && name == "width" {
			v = "100vw"
		} else if fills && name == "height" {
			v = "100vh"
		}
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		if _, err := value.Number(v); err == nil && name != "font-weight" {
			v += "px"
		}
		out = append(out, Declaration{Declaration: parser.Declaration{Name: name, Value: v}})
	}
	return out
}

// CountAttr reads a signed integer prefix using HTML whitespace rules.
func CountAttr(n *html.Node, key string) (int, bool) {
	text, _ := state.Attr(n, key)
	text = strings.TrimLeft(text, " \t\n\r\f")
	end := len(text)
	for i, r := range text {
		if (r < '0' || r > '9') && !(i == 0 && (r == '-' || r == '+')) {
			end = i
			break
		}
	}
	v, err := value.WholeNumber(text[:end])
	return v, err == nil
}

// PixelHint accepts only non-negative integer dimensions.
func PixelHint(n *html.Node, name string) value.Length {
	if x, ok := CountAttr(n, name); ok && x >= 0 {
		return value.Length{Set: true, Value: float64(x)}
	}
	return value.Length{}
}

// HTMLDimension accepts fractional sizes and percentages. Trailing text
// is ignored, so "100px" is the same hint as "100".
func HTMLDimension(n *html.Node, key string) value.Length {
	v, _ := state.Attr(n, key)
	v = strings.TrimLeft(v, " \t\r\n\f")
	if len(v) == 0 || v[0] < '0' || v[0] > '9' {
		return value.Length{}
	}
	rest := strings.TrimLeft(v, "0123456789")
	if strings.HasPrefix(rest, ".") {
		rest = strings.TrimLeft(rest[1:], "0123456789")
	}
	x, err := value.Number(v[:len(v)-len(rest)])
	if err != nil {
		return value.Length{}
	}
	return value.Length{Set: true, Value: x, Percent: strings.HasPrefix(rest, "%")}
}
