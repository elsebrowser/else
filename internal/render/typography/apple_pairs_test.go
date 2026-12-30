package typography

import (
	"testing"

	ot "github.com/elsebrowser/else/internal/render/typography/opentype"
)

func TestApplePairs(t *testing.T) {
	kern := words(1, 0, 0, 1, 0, 22, 0, 0, 1, 6, 0, 0, 3, 7, -40)
	kerx := words(2, 0, 0, 1, 0, 34, 0, 0, 0, 0, 0, 1, 0, 6, 0, 0, 0, 0, 3, 7, 25)
	for _, tc := range []struct {
		k, x ot.Table
		want int
	}{{kern, nil, -40}, {nil, kerx, 25}, {kern, kerx, 25}} {
		p := readApplePairs(tc.k, tc.x)
		if p.adjustment(3, 7) != tc.want || p.adjustment(7, 3) != 0 || p.adjustment(0, 7) != 0 {
			t.Fatal(p)
		}
	}
	for _, table := range []ot.Table{kern, kerx} {
		for n := range len(table) {
			if readApplePairs(table[:n], table[:n]).adjustment(3, 7) != 0 {
				t.Fatal(n)
			}
		}
		table[12] = 0x80
		if readApplePairs(table, table).adjustment(3, 7) != 0 {
			t.Fatal("vertical pairs applied")
		}
	}
}

func TestAppleClassKerning(t *testing.T) {
	kern := words(1, 0, 0, 1, 0, 36, 2, 0, 4, 16, 22, 28, 3, 1, 32, 7, 1, 2, 0, 0, 0, -17)
	kerx := words(2, 0, 0, 1, 0, 62, 0, 2, 0, 0, 0, 4, 0, 28, 0, 46, 0, 54,
		2, 6, 1, 6, 0, 0, 4, 3, 4, 8, 7, 1, 2, 0, 0, 0, -17)
	for _, p := range []applePairs{readApplePairs(kern, nil), readApplePairs(nil, kerx)} {
		if p.adjustment(3, 7) != -17 || p.adjustment(3, 8) != 0 || p.adjustment(2, 7) != 0 {
			t.Fatal(p)
		}
	}
	if readApplePairs(nil, kerx).adjustment(4, 7) != -17 {
		t.Fatal("class range")
	}
}

// Version zero of the kern table lists sorted pairs. A list may be too long
// for the length its header gives.
func TestWindowsKerning(t *testing.T) {
	kern := ot.Table{
		0, 0, 0, 2,
		0, 0, 0, 20, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 3, 0, 4, 0, 9, // vertical
		0, 0, 0, 14, 0, 1, 0, 2, 0, 0, 0, 0, 0, 0, 0, 3, 0, 4, 0xff, 0xf6, 0, 5, 0, 1, 0, 7,
	}
	kern[7] = 20
	pairs := readApplePairs(kern, nil)
	for pair, want := range map[[2]int]int{{3, 4}: -10, {5, 1}: 7, {4, 3}: 0} {
		if got := pairs.adjustment(pair[0], pair[1]); got != want {
			t.Errorf("%v: %d, want %d", pair, got, want)
		}
	}
}
