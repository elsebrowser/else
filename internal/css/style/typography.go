package style

import (
	"math"
	"strings"

	"github.com/elsebrowser/else/internal/css/style/font"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

func typographyProperty(c *Computed, name, v string, root float64) {
	switch name {
	case "text-shadow":
		c.shadows(v, root, true)
	case "text-transform":
		if v == "initial" {
			v = "none"
		}
		if v, ok := Specified(name, v); ok {
			c.TextTransform = v
		}
	case "letter-spacing", "word-spacing":
		spacing, relative := &c.LetterSpacing, &c.relativeLetterSpacing
		if name == "word-spacing" {
			spacing, relative = &c.WordSpacing, &c.relativeWordSpacing
		}
		if strings.Contains(v, "%") {
			if off, ok := c.offset(v, root); ok {
				off.Signed = true
				*relative = &off
				*spacing = off.Resolve(c.Size)
			}
			return
		}
		*relative = nil
		if v == "normal" {
			*spacing = 0
			return
		}
		raw, negative := strings.CutPrefix(v, "-")
		if d, ok := length(raw, c.Size, root, c.viewport); ok && !d.Percent {
			*spacing = d.CSSPixels(0)
			if negative {
				*spacing = -*spacing
			}
		}
	case "font-family":
		c.Families = v
		for family := range strings.SplitSeq(syntax.ASCIILower(v), ",") {
			switch strings.Trim(strings.TrimSpace(family), "'\"") {
			case "monospace", "ui-monospace", "go mono":
				c.Mono = true
				return
			case "sans-serif", "system-ui", "ui-rounded", "go", "serif":
				c.Mono = false
				return
			}
		}
	case "font-weight":
		if weight, ok := font.Weight(v); ok {
			c.Weight, c.exactWeight = int(math.Round(weight)), weight
			c.Bold = weight >= 600
		}
	case "-webkit-font-smoothing":
		switch v {
		case "initial", "auto":
			c.Smoothing = ""
		case "antialiased", "subpixel-antialiased":
			c.Smoothing = v
		}
	case "font-kerning":
		switch v {
		case "initial", "auto":
			c.Kerning = ""
		case "normal", "none":
			c.Kerning = v
		}
	case "font-style":
		if v == "initial" {
			v = "normal"
		}
		if v, ok := Specified("font-style", v); ok {
			c.slope, c.oblique = font.Slope(v)
			c.Italic = c.slope != 0
		}
	case "line-height":
		if v == "normal" {
			c.Line = Length{}
		} else if h, ok := length(v, c.Size, root, c.viewport); ok {
			c.Line = Length{Value: h.CSSPixels(c.Size), Set: true}
		} else if x, err := value.Number(v); err == nil && x >= 0 && x <= 100 {
			c.Line = Length{Value: x * 100, Percent: true, Set: true}
		}
	case "initial-letter":
		if v == "normal" {
			c.InitialSize, c.InitialSink = 0, 0
			return
		}
		if v, ok := Specified(name, v); ok {
			first, second, _ := strings.Cut(v, " ")
			size, err := value.Number(first)
			if err != nil {
				return
			}
			sink := math.Floor(size)
			switch second {
			case "raise":
				sink = 1
			case "", "drop":
			default:
				if n, err := value.Number(second); err == nil {
					sink = math.Floor(n + 0.5)
				}
			}
			c.InitialSize, c.InitialSink = max(1, size), max(1, sink)
		}
	case "baseline-source":
		switch v {
		case "auto":
			c.BaselineSource = ""
		case "first", "last":
			c.BaselineSource = v
		}
	case "vertical-align":
		if value, ok := Specified(name, v); ok {
			if list, ok := longhands(name, value); ok {
				for _, d := range list {
					typographyProperty(c, d.Name, d.Value, root)
				}
				if c.BaselineShift == "top" || c.BaselineShift == "bottom" {
					c.Vertical = c.BaselineShift // table cell alignment
				}
			}
		}
	case "dominant-baseline":
		if value, ok := Specified(name, v); ok {
			if value == "auto" {
				value = ""
			}
			c.DominantBaseline = value
		}
	case "alignment-baseline":
		if value, ok := Specified(name, v); ok {
			c.Vertical = value
		}
	case "baseline-shift":
		switch v {
		case "top", "bottom", "super", "sub", "center":
			c.BaselineShift, c.Raise = v, 0
		case "baseline":
			c.BaselineShift, c.Raise = "", 0
		default:
			if h, ok := c.offset(v, root); ok && h.Set {
				line := 1.2 * c.Size
				if c.Line.Set {
					line = c.Line.CSSPixels(c.Size)
				}
				c.BaselineShift, c.Raise = "", h.Resolve(line)
			}
		}
	case "unicode-bidi":
		switch v {
		case "embed", "isolate", "bidi-override", "isolate-override", "plaintext":
			c.Bidi = v
		case "normal":
			c.Bidi = ""
		}
	case "text-align", "text-align-all":
		if name == "text-align" && v == "match-parent" {
			c.AlignLast = v
		}
		switch v {
		case "center", "right", "end", "left", "start", "justify", "match-parent":
			c.Align, c.markup = v, false
		case "-webkit-center", "-webkit-left", "-webkit-right":
			c.Align, c.markup = strings.TrimPrefix(v, "-webkit-"), true
		case "justify-all":
			c.Align, c.AlignLast, c.markup = "justify", "justify", false
		}
	case "text-justify":
		switch v {
		case "auto", "initial":
			c.TextJustify = ""
		case "inter-character", "none", "inter-word":
			c.TextJustify = v
		}
	case "text-align-last":
		c.matchLast = false
		switch v {
		case "center", "right", "end", "left", "start", "justify", "match-parent":
			c.AlignLast = v
		case "auto", "initial":
			c.AlignLast = ""
		}
	case "word-break":
		switch v {
		case "normal", "initial":
			c.WordBreak = ""
		case "break-all", "keep-all", "keep-hangul", "manual", "break-word":
			c.WordBreak = v
		}
	case "line-break":
		switch v {
		case "auto", "initial":
			c.LineBreak = ""
		case "loose", "normal", "strict", "anywhere":
			c.LineBreak = v
		}
	case "hyphens", "-webkit-hyphens":
		switch v {
		case "manual", "initial":
			c.Hyphens = ""
		case "none", "auto":
			c.Hyphens = v
		}
	case "text-autospace":
		if v, ok := Specified(name, v); ok {
			c.Autospace = strings.TrimPrefix(v, "normal")
		}
	case "text-autospace-size":
		if v == "initial" {
			c.AutospaceSize = autospaceSize
		} else if n, err := value.Number(v); err == nil && math.Abs(n) <= 1024 {
			c.AutospaceSize = n
		}
	case "text-spacing-trim":
		if v, ok := Specified(name, v); ok {
			c.SpacingTrim = strings.TrimPrefix(v, "normal")
		}
	case "word-space-transform":
		if v, ok := Specified(name, v); ok {
			// No language has its phrases found, so auto-phrase adds nothing.
			c.WordSpace = ""
			for word := range strings.FieldsSeq(v) {
				if word == "space" || word == "ideographic-space" {
					c.WordSpace = word
				}
			}
		}
	case "text-decoration-inset":
		if v == "auto" {
			c.decorationInset = &autoInset
			return
		}
		if v == "initial" {
			c.decorationInset = nil
			return
		}
		parts := syntax.SplitValues(v, false)
		if len(parts) == 1 || len(parts) == 2 {
			var pair [2]Length
			for i, part := range []string{parts[0], parts[len(parts)-1]} {
				off, ok := c.offset(part, root)
				if !ok || !off.Set {
					return
				}
				pair[i] = off.Length
				pair[i].Signed = true
				if off.Negative {
					pair[i].Value = -pair[i].Value
				}
			}
			c.decorationInset = &pair
		}
	case "text-underline-offset":
		if d, ok := c.offset(v, root); ok {
			c.UnderlineOffset = d
		}
	case "text-decoration-skip-spaces":
		if v == "initial" {
			c.SkipSpaces = ""
		} else if val, ok := Specified(name, v); ok {
			c.SkipSpaces = val
		}
	case "text-decoration-skip-ink":
		switch v {
		case "auto", "initial":
			c.SkipInk = ""
		case "none", "all":
			c.SkipInk = v
		}
	case "mix-blend-mode":
		if v, ok := Specified(name, v); ok {
			c.Blend = strings.TrimPrefix(v, "normal")
		}
	case "scrollbar-width":
		if v == "initial" || v == "auto" {
			c.ScrollbarWidth = ""
		} else if v == "thin" || v == "none" {
			c.ScrollbarWidth = v
		}
	case "scrollbar-color":
		if v == "initial" || v == "auto" {
			c.scrollbarColor = ""
		} else if text, ok := Specified(name, v); ok {
			c.scrollbarColor = text
		}
	case "resize":
		if v, ok := Specified(name, v); ok {
			v = strings.NewReplacer("none", "", "block", "vertical", "inline", "horizontal").Replace(v)
			c.Resize = v
		}
	case "text-box", "text-box-trim", "text-box-edge":
		if v, ok := Specified(name, v); ok {
			c.textBox(name, v)
		}
	case "text-underline-position":
		if v == "initial" {
			v = "auto"
		}
		if v, ok := Specified(name, v); ok {
			// Left and right are for vertical text.
			c.UnderlineFrom, c.UnderlineSide = "", ""
			for _, field := range syntax.SplitValues(v, false) {
				switch field {
				case "under", "from-font":
					c.UnderlineFrom = field
				case "left", "right":
					c.UnderlineSide = field
				}
			}
		}
	case "text-combine-upright":
		if v, ok := Specified(name, v); ok {
			switch v {
			case "none":
				c.Combine = 0
			case "all":
				c.Combine = 1
			case "digits", "digits 2":
				c.Combine = 2
			case "digits 3", "digits 4":
				c.Combine = v[len(v)-1] - '0'
			}
		}
	case "text-orientation":
		if v, ok := Specified(name, v); ok {
			c.SidewaysText, c.UprightText = v == "sideways", v == "upright"
		}
	case "writing-mode":
		if v, ok := Specified(name, v); ok {
			c.Sideways = v != "horizontal-tb"
			c.SidewaysMode = strings.HasPrefix(v, "sideways-")
			c.VerticalRL, c.BottomUp = strings.HasSuffix(v, "-rl"), v == "sideways-lr"
		}
	case "ruby-position":
		if v == "initial" {
			v = "alternate"
		}
		if v, ok := Specified(name, v); ok {
			c.RubyUnder = strings.Contains(v, "under")
		}
	case "text-decoration-thickness":
		if d, ok := c.lineThickness(v, root); ok {
			c.thickness = d
		}
	case "text-decoration-style":
		c.setLineStyle(v)
	case "text-decoration-color":
		c.setLineColour(v)
	case "text-decoration", "text-decoration-line":
		// The shorthand may also carry a style, colour and thickness. One
		// unknown word makes the whole declaration invalid.
		if v == "initial" {
			v = "none"
		}
		var underline, overline, through bool
		var thick Thickness
		var look Computed // the style and colour
		var styled, inked bool
		for _, field := range syntax.SplitValues(v, false) {
			switch field {
			case "underline":
				underline = true
			case "overline":
				overline = true
			case "line-through":
				through = true
			case "none", "blink", "auto", "spelling-error", "grammar-error":
			default:
				if look.setLineStyle(field) {
					if styled {
						return
					}
					styled = true
				} else if look.setLineColour(field) {
					if inked {
						return
					}
					inked = true
				} else {
					d, ok := c.lineThickness(field, root)
					if !ok || name != "text-decoration" {
						return
					}
					thick = d
				}
			}
		}
		c.Underline, c.Overline, c.LineThrough = underline, overline, through
		if name == "text-decoration" {
			c.thickness, c.lineStyle, c.lineColour = thick, look.lineStyle, look.lineColour
		}
	case "overflow-wrap", "word-wrap":
		switch v {
		case "normal":
			c.OverflowWrap = ""
		case "anywhere", "break-word":
			c.OverflowWrap = v
		}
	case "text-wrap", "text-wrap-mode", "text-wrap-style":
		if name != "text-wrap-style" {
			switch v {
			case "nowrap":
				c.NoWrap = true
			case "wrap", "balance":
				c.NoWrap = false
			}
		}
		switch v {
		case "balance":
			c.Balance, c.WrapStyle = true, ""
		case "auto", "wrap":
			c.Balance, c.WrapStyle = false, ""
		case "pretty", "stable":
			c.Balance, c.WrapStyle = false, v
			if name != "text-wrap-style" {
				c.NoWrap = false
			}
		}
	case "tab-size":
		if size, err := value.Number(v); err == nil && size >= 0 {
			c.TabSize, c.TabLength = size, 0
		} else if d, ok := length(v, c.Size, root, c.viewport); ok && !d.Percent && d.CSSPixels(0) >= 0 {
			// A length of nothing is kept apart from a number of spaces.
			c.TabSize, c.TabLength = -1, d.CSSPixels(0)
		}
	case "white-space-collapse":
		switch v {
		case "discard":
			c.Space, c.BreakSpaces = Discard, false
		case "collapse", "initial":
			c.Space, c.BreakSpaces = Normal, false
		case "preserve", "break-spaces":
			c.Space, c.BreakSpaces = PreWrap, v == "break-spaces"
		case "preserve-breaks":
			c.Space, c.BreakSpaces = PreLine, false
		}
	case "white-space":
		if v == "initial" {
			v = "normal"
		}
		if canonical, ok := Specified(name, v); ok {
			v = canonical
			c.BreakSpaces = v == "break-spaces"
		}
		switch v {
		case "normal", "nowrap":
			c.NoWrap = v == "nowrap"
			c.Space = Normal
		case "pre":
			c.Space, c.NoWrap = Pre, true
		case "pre-line", "preserve-breaks nowrap", "nowrap preserve-breaks":
			c.Space, c.NoWrap = PreLine, v != "pre-line"
		case "break-spaces nowrap", "nowrap break-spaces":
			c.Space, c.NoWrap, c.BreakSpaces = PreWrap, true, true
		case "pre-wrap", "break-spaces":
			c.Space, c.NoWrap = PreWrap, false
		}
	}
}

// Hyphen is what ends a line that breaks inside a word. A font without the
// character for that has a hyphen-minus, rather than one from another font.
func (s *Inherited) Hyphen() string {
	if s.HyphenMark == "" {
		if s.Web != nil && !s.Web.Has('\u2010') {
			return "-"
		}
		return "\u2010"
	}
	text, _, _ := syntax.Quoted(s.HyphenMark)
	return text
}
