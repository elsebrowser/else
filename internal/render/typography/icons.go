package typography

import "strings"

// Icon returns the character for a named icon in the Material Icons font,
// which writes its icons as ligatures, or "" for any other text. The names
// are not words to read, so an arrow stands in when the font has not loaded.
func (f Faces) Icon(s Style, families, text string) string {
	if !strings.EqualFold(strings.Trim(families, "'\" "), "Material Icons") {
		return ""
	}
	// From font/MaterialIcons-Regular.codepoints.
	var icon rune
	switch strings.TrimSpace(text) {
	case "arrow_drop_down":
		icon = '\ue5c5'
	case "arrow_forward":
		icon = '\ue5c8'
	case "navigate_before":
		icon = '\ue408'
	case "navigate_next":
		icon = '\ue409'
	default:
		return ""
	}
	if s.Web != nil {
		if _, ok := f.Face(s).GlyphAdvance(icon); ok {
			return string(icon)
		}
	}
	if icon == '\ue5c5' {
		return "▾"
	}
	return ""
}
