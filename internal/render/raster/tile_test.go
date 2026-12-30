package raster

import (
	"bytes"
	"image"
	"testing"
)

// CheckTile compares a separately painted region with the full paint at
// the same scale. Compare rows to respect both strides.
func CheckTile(t *testing.T, full, tile *Canvas, region image.Rectangle, scale int, label string) {
	t.Helper()
	origin := region.Min.Mul(scale)
	size := region.Size().Mul(scale)
	if tile.Image.Bounds() != (image.Rectangle{Max: size}) || !(image.Rectangle{Min: origin, Max: origin.Add(size)}).In(full.Image.Bounds()) {
		t.Fatalf("%s: unexpected tile %v for %v at %dx in %v", label, tile.Image.Bounds(), region, scale, full.Image.Bounds())
	}
	for y := range size.Y {
		i := full.Image.PixOffset(origin.X, origin.Y+y)
		j := tile.Image.PixOffset(0, y)
		got, want := tile.Image.Pix[j:j+size.X*4], full.Image.Pix[i:i+size.X*4]
		if bytes.Equal(got, want) {
			continue
		}
		for x, v := range got {
			if v != want[x] {
				t.Fatalf("%s: %dx tile %v differs at (%d,%d), channel %d got %d want %d", label, scale, region, x/4, y, x%4, v, want[x])
			}
		}
	}
}
