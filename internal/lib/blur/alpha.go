// Package blur provides a bounded separable blur for coverage masks.
package blur

import (
	"image"
	"math"
)

const passes = 4

// Kernel approximates a Gaussian with repeated box filters. Fractional
// weights on the two outer samples let the variance vary continuously.
type Kernel struct {
	small  []float64
	radius int
	edge   float64
}

func Gaussian(sigma float64) Kernel {
	if sigma <= 0 {
		return Kernel{}
	}
	// At small scales the pixel footprint matters. Integrate the Gaussian
	// over each source pixel and use a single short convolution.
	if sigma <= 1.5 {
		radius := int(math.Ceil(3 * sigma))
		weights := make([]float64, radius+1)
		for i := range weights {
			x := float64(i)
			weights[i] = .5 * (math.Erf((x+.5)/(math.Sqrt2*sigma)) - math.Erf((x-.5)/(math.Sqrt2*sigma)))
		}
		return Kernel{small: weights}
	}
	// Variances add across passes. A uniform box of radius r has variance
	// r(r+1)/3. Give its neighbours just enough weight to reach the target.
	v := sigma * sigma / passes
	r := math.Floor((math.Sqrt(1+12*v) - 1) / 2)
	edge := (v - r*(r+1)/3) * (2*r + 1) / (2 * ((r+1)*(r+1) - v))
	return Kernel{radius: int(r), edge: edge}
}

// Halo is the extra input needed on each edge of an independently painted tile.
func (k Kernel) Halo() int {
	if k.small != nil {
		return len(k.small) - 1
	}
	if k.edge == 0 {
		return passes * k.radius
	}
	return passes * (k.radius + 1)
}

// Alpha filters a tightly packed mask with transparent pixels outside its bounds.
func (k Kernel) Alpha(mask *image.Alpha) {
	k.AlphaWithScratch(mask, nil)
}

// AlphaWithScratch uses caller-owned temporary storage, disjoint from mask.
// Every pass overwrites its entire output, so scratch need not be zeroed.
func (k Kernel) AlphaWithScratch(mask *image.Alpha, scratch []byte) {
	if k.Halo() == 0 {
		return
	}
	bounds := mask.Bounds()
	if len(scratch) < len(mask.Pix) {
		scratch = make([]byte, len(mask.Pix))
	}
	if k.small != nil {
		k.convolve(scratch, mask.Pix, bounds.Dx(), bounds.Dy(), 1, mask.Stride)
		k.convolve(mask.Pix, scratch, bounds.Dy(), bounds.Dx(), mask.Stride, 1)
		return
	}
	for range passes {
		k.blur(scratch, mask.Pix, bounds.Dx(), bounds.Dy(), 1, mask.Stride)
		k.blur(mask.Pix, scratch, bounds.Dy(), bounds.Dx(), mask.Stride, 1)
	}
}

func (k Kernel) blur(dst, src []byte, width, height, step, stride int) {
	r := k.radius
	scale := 1 / (float64(2*r+1) + 2*k.edge)
	for y := range height {
		base := y * stride
		sum := 0
		for i := range min(r, width) {
			sum += int(src[base+i*step])
		}
		for x := range width {
			if x+r < width {
				sum += int(src[base+(x+r)*step])
			}
			edges := 0
			if x > r {
				edges = int(src[base+(x-r-1)*step])
				sum -= edges
			}
			if x+r+1 < width {
				edges += int(src[base+(x+r+1)*step])
			}
			dst[base+x*step] = byte((float64(sum)+float64(edges)*k.edge)*scale + .5)
		}
	}
}

func (k Kernel) convolve(dst, src []byte, width, height, step, stride int) {
	for y := range height {
		for x := range width {
			i := y*stride + x*step
			sum := float64(src[i]) * k.small[0]
			for d := 1; d < len(k.small); d++ {
				if x >= d {
					sum += float64(src[i-d*step]) * k.small[d]
				}
				if x+d < width {
					sum += float64(src[i+d*step]) * k.small[d]
				}
			}
			dst[i] = byte(sum + .5)
		}
	}
}
