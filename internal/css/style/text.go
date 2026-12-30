package style

import (
	"math"
	"strings"

	textstyle "github.com/elsebrowser/else/internal/css/style/text"
	"github.com/elsebrowser/else/internal/render/typography"
)

// textBox reads text-box and its two parts, in their standard form.
func (c *Computed) textBox(name, value string) {
	words := strings.Fields(value)
	if name != "text-box-edge" {
		c.TrimStart, c.TrimEnd = false, false
		if name == "text-box" {
			c.TextEdge = [2]string{}
		}
		trim := "trim-both"
		if len(words) > 0 && (words[0] == "none" || words[0] == "normal" || strings.HasPrefix(words[0], "trim-")) {
			trim, words = words[0], words[1:]
		}
		c.TrimStart = trim == "trim-both" || trim == "trim-start"
		c.TrimEnd = trim == "trim-both" || trim == "trim-end"
	}
	if name != "text-box-trim" {
		c.TextEdge = [2]string{}
		if len(words) == 1 {
			switch words[0] {
			case "alphabetic":
				words = []string{"text", "alphabetic"}
			case "ideographic", "ideographic-ink":
				words = append(words, words[0])
			}
		}
		for i, word := range words {
			if i < 2 && word != "text" && word != "auto" {
				c.TextEdge[i] = word
			}
		}
	}
}

// LineStyle is the style whose font gives the height of a line and of an
// inline box. It is that of the first font with a space in it, even when none
// of the text is in that font.
func (s Inherited) LineStyle() typography.Style {
	face := s.Style
	if s.lineFont != nil {
		face.Web, face.WebWeight = s.lineFont, s.lineWeight
	}
	return face
}

// TextSize is LineSize for a line with some text in it, which can need more
// room when no line height is set and the text is in several fonts.
func (s Inherited) TextSize(faces typography.Faces, zoom float64, text string) (float64, float64) {
	face := s.Style
	face.Size *= zoom
	a, b := faces.LineOf(face, text)
	return float64(a) / zoom, float64(b) / zoom
}

// LineSize returns the room a line of text needs above and below its
// baseline, in CSS pixels, with its fonts measured at the given zoom.
func (s Inherited) LineSize(faces typography.Faces, zoom float64) (float64, float64) {
	face := s.Style
	face.Size *= zoom
	if !s.Line.Set {
		a, b := faces.Line(face)
		return float64(a) / zoom, float64(b) / zoom
	}
	face = s.LineStyle()
	face.Size *= zoom
	a, b := faces.Extent(face)
	size := s.Size
	if s.Line.Percent {
		// Chrome rounds the font size to a 64th before it multiplies it.
		size = math.Round(size*zoom*64) / 64 / zoom
	}
	// It does so in single precision, where 1.4285714 times 14 is 20 and not a
	// little less. A line shorter than its text has the baseline outside it.
	h := max(0, float64(float32(s.Line.CSSPixels(size))))
	if !s.Line.Percent {
		// A length is rounded to a 64th before the text is placed in it, so
		// that 27.9936 pixels hold text of 28 with nothing cut off (arXiv).
		h = math.Round(h*64) / 64
	}
	// Font metrics are whole pixels. Chrome leaves any odd part of the
	// leading below the baseline, and keeps the full line advance. It halves the
	// leading in 64ths and drops what is left over, so that 17.99 pixels hold
	// text of 20 with one cut off at the top and not two (Debian).
	leading := math.Floor(h*zoom*64) - float64(a+b)*64
	top := (float64(a) + math.Floor(math.Trunc(leading/2)/64)) / zoom
	return top, h - top
}

func (s *Inherited) TransformRun(text string, inside bool) (string, bool) {
	return textstyle.TransformRun(s.TextTransform, s.Language, text, inside)
}

func EndsWordRun(text string) bool { return textstyle.EndsWordRun(text) }
