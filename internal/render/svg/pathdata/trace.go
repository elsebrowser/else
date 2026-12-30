package pathdata

// Trace returns the lines of a path in the syntax of SVG, with its curves as
// short straight lines. It returns nil for a path that is not valid.
func Trace(d string) [][][2]float64 { return trace(d, 1, false) }

// Motion includes explicit closing edges in the distance travelled.
func Motion(d string) [][][2]float64 { return trace(d, 1, true) }

// TraceFine scales the path before flattening to preserve detail.
func TraceFine(d string, by float64) [][][2]float64 { return trace(d, by, false) }

func trace(d string, by float64, motion bool) [][][2]float64 {
	budget := 24000
	t := tracer{work: &budget, motion: motion}
	p := Pen{Scale: by, Point: func(x, y float64) (float64, float64) { return x * by, y * by }}
	if !p.Draw(&t, d, &budget, false) || budget < 0 {
		return nil
	}
	if by != 1 {
		for _, line := range t.lines {
			for i := range line {
				line[i][0] /= by
				line[i][1] /= by
			}
		}
	}
	return t.lines
}

type tracer struct {
	motion bool
	lines  [][][2]float64
	work   *int
}

func (t *tracer) last() [2]float64 {
	line := t.lines[len(t.lines)-1]
	return line[len(line)-1]
}
func (t *tracer) MoveTo(x, y float32) {
	t.lines = append(t.lines, [][2]float64{{float64(x), float64(y)}})
}

// ClosePath includes the closing edge in distances measured along a motion path.
func (t *tracer) ClosePath() {
	if len(t.lines) > 0 {
		p := t.lines[len(t.lines)-1][0]
		if t.motion {
			t.LineTo(float32(p[0]), float32(p[1]))
		} else {
			t.MoveTo(float32(p[0]), float32(p[1]))
		}
	}
}
func (t *tracer) LineTo(x, y float32) {
	i := len(t.lines) - 1
	t.lines[i] = append(t.lines[i], [2]float64{float64(x), float64(y)})
}
func (t *tracer) QuadTo(a, b, x, y float32) {
	p := t.last()
	px, py := float32(p[0]), float32(p[1])
	t.CubeTo((px+2*a)/3, (py+2*b)/3, (x+2*a)/3, (y+2*b)/3, x, y)
}
func (t *tracer) CubeTo(a, b, c, d, x, y float32) {
	p := t.last()
	Flatten(float32(p[0]), float32(p[1]), a, b, c, d, x, y, t.work, t.LineTo)
}
