// Package srcset selects responsive image candidates for loading and DOM queries.
package srcset

import (
	"math"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type Candidate struct {
	URL     string
	Density float64
	Source  *html.Node // A typed source selected optimistically.
	sized   *html.Node // The source that was chosen, if it has a width or height.
}

const srcSpace = " \t\r\n\f"

// The URL ends at whitespace, so embedded commas (including CDN parameters)
// belong to the URL. A trailing comma ends a descriptorless candidate.
func Next(set string) (src, desc, rest string) {
	set = strings.TrimLeft(set, srcSpace+",")
	end := strings.IndexAny(set, srcSpace)
	if end < 0 {
		return strings.TrimRight(set, ","), "", ""
	}
	src, set = set[:end], set[end:]
	if strings.HasSuffix(src, ",") {
		return strings.TrimRight(src, ","), "", set
	}
	// Commas in a parenthesized descriptor do not start a new URL.
	inside := false
	for i, ch := range set {
		switch ch {
		case '(':
			inside = true
		case ')':
			inside = false
		case ',':
			if !inside {
				return src, strings.Trim(set[:i], srcSpace), set[i+1:]
			}
		}
	}
	return src, strings.Trim(set, srcSpace), ""
}

// Split off the last component, keeping whitespace inside calc()/min()/etc.
func sizeComponent(s string) (string, string) {
	s = strings.TrimSpace(s)
	depth := 0
	for i := len(s) - 1; i >= 0; i-- {
		switch s[i] {
		case ')':
			depth++
		case '(':
			depth--
		case ' ', '\t', '\n', '\r', '\f':
			if depth == 0 {
				return strings.TrimSpace(s[:i]), s[i+1:]
			}
		}
	}
	return "", s
}

func sourceSize(sizes string, width, height, auto int) float64 {
	for _, part := range syntax.SelectorList(strings.ToLower(sizes)) {
		query, size := sizeComponent(part)
		if size == "" || !media.MatchSize(query, width, height) {
			continue
		}
		if size == "auto" && auto > 0 {
			return float64(auto)
		}
		length, ok := cssvalue.ParseViewportLength(size, 16, 16, width, height)
		if ok && !length.Auto && !length.DependsOnBase() {
			if px := length.Evaluate(0); px >= 0 {
				return px
			}
		}
	}
	return float64(width)
}

// Width and future-compatible height descriptors may occur together,
// in either order. A density descriptor must stand alone.
func descriptors(desc string) (uint64, float64, bool) {
	var width, height uint64
	for desc != "" {
		end := strings.IndexAny(desc, srcSpace)
		if end < 0 {
			end = len(desc)
		}
		raw, unit := desc[:end-1], desc[end-1]
		desc = strings.TrimLeft(desc[end:], srcSpace)
		switch unit {
		case 'w', 'h':
			n, err := strconv.ParseUint(raw, 10, 64)
			if err != nil || n == 0 {
				return 0, 0, false
			}
			if unit == 'w' && width == 0 {
				width = n
			} else if unit == 'h' && height == 0 {
				height = n
			} else {
				return 0, 0, false
			}
		case 'x':
			if width != 0 || height != 0 || desc != "" || strings.HasPrefix(raw, "+") || strings.HasSuffix(raw, ".") ||
				strings.ContainsAny(raw, "_pP") || strings.Contains(strings.ToLower(raw), ".e") {
				return 0, 0, false
			}
			d, err := strconv.ParseFloat(raw, 64)
			return 0, d, err == nil && d >= 0 && !math.IsInf(d, 0)
		default:
			return 0, 0, false
		}
	}
	return width, 1, height == 0 || width != 0
}

// Pick the least density meeting the target, otherwise the largest available.
// The fallback src participates as 1x only in a density list without 1x.
func Select(set, sizes, src string, width, height, auto int, target float64) Candidate {
	var best Candidate
	var hasWidth, hasOne bool
	var slot float64
	consider := func(url string, d float64) {
		if best.URL == "" || best.Density < target && d > best.Density || d >= target && d < best.Density {
			best = Candidate{URL: url, Density: d}
		}
	}
	for set != "" {
		var url, desc string
		url, desc, set = Next(set)
		if url == "" || strings.HasPrefix(url, "#") {
			continue
		}
		pixels, d, ok := descriptors(desc)
		if !ok {
			continue
		}
		if pixels > 0 {
			hasWidth = true
			if slot == 0 {
				slot = sourceSize(sizes, width, height, auto)
			}
			d = float64(pixels) / slot
		}
		hasOne = hasOne || d == 1
		consider(url, d)
	}
	if src != "" && !hasWidth && !hasOne {
		consider(src, 1)
	}
	return best
}

func Source(n *html.Node, src string, width, height int, density float64) Candidate {
	return SourceAfter(n, src, width, height, density, nil)
}

// Sized returns the element whose width and height attributes a picture takes:
// the source chosen for it if that has either, or else its own.
func Sized(n *html.Node, width, height int) *html.Node {
	if n.DataAtom == atom.Img && n.Parent != nil && n.Parent.DataAtom == atom.Picture {
		if source := Source(n, "", width, height, 1).sized; source != nil {
			return source
		}
	}
	return n
}

func SourceAfter(n *html.Node, src string, width, height int, density float64, after *html.Node) Candidate {
	if n.DataAtom != atom.Img {
		return Candidate{URL: src, Density: 1}
	}
	auto := 0
	loading, _ := state.Attr(n, "loading")
	own, _ := state.Attr(n, "sizes")
	first, _, _ := strings.Cut(own, ",")
	// The sources of a picture can have auto sizes only if its image does.
	if strings.EqualFold(loading, "lazy") && strings.EqualFold(strings.Trim(first, srcSpace), "auto") {
		attr, _ := state.Attr(n, "width")
		if v, err := strconv.ParseUint(attr, 10, 32); err == nil && width > 0 {
			// The size it is laid out at isn't known yet, but it rarely
			// exceeds the viewport.
			auto = width
			if v <= math.MaxInt {
				auto = min(int(v), width)
			}
		}
	}
	choose := func(node *html.Node, fallback string) Candidate {
		set, _ := state.Attr(node, "srcset")
		sizes, _ := state.Attr(node, "sizes")
		return Select(set, sizes, fallback, width, height, auto, density)
	}
	if n.Parent != nil && n.Parent.DataAtom == atom.Picture {
		first := n.Parent.FirstChild
		if after != nil {
			first = after.NextSibling
		}
		for node := first; node != nil && node != n; node = node.NextSibling {
			if node.DataAtom != atom.Source {
				continue
			}
			query, _ := state.Attr(node, "media")
			if query != "" && !media.MatchScheme(query, width, height, state.PrefersDark(n)) {
				continue
			}
			candidate := choose(node, "")
			if candidate.URL == "" {
				continue
			}
			for _, key := range []string{"width", "height"} {
				if _, ok := state.Attr(node, key); ok {
					candidate.sized = node
				}
			}
			typ, _ := state.Attr(node, "type")
			typ = strings.ToLower(strings.TrimSpace(typ))
			switch typ {
			case "", "image/jpeg", "image/png", "image/webp", "image/svg+xml":
			default:
				if !content.NativeImage(typ) {
					continue
				}
				candidate.Source = node
			}
			return candidate
		}
	}
	return choose(n, strings.TrimSpace(src))
}
