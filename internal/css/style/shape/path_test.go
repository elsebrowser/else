package shape

import (
	"testing"

	"github.com/elsebrowser/else/internal/css/syntax"
)

func TestPathCoordinates(t *testing.T) {
	args, ok := syntax.Tokens("evenodd, \"M1 2 l3 4 z m5 6 h7\"")
	if !ok {
		t.Fatal("invalid path test input")
	}
	const want = "path(evenodd, \"M 1 2 L 4 6 Z M 6 8 H 13\")"
	if got, ok := PathText(args, true); !ok || got != want {
		t.Errorf("absolute path = %q, want %q", got, want)
	}
}

func TestSingleMove(t *testing.T) {
	args, _ := syntax.Tokens("\"M10 20\"")
	if _, ok := ReadPath(args); ok {
		t.Fatal("a lone move cannot draw an outline")
	}
	const want = "shape(from 10px 20px, line to 10px 20px)"
	if got, ok := MotionPath(args); !ok || got != want {
		t.Errorf("motion path = %q, want %q", got, want)
	}
}
