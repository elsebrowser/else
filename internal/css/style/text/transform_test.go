package text

import "testing"

func TestCapitalizeAcrossRuns(t *testing.T) {
	first, inside := TransformRun("capitalize", "en", "some", false)
	next, inside := TransformRun("capitalize", "en", "thing else ", inside)
	if first != "Some" || next != "thing Else " || inside {
		t.Fatalf("got %q + %q, inside word = %t", first, next, inside)
	}
}

func TestTransformCasing(t *testing.T) {
	for _, tc := range []struct{ transform, lang, input, want string }{
		{"capitalize", "ca", "cancel·lar ﬂying", "Cancel·lar Flying"},
		{"full-width capitalize", "de", "ß", "Ｓｓ"},
		{"lowercase", "tr-Cyrl", "I", "i"},
		{"lowercase", "tr-Latn", "I", "ı"},
		{"uppercase", "el", "ήσουν ή εγώ ή εσύ", "ΗΣΟΥΝ Ή ΕΓΩ Ή ΕΣΥ"},
		{"uppercase", "el", "ευφυΐα Νεράιδα θεϊκό", "ΕΥΦΥΪΑ ΝΕΡΑΪΔΑ ΘΕΪΚΟ"},
	} {
		if got, _ := TransformRun(tc.transform, tc.lang, tc.input, false); got != tc.want {
			t.Errorf("%s %s %q = %q, want %q", tc.transform, tc.lang, tc.input, got, tc.want)
		}
	}
}
