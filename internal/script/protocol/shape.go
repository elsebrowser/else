package protocol

import "image"

// MaxShape is how many pixels of a shape are sent. A larger one is sampled.
const MaxShape = 256 << 10

// Shape is how opaque each pixel is in a picture that shape-outside names, so
// that text is measured around it as it is shown.
type Shape struct {
	Width, Height int
	Alpha         []byte
}

func NewShape(img image.Image) *Shape {
	from := img.Bounds()
	step := 1
	for ((from.Dx()+step-1)/step)*((from.Dy()+step-1)/step) > MaxShape {
		step++
	}
	s := &Shape{Width: (from.Dx() + step - 1) / step, Height: (from.Dy() + step - 1) / step}
	s.Alpha = make([]byte, 0, s.Width*s.Height)
	for y := from.Min.Y; y < from.Max.Y; y += step {
		for x := from.Min.X; x < from.Max.X; x += step {
			_, _, _, a := img.At(x, y).RGBA()
			s.Alpha = append(s.Alpha, byte(a>>8))
		}
	}
	return s
}

// Image returns nil if the shape is not whole.
func (s *Shape) Image() image.Image {
	if s == nil || s.Width < 1 || s.Height < 1 || s.Width > MaxShape || s.Height > MaxShape || s.Width*s.Height != len(s.Alpha) {
		return nil
	}
	return &image.Alpha{Pix: s.Alpha, Stride: s.Width, Rect: image.Rect(0, 0, s.Width, s.Height)}
}
