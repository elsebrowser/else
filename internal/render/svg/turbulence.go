package svg

import (
	"image"
	"image/color"
	"math"
	"strconv"

	"github.com/elsebrowser/else/internal/dom/state"
	"golang.org/x/net/html"
)

// The SVG turbulence lattice has one permutation and four independent
// tables of unit vectors, generated in RGBA order.
type lattice struct {
	perm      [256]int
	gradients [4][256]vec
}

func noiseLattice(seed int64) *lattice {
	if seed <= 0 {
		seed = 1 - seed%2147483646
	}
	seed = min(seed, 2147483646)
	next := func() int { seed = seed * 16807 % 2147483647; return int(seed) }
	l := new(lattice)
	for channel := range 4 {
		for i := range 256 {
			l.perm[i] = i
			x, y := float64(next()%512-256), float64(next()%512-256)
			if length := math.Hypot(x, y); length != 0 {
				l.gradients[channel][i] = vec{x / length, y / length}
			}
		}
	}
	for i := 255; i > 0; i-- {
		j := next() % 256
		l.perm[i], l.perm[j] = l.perm[j], l.perm[i]
	}
	return l
}

func (l *lattice) sample(channel int, x, y float64) float64 {
	ix, iy := math.Floor(x), math.Floor(y)
	x -= ix
	y -= iy
	dot := func(dx, dy int) float64 {
		i := l.perm[(int(ix)+dx)&255]
		g := l.gradients[channel][l.perm[(i+int(iy)+dy)&255]]
		return g[0]*(x-float64(dx)) + g[1]*(y-float64(dy))
	}
	sx, sy := x*x*(3-2*x), y*y*(3-2*y)
	return (1-sy)*((1-sx)*dot(0, 0)+sx*dot(1, 0)) + sy*((1-sx)*dot(0, 1)+sx*dot(1, 1))
}

// Turbulence produces an SVG filter image in local user coordinates.
// Keep values unpremultiplied through the optional transfer primitive.
func Turbulence(n, transfer *html.Node, area image.Rectangle, work *int) *image.RGBA {
	attr := func(node *html.Node, key string) string { v, _ := state.Attr(node, key); return v }
	if area.Empty() || attr(n, "stitchTiles") == "stitch" {
		return nil
	}
	octaves, err := strconv.Atoi(attr(n, "numOctaves"))
	if err != nil || octaves < 1 {
		octaves = 1
	}
	if octaves > 32 || area.Dx() > *work/area.Dy()/octaves/4 {
		return nil
	}
	*work -= area.Dx() * area.Dy() * 4 * octaves
	frequencies, _ := numbers(attr(n, "baseFrequency"), 2)
	var fx, fy float64
	if len(frequencies) > 0 && frequencies[0] >= 0 && frequencies[len(frequencies)-1] >= 0 {
		fx, fy = frequencies[0], frequencies[len(frequencies)-1]
	}
	var matrix []float64
	var tables [4][]float64
	if transfer != nil {
		if input := attr(transfer, "in"); input != "" && input != attr(n, "result") {
			return nil
		}
		switch transfer.Data {
		case "feColorMatrix":
			if kind := attr(transfer, "type"); kind != "" && kind != "matrix" {
				return nil
			}
			matrix, _ = numbers(attr(transfer, "values"), 20)
			if len(matrix) != 20 {
				return nil
			}
		case "feComponentTransfer":
			for child := range transfer.ChildNodes() {
				if child.Type != html.ElementNode {
					continue
				}
				index, ok := map[string]int{"feFuncR": 0, "feFuncG": 1, "feFuncB": 2, "feFuncA": 3}[child.Data]
				if !ok || attr(child, "type") != "discrete" {
					return nil
				}
				tables[index], _ = numbers(attr(child, "tableValues"), 256)
			}
		default:
			return nil
		}
	}
	seed, _ := strconv.ParseFloat(attr(n, "seed"), 64)
	l := noiseLattice(int64(seed))
	fractal := attr(n, "type") == "fractalNoise"
	img := image.NewRGBA(image.Rectangle{Max: area.Size()})
	for y := range area.Dy() {
		for x := range area.Dx() {
			var rgba [4]float64
			for i := range rgba {
				sum := 0.
				step := 1.
				for range octaves {
					value := l.sample(i, (float64(x+area.Min.X)+.5)*fx*step, (float64(y+area.Min.Y)+.5)*fy*step)
					if !fractal {
						value = math.Abs(value)
					}
					sum += value / step
					step *= 2
				}
				if fractal {
					sum = .5 + .5*sum
				}
				rgba[i] = min(1, max(0, sum))
			}
			var out [4]uint8
			for i, v := range rgba {
				if len(matrix) > 0 {
					row := matrix[i*5:]
					v = row[4]
					for j, c := range rgba {
						v += c * row[j]
					}
				} else if t := tables[i]; len(t) > 0 {
					v = t[min(len(t)-1, int(v*float64(len(t))))]
				}
				out[i] = uint8(math.Round(min(1, max(0, v)) * 255))
			}
			img.Set(x, y, color.NRGBA{out[0], out[1], out[2], out[3]})
		}
	}
	return img
}
