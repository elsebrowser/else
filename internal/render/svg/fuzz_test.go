package svg

import "testing"

func FuzzSVG(f *testing.F) {
	for _, src := range []string{
		"<svg width='40' height='60'><rect width='8' height='4'/></svg>",
		"<svg viewBox='0 0 8 8'><path d='M1 1L2 4Z'/></svg>",
		"<svg width='8192' height='8192'/>",
		"<svg><defs><linearGradient id='a'/></defs><g fill='url(#a)'></g></svg>",
	} {
		f.Add([]byte(src))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 32<<10 {
			return
		}
		const limit = 64 * 1024
		left := limit
		img := DecodeImage(data, &left, limit)
		if left < 0 || left > limit {
			t.Fatal("invalid pixel budget")
		}
		if img != nil && img.Bounds().Dx()*img.Bounds().Dy() != limit-left {
			t.Fatal("canvas size mismatch")
		}
	})
}
