package box

import (
	"testing"

	styles "github.com/elsebrowser/else/internal/css/style"
)

func TestCapitalize(t *testing.T) {
	for text, want := range map[string]string{"one 3rd ⅱⅱ": "One 3rd Ⅱⅱ", "don't": "Don't"} {
		if got, _ := (&styles.Inherited{TextTransform: "capitalize"}).TransformRun(text, false); got != want {
			t.Errorf("%q becomes %q, want %q", text, got, want)
		}
	}
}

func TestCapitalizeLanguage(t *testing.T) {
	for _, tc := range []struct{ lang, word, want string }{
		{"NL-nl", "ijsland mijn IJ", "IJsland Mijn IJ"},
		{"en", "ijsland", "Ijsland"},
		{"tr", "istanbul", "İstanbul"},
	} {
		s := styles.Inherited{TextTransform: "capitalize", Language: tc.lang}
		if got, _ := s.TransformRun(tc.word, false); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.lang, got, tc.want)
		}
	}
}

func TestMathAuto(t *testing.T) {
	s := styles.Inherited{TextTransform: "math-auto"}
	for text, want := range map[string]string{"h": "ℎ", "∂": "𝜕", "x": "𝑥", "ω": "𝜔", "xy": "xy", "7": "7"} {
		if got, _ := s.TransformRun(text, false); got != want {
			t.Errorf("%s became %q, want %q", text, got, want)
		}
	}
}
