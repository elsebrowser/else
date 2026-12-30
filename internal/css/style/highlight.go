package style

import (
	"image/color"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/syntax"

	"golang.org/x/net/html"
)

// BlockCaret overlays one cluster. The optional second colour changes
// the text under the caret without changing the rest of the run.
func BlockCaret(origin Computed, colors string) Computed {
	look := Computed{Background: origin.Colour}
	look.Colour = origin.Colour
	for i, v := range syntax.SplitValues(colors, false) {
		if ink, ok := colour.Parse(v); ok {
			if i == 0 {
				look.Background = ink
			} else {
				look.Colour = ink
			}
		}
	}
	return look
}

// Highlight gives the styles of a highlight pseudo-element, in the form that
// selector.HighlightName returns, for each element.
func Highlight(root *html.Node, sheets sheet.Sheets, width, height int, name string) Map {
	return ReadHighlight(root, sheets, width, height, name, nil)
}

// ReadHighlight retains the computed declarations for a script, including container units.
func ReadHighlight(root *html.Node, sheets sheet.Sheets, width, height int, name string, metrics map[*html.Node]ContainerMetrics) Map {
	styles := Map{}
	compilePage(root, sheets, width, height, nil, metrics, &highlight{name: name, styles: styles}, cascadeOptions{record: true})(nil)
	return styles
}

// MeasuredHighlight resolves container conditions and units in the same
// container geometry as the text being painted.
func MeasuredHighlight(root *html.Node, sheets sheet.Sheets, width, height int, name string, metrics map[*html.Node]ContainerMetrics) Map {
	styles := Map{}
	compilePage(root, sheets, width, height, nil, metrics, &highlight{name: name, styles: styles, painted: true}, cascadeOptions{})(nil)
	return styles
}

// Selection gives the style of selected text for each element. The background
// is the system's where the page has neither a background nor a colour for it.
func Selection(root *html.Node, sheets sheet.Sheets, width, height int, metrics map[*html.Node]ContainerMetrics) Map {
	h := &highlight{name: "selection", styles: Map{}, authored: map[*html.Node]bool{}}
	compilePage(root, sheets, width, height, nil, metrics, h, cascadeOptions{})(nil)
	for n, c := range h.styles {
		if !h.authored[n] {
			c.Background, c.writtenBackground, _ = colour.ParseWritten("highlight")
			h.styles[n] = c
		}
	}
	return h.styles
}

type highlight struct {
	resolving bool
	name      string
	styles    Map
	painted   bool                // not read by a script
	authored  map[*html.Node]bool // elements with a colour or background for it, if asked
}

// add styles the highlight of one element. It inherits from the highlight of
// the parent, except that currentcolor and lengths follow the element.
func (h *highlight) add(a *resolver, n *html.Node, c *Computed, root float64, rules []cascade.Rule) {
	base := Computed{Inherited: c.Inherited, viewport: c.viewport, viewportHeight: c.viewportHeight}
	base.TextShadows, base.Lines = nil, nil
	base.Underline, base.Overline, base.LineThrough = false, false, false
	ink := "currentcolor"
	for p := n.Parent; p != nil; p = p.Parent {
		if up, ok := h.styles[p]; ok {
			base.TextShadows = up.TextShadows
			base.Underline, base.Overline, base.LineThrough = up.Underline, up.Overline, up.LineThrough
			base.lineStyle, base.lineColour, base.thickness = up.lineStyle, up.lineColour, up.thickness
			base.UnderlineOffset, base.UnderlineFrom = up.UnderlineOffset, up.UnderlineFrom
			base.Background, base.writtenBackground, base.currentBackground = up.Background, up.writtenBackground, up.currentBackground
			ink = up.specifiedColour
			if h.authored[p] {
				h.authored[n] = true
			}
			break
		}
	}
	// Universal declarations form the base for each named highlight.
	if strings.HasPrefix(h.name, "highlight(") {
		slices.SortStableFunc(rules, func(a, b cascade.Rule) int {
			if (a.Pseudo == "highlight(*)") == (b.Pseudo == "highlight(*)") {
				return 0
			}
			if a.Pseudo == "highlight(*)" {
				return -1
			}
			return 1
		})
	}
	own := make([]cascade.Rule, len(rules))
	for i, r := range rules {
		own[i] = r
		own[i].Declarations = nil
		for _, d := range r.Declarations {
			name := syntax.ASCIILower(d.Name)
			if highlightProperty(name) {
				own[i].Declarations = append(own[i].Declarations, d)
			}
		}
	}
	style := base
	if h.authored != nil {
		// Find whether a valid value sets either, even to what it was.
		style.Background, style.currentBackground = unsetColour, ""
	}
	h.resolving = true
	a.applyRules(&style, &base, root, own, false)
	h.resolving = false
	if h.authored != nil {
		if style.Background == unsetColour && style.currentBackground == "" {
			style.Background, style.writtenBackground, style.currentBackground = base.Background, base.writtenBackground, base.currentBackground
		} else if !reverted(own) {
			h.authored[n] = true
		}
		if style.specifiedColour != "" {
			h.authored[n] = true
		}
	}
	if style.specifiedColour == "" {
		style.specifiedColour = ink
	}
	style.Colour, style.writtenColour, _ = colour.ParseWithCurrent(style.specifiedColour, c.currentColour())
	if style.currentBackground != "" {
		style.Background, style.writtenBackground, _ = colour.ParseWithCurrent(style.currentBackground, style.currentColour())
	}
	style.decorated(nil)
	h.styles[n] = style
}

// unsetColour isn't a colour that a page can write, as its red is more than its alpha.
var unsetColour = color.RGBA{R: 1}

// reverted reports whether the background that wins is the browser's own.
func reverted(rules []cascade.Rule) bool {
	last := ""
	for _, r := range rules {
		for _, d := range r.Declarations {
			if strings.HasPrefix(syntax.ASCIILower(d.Name), "background") {
				last = syntax.ASCIILower(strings.TrimSpace(d.Value))
			}
		}
	}
	return last == "revert"
}

// highlightProperty reports whether a property applies to highlights, which
// cannot change the layout of the text.
func highlightProperty(name string) bool {
	switch name {
	case "color", "background", "background-color", "text-shadow", "fill", "stroke", "stroke-width":
		return true
	}
	return strings.HasPrefix(name, "--") || strings.HasPrefix(name, "text-decoration") || strings.HasPrefix(name, "text-underline")
}

// HighlightOver resolves currentColor at paint time against the lower layer.
func (c *Computed) HighlightOver(lower *Computed) {
	if strings.EqualFold(c.specifiedColour, "currentcolor") {
		c.Colour, c.writtenColour = lower.Colour, lower.writtenColour
		if c.currentBackground != "" {
			c.Background, c.writtenBackground, _ = colour.ParseWithCurrent(c.currentBackground, c.currentColour())
		}
	}
}
