package font

import (
	"os"
	"strings"
	"testing"
)

func TestMissingSystemFonts(t *testing.T) {
	const missing = "Else Missing Test Font"
	if len(systemCollection(missing, false)) != 0 || len(systemFiles(missing, false)) != 0 {
		t.Fatal("unexpected faces for missing system font")
	}
}

func TestSystemCollection(t *testing.T) {
	for _, name := range []string{"Helvetica", "Menlo", "Helvetica Neue"} {
		if _, err := os.Stat("/System/Library/Fonts/" + strings.ReplaceAll(name, " ", "") + ".ttc"); err != nil {
			t.Skip(err)
		}
		for _, italic := range []bool{false, true} {
			faces := systemCollection(name, italic)
			weights := map[int]bool{}
			for _, face := range faces {
				if face.Font.Static != nil {
					weights[face.Min] = true
				}
			}
			if !weights[400] || !weights[700] {
				t.Errorf("%s italic=%v: got weights %v", name, italic, weights)
			}
		}
	}
}

func TestFontStretchMatching(t *testing.T) {
	faces := []FaceRange{{Min: 1, Stretch: [2]float64{75, 75}}, {Min: 2}, {Min: 3, Stretch: [2]float64{150, 200}}}
	for want, min := range map[float64]int{0: 2, 50: 1, 80: 1, 110: 3, 180: 3, 300: 3} {
		if got := nearestStretch(faces, want); len(got) != 1 || got[0].Min != min {
			t.Errorf("%v: %v", want, got)
		}
	}
}
