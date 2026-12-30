package typography

import (
	"encoding/binary"
	"testing"

	"github.com/coalaura/fonts"
	"golang.org/x/image/font/gofont/goregular"
)

// alternatesFont is the Go font with a feature for contextual alternates that
// draws i as W. When mixed, it has a contextual lookup as well.
func alternatesFont(t *testing.T, mixed bool) *WebFont {
	t.Helper()
	src, err := fonts.Decode(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	chars, err := src.CharacterMap()
	if err != nil {
		t.Fatal(err)
	}
	var b []byte
	put := func(values ...int) {
		for _, v := range values {
			b = binary.BigEndian.AppendUint16(b, uint16(v))
		}
	}
	lookups := 1
	if mixed {
		lookups = 2
	}
	put(1, 0, 10, 30, 46) // header
	put(1)                // scripts, at 10
	b = append(b, "DFLT"...)
	put(8, 4, 0, 0, 0xffff, 1, 0) // script, at 18, and its language
	b = b[:30]
	put(1) // features, at 30
	b = append(b, "calt"...)
	put(8, 0, lookups, 0, 1)                             // feature, at 38
	put(2, 6, 28)                                        // lookups, at 46
	put(1, 0, 1, 8)                                      // the swap, at 52
	put(2, 8, 1, int(chars['W']), 1, 1, int(chars['i'])) // from i to W, at 60
	put(6, 0, 1, 8)                                      // the contextual lookup, at 74
	put(1, 6, 0, 1, 0)                                   // with no rules, at 82
	if err := src.SetTable("GSUB", b); err != nil {
		t.Fatal(err)
	}
	return NewWebFont(src, nil)
}

// Even the WPT build must ignore mixed contextual lookups.
func TestPlainAlternates(t *testing.T) {
	faces := Faces{}
	defer faces.Close()
	for _, tc := range []struct {
		mixed    bool
		features string
		swapped  bool
	}{
		{false, "", true},
		{false, `"calt" 1`, true},
		{false, `"calt" 0`, false},
		{true, "", false},
		{true, `"calt" 1`, false},
	} {
		style := Style{Size: 32, Web: alternatesFont(t, tc.mixed), WebWeight: 400, Features: tc.features}
		_, i := faces.Measure(style, "i")
		_, w := faces.Measure(style, "W")
		if got := i == w; got != (RelaxedWPTFonts && tc.swapped) {
			t.Errorf("mixed %v with %q: swapped %v", tc.mixed, tc.features, got)
		}
	}
}
