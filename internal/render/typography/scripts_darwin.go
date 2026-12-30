package typography

import (
	"sync"
	"unicode"

	"golang.org/x/image/font/opentype"
)

// twoWeights is a macOS family that has a regular and a bold font.
type twoWeights [2]func() *WebFont

// The families that macOS has for one script or language, as Chrome names them.
// Hiragino is named as it is on disk, with its accents apart.
var (
	lucidaGrande   = twoWeights{systemMember("LucidaGrande", 0), systemMember("LucidaGrande", 1)}
	hiragino       = twoWeights{systemMember("\u30d2\u30e9\u30ad\u3099\u30ce\u89d2\u30b3\u3099\u30b7\u30c3\u30af W3", 2), systemMember("\u30d2\u30e9\u30ad\u3099\u30ce\u89d2\u30b3\u3099\u30b7\u30c3\u30af W6", 2)}
	hiraginoMincho = twoWeights{systemMember("\u30d2\u30e9\u30ad\u3099\u30ce\u660e\u671d ProN", 0), systemMember("\u30d2\u30e9\u30ad\u3099\u30ce\u660e\u671d ProN", 2)}
	hiraginoGB     = twoWeights{systemMember("Hiragino Sans GB", 0), systemMember("Hiragino Sans GB", 2)}
	gothicNeo      = twoWeights{systemMember("AppleSDGothicNeo", 0), systemMember("AppleSDGothicNeo", 6)}
	pingFang       = twoWeights{inPlaceOfPingFang(hiraginoGB[0]), inPlaceOfPingFang(hiraginoGB[1])}
)

// inPlaceOfPingFang gives a font the line metrics of PingFang, whose outlines are
// in a format of Apple's own, so that lines are as tall as they would be in it.
func inPlaceOfPingFang(source func() *WebFont) func() *WebFont {
	return sync.OnceValue(func() *WebFont {
		w := source()
		if w == nil {
			return nil
		}
		similar := *w
		similar.halves = nil // it has no half-width punctuation
		similar.Descriptors = Descriptors{Ascent: Metric{1.06, true}, Descent: Metric{0.34, true}, Gap: Metric{0, true}}
		return &similar
	})
}

func systemMember(file string, index int) func() *WebFont {
	return sync.OnceValue(func() *WebFont {
		data := mapped("/System/Library/Fonts/" + file + ".ttc")
		if len(data) == 0 {
			return nil
		}
		c, err := opentype.ParseCollection(data)
		if err != nil {
			return nil
		}
		f, err := c.Font(index)
		if err != nil {
			return nil
		}
		w := NewStaticFont(f, data, index)
		w.System = true
		return w
	})
}

// LocalFamily returns the regular and bold fonts of a family that macOS has for
// one script or language, by its name in lower case, or nil.
func LocalFamily(family string) (regular, bold *WebFont) {
	var fonts twoWeights
	switch family {
	case "lucida grande":
		fonts = lucidaGrande
	case "hiragino kaku gothic pron":
		fonts = hiragino
	case "hiragino mincho pron":
		fonts = hiraginoMincho
	case "hiragino sans gb":
		fonts = hiraginoGB
	case "pingfang sc":
		fonts = pingFang
	case "apple sd gothic neo":
		fonts = gothicNeo
	default:
		return nil, nil
	}
	return fonts[0](), fonts[1]()
}

// scriptFont is the font that macOS offers Chrome for a letter that the font of
// the page lacks. The language decides between those for Chinese characters.
func scriptFont(s Style, r rune) *WebFont {
	var fonts twoWeights
	kana := unicode.In(r, unicode.Hiragana, unicode.Katakana)
	switch {
	case r < 0x590:
		return nil
	case unicode.Is(unicode.Hebrew, r):
		fonts = lucidaGrande
	case unicode.Is(unicode.Hangul, r):
		fonts = gothicNeo
	case kana || unicode.Is(unicode.Han, r) || r >= 0x3000 && r < 0x3400 || r >= 0xff00 && r < 0xfff0:
		switch {
		case s.Language == "ko":
			fonts = gothicNeo
		case kana || s.Language == "ja":
			fonts = hiragino
		default:
			fonts = pingFang
		}
	default:
		return nil
	}
	if s.Bold || s.WebWeight >= 600 {
		return fonts[1]()
	}
	return fonts[0]()
}
