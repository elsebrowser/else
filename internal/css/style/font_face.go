package style

import (
	"github.com/elsebrowser/else/internal/css/style/font"
	"github.com/elsebrowser/else/internal/render/typography"
)

type FontKey = font.Key
type FaceRange = font.FaceRange
type FaceStyle = font.FaceStyle
type Fonts font.Faces

const (
	NormalFace  = font.NormalFace
	ItalicFace  = font.ItalicFace
	ObliqueFace = font.ObliqueFace
)

func (c *Computed) fontRequest() font.Request {
	return font.Request{
		Families: c.Families, Weight: c.Weight, Stretch: c.Stretch, Italic: c.Italic,
		Language: typography.FontLanguage(c.Language), Styles: c.FaceStyles(),
	}
}

func (c *Computed) FontKeys(yield func(FontKey) bool) {
	c.fontRequest().Keys(yield)
}

// FaceStyles are the kinds of face that a style can use, best first. Letters
// that lean are no stand-in for cursive ones if the page says so.
func (c *Computed) FaceStyles() [3]FaceStyle {
	switch {
	case !c.Italic:
		return [3]FaceStyle{NormalFace, ObliqueFace, ItalicFace}
	case c.oblique != "":
		return [3]FaceStyle{ObliqueFace, NormalFace, ItalicFace}
	case c.synthesisStyle == "oblique-only":
		return [3]FaceStyle{ItalicFace, NormalFace, ObliqueFace}
	}
	return [3]FaceStyle{ItalicFace, ObliqueFace, NormalFace}
}

func (m Map) BindFonts(fonts Fonts) {
	if len(fonts) == 0 {
		return
	}
	// Choices last only for this set of faces. Late fonts can change them.
	var choices font.Choices
	for n, c := range m {
		if fonts.bind(&choices, &c, func(r UnicodeRanges, in bool) rune { return font.Sample(n, r, in) }) {
			m[n] = c
		}
		for _, line := range []**Computed{&c.FirstLine, &c.OnFirstLine} {
			if *line == nil {
				continue
			}
			first := **line
			if fonts.bind(&choices, &first, func(r UnicodeRanges, in bool) rune { return font.Sample(n, r, in) }) {
				*line = &first
				m[n] = c
			}
		}
		if c.Placeholder != nil {
			hint := Computed{Inherited: *c.Placeholder}
			if fonts.bind(&choices, &hint, func(UnicodeRanges, bool) rune { return 0 }) {
				c.Placeholder = &hint.Inherited
				m[n] = c
			}
		}
	}
}

// bind picks the web font for a style. Layout currently selects one face per
// element, so a sample of its text chooses between script subsets.
func (fonts Fonts) bind(choices *font.Choices, c *Computed, text func(ranges UnicodeRanges, in bool) rune) bool {
	choice := font.Faces(fonts).Match(c.fontRequest(), choices, text)
	if choice.Web == nil {
		return false
	}
	c.Web, c.Next, c.Then, c.WebWeight = choice.Web, choice.Next, choice.Then, choice.Weight
	c.Style.First = choice.Before
	c.bindPalettes(choice.Family, choice.ThenFamily)
	c.lineFont, c.lineWeight = choice.Line, choice.LineWeight
	c.FallbackTracking = 0
	c.Style.Language = typography.TextLanguage(c.Language)
	c.OpticalSize = c.Size
	if c.plainOptical {
		c.OpticalSize = 0
	}
	c.Slope = c.slope
	c.Slant = choice.Upright && c.synthesisStyle != "none" && (c.synthesisStyle == "" || c.oblique != "")
	return true
}

// UnicodeRanges represents a CSS unicode-range descriptor.
type UnicodeRanges = typography.UnicodeRanges

func ParseUnicodeRanges(value string) UnicodeRanges { return typography.ParseUnicodeRanges(value) }

// AddSystem adds the system faces of the families that some styles name and
// that have none here.
func (fonts Fonts) AddSystem(styles Map) {
	type request struct {
		families, language string
		italic             bool
	}
	seen := map[request]bool{}
	add := func(c *Computed) {
		r := request{c.Families, typography.FontLanguage(c.Language), c.Italic}
		if seen[r] {
			return
		}
		seen[r] = true
		for key := range c.FontKeys {
			if _, ok := fonts[key]; !ok {
				// None is an answer too, which saves asking again.
				fonts[key] = key.SystemFace()
			}
		}
	}
	for _, c := range styles {
		add(&c)
		for _, line := range []*Computed{c.FirstLine, c.OnFirstLine} {
			if line != nil {
				add(line)
			}
		}
	}
}

// Covers is whether AddSystem has nothing to add for a style.
func (fonts Fonts) Covers(c Computed) bool {
	for key := range c.FontKeys {
		if _, ok := fonts[key]; !ok {
			return false
		}
	}
	return true
}
