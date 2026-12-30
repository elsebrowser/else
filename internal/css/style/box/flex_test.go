package box

import (
	"testing"

	"github.com/elsebrowser/else/internal/css/value"
)

func TestSizingKeywordCSS(t *testing.T) {
	for input, want := range map[string]string{
		"content": "content", "min-content": "min-content", "max-content": "max-content",
		"fit-content": "fit-content", "-webkit-fill-available": "stretch",
		"stretch(12px)": "stretch(12px)", "fit-content(50%)": "fit-content(50%)",
	} {
		l, ok := basisLength(input, func(v string) (value.Length, bool) { return value.ParseLength(v, 16, 16, 800) })
		if !ok || l.CSS() != want {
			t.Errorf("%s serialized as %q, want %q", input, l.CSS(), want)
		}
	}
}
