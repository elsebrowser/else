package value

import "strings"

// InitialFontSize is the CSS medium font size in pixels.
const InitialFontSize = 16.0

var fontWidths = map[string]float64{
	"ultra-condensed": 50, "extra-condensed": 62.5, "condensed": 75, "semi-condensed": 87.5, "normal": 100,
	"semi-expanded": 112.5, "expanded": 125, "extra-expanded": 150, "ultra-expanded": 200,
}

// FontWidthKeyword is the keyword for a percentage of font-width that has one.
func FontWidthKeyword(value string) string {
	if inner, ok := strings.CutPrefix(value, "calc("); ok {
		if inner = strings.TrimSuffix(inner, ")"); !strings.ContainsAny(inner, " (") {
			value = inner
		}
	}
	for name, x := range fontWidths {
		if value == FormatNumber(x)+"%" {
			return name
		}
	}
	return value
}

// FontWidthPercent returns the percentage for a CSS width keyword, or zero for an unknown name.
func FontWidthPercent(keyword string) float64 { return fontWidths[keyword] }
