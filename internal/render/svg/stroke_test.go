package svg

import "testing"

func TestStrokes(t *testing.T) {
	for body, want := range map[string]map[[2]int]uint8{
		// Lines end flat unless they say otherwise.
		`<path d="M3 5h4" stroke-width="4"/>`:                                                    {{4, 5}: 255, {1, 5}: 0, {8, 5}: 0},
		`<path d="M3 5h4" stroke-width="4" stroke-linecap="square"/>`:                            {{1, 3}: 255, {8, 6}: 255, {0, 5}: 0},
		`<path d="M3 5h4" stroke-width="4" stroke-linecap="round"/>`:                             {{2, 5}: 255, {7, 5}: 255, {0, 5}: 0},
		`<path d="M2 9V2H9" stroke-width="4"/>`:                                                  {{0, 0}: 255, {5, 1}: 255, {5, 5}: 0},
		`<path d="M2 9V2H9" stroke-width="4" stroke-linejoin="bevel"/>`:                          {{0, 0}: 0, {5, 1}: 255},
		`<rect x="1" y="1" width="8" height="8" stroke-width="2"/>`:                              {{0, 0}: 255, {9, 9}: 255, {5, 5}: 0},
		`<path d="M0 5h10" stroke-width="2" stroke-dasharray="2"/>`:                              {{0, 5}: 255, {1, 5}: 255, {2, 5}: 0, {3, 5}: 0, {4, 5}: 255, {9, 5}: 255},
		`<path d="M0 5h10" stroke-width="2" stroke-dasharray="2 2 4 2" stroke-dashoffset="-1"/>`: {{0, 5}: 0, {1, 5}: 255, {3, 5}: 0, {5, 5}: 255, {8, 5}: 255, {9, 5}: 0},
		`<path d="M0 5h10" pathLength="100" stroke-width="2" stroke-dasharray="30 70"/>`:         {{2, 5}: 255, {3, 5}: 0},
		`<path d="M2 5h10" stroke-width="4" stroke-linecap="round" stroke-dasharray="0 6"/>`:     {{1, 5}: 255, {4, 5}: 0, {7, 5}: 255},
		`<path d="M5 5h0" stroke-width="6" stroke-linecap="round"/>`:                             {{5, 5}: 255, {4, 4}: 255},
		`<path d="M0 5h10" stroke-width="2" stroke-opacity=".5"/>`:                               {{5, 5}: 128},
		`<path d="M0 5h10" stroke-width="2" stroke-dasharray="0"/>`:                              {{5, 5}: 255},
	} {
		img := logo(t, `<g fill="none" stroke="#000">`+body+`</g>`)
		for at, a := range want {
			if got := img.RGBAAt(at[0], at[1]).A; got != a {
				t.Errorf("%s: at %v got %d, want %d", body, at, got, a)
			}
		}
	}
}

func TestPercentagesAndPatterns(t *testing.T) {
	for body, want := range map[string]map[[2]int]uint8{
		`<rect x="50%" width="calc(50% - 2px)" height="100%"/>`: {{4, 5}: 0, {5, 0}: 255, {7, 9}: 255, {8, 5}: 0},
		// Tiles are parts of each shape's own box, and so can what is in them be.
		`<pattern id="p" width=".5" height="1"><rect width="2" height="9"/></pattern><rect x="2" width="8" height="8" fill="url(#p)"/>`:                                                                             {{1, 1}: 0, {2, 1}: 255, {3, 1}: 255, {4, 1}: 0, {5, 1}: 0, {6, 1}: 255, {8, 1}: 0},
		`<pattern id="p" width="1" height="1" patternContentUnits="objectBoundingBox"><rect width=".5" height="1"/></pattern><g fill="url(#p)"><rect width="4" height="4"/><rect y="5" width="10" height="5"/></g>`: {{1, 1}: 255, {2, 1}: 0, {4, 6}: 255, {5, 6}: 0},
		`<rect width="10" height="10" rx="5"/>`: {{0, 0}: 0, {5, 5}: 255, {9, 9}: 0, {5, 1}: 255},
		`<pattern id="p" x="1" width="4" height="50%" patternUnits="userSpaceOnUse"><rect width="2" height="2"/></pattern><rect width="100%" height="100%" fill="url(#p)"/>`: {{0, 0}: 0, {1, 0}: 255, {2, 1}: 255, {3, 1}: 0, {5, 6}: 255, {5, 3}: 0},
		`<symbol id="s" viewBox="0 0 2 2"><rect width="1" height="1"/></symbol><use href="#s" x="2" width="4" height="4"/>`:                                                  {{1, 1}: 0, {2, 0}: 255, {3, 1}: 255, {4, 1}: 0},
	} {
		img := logo(t, body)
		for at, a := range want {
			if got := img.RGBAAt(at[0], at[1]).A; got != a {
				t.Errorf("%s: at %v got %d, want %d", body, at, got, a)
			}
		}
	}
}
