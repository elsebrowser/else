package engine

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/png"
	"math"
	"net/url"
	"sort"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/render/svg"
	"github.com/hajimehoshi/ekuma"
	"golang.org/x/net/html"
)

type canvasBitmap struct {
	*image.RGBA
	encoded string
	// It shows a picture from another origin, so no script may read it.
	tainted bool
}

// Encode once per changed bitmap, even when several frames share it.
func (b *canvasBitmap) encode() string {
	if b.encoded == "" {
		var buf bytes.Buffer
		if png.Encode(&buf, b.RGBA) == nil {
			b.encoded = base64.StdEncoding.EncodeToString(buf.Bytes())
		}
	}
	return b.encoded
}

func (d *dom) remainingPixels() int {
	remaining := content.MaxImagePixels
	for _, other := range d.canvases {
		remaining -= len(other.Pix) / 4
	}
	return remaining
}

func (d *dom) bitmap(n *html.Node, size image.Point) *canvasBitmap {
	if b := d.canvases[n]; b != nil && b.Rect.Size() == size {
		return b
	}
	if !content.Fits(size, d.remainingPixels()) {
		return nil
	}
	if d.canvases == nil {
		d.canvases = make(map[*html.Node]*canvasBitmap)
	}
	b := &canvasBitmap{RGBA: image.NewRGBA(image.Rectangle{Max: size})}
	d.canvases[n] = b
	return b
}

func decodeBitmap(data []byte, budget int, turn bool) *image.RGBA {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !content.Fits(image.Pt(cfg.Width, cfg.Height), budget) {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	if turn {
		img = content.Turn(img, content.Orientation(data, "image/"+format))
	}
	if rgba, ok := img.(*image.RGBA); ok && rgba.Rect.Min == (image.Point{}) {
		return rgba
	}
	rgba := image.NewRGBA(image.Rectangle{Max: img.Bounds().Size()})
	draw.Draw(rgba, rgba.Rect, img, img.Bounds().Min, draw.Src)
	return rgba
}

func (d *dom) decodeCanvas(n *html.Node, length int, input ekuma.Value) any {
	if length <= 0 || length > 4*content.MaxImagePixels {
		return nil
	}
	data := make([]byte, length)
	if ekuma.CopyBytesToGo(data, input) != length {
		return nil
	}
	img := decodeBitmap(data, d.remainingPixels(), true)
	if img == nil {
		return nil
	}
	if d.canvases == nil {
		d.canvases = make(map[*html.Node]*canvasBitmap)
	}
	d.canvases[n] = &canvasBitmap{RGBA: img}
	return []any{img.Rect.Dx(), img.Rect.Dy()}
}

func (d *dom) readCanvas(n *html.Node, raw string, output ekuma.Value) bool {
	var rect [4]int
	if json.Unmarshal([]byte(raw), &rect) != nil || !content.Fits(image.Pt(rect[2], rect[3]), content.MaxImagePixels) {
		return false
	}
	b := d.canvases[n]
	if b == nil {
		return true
	}
	if b.tainted {
		return false
	}
	// getImageData returns unpremultiplied pixels, with transparent black
	// outside the canvas, independently of the drawing transform.
	data := image.NewNRGBA(image.Rect(0, 0, rect[2], rect[3]))
	draw.Draw(data, data.Rect, b.RGBA, image.Pt(rect[0], rect[1]), draw.Src)
	return ekuma.CopyBytesToJS(output, data.Pix) == len(data.Pix)
}

// sourceBitmap also reports whether scripts may read the pixels.
func (d *dom) sourceBitmap(id int, turn, unturned bool) (*image.RGBA, bool) {
	if id <= 0 || id >= len(d.nodes) {
		return nil, false
	}
	n := d.nodes[id]
	if b := d.canvases[n]; b != nil {
		return b.RGBA, !b.tainted
	}
	src := d.blobImages[n]
	if src == "" {
		src = d.imageSource(n)
	}
	doc := d.window.CanvasSources[d.imageKey(src)]
	if u, err := url.Parse(src); err == nil && u.Scheme == "data" {
		if doc = content.InlineImage(u); doc != nil {
			doc.Readable = true
		}
	}
	if doc != nil {
		readable := d.mayRead(n, doc)
		budget := d.remainingPixels()
		if doc.MediaType == "image/svg+xml" {
			rgba, _ := svg.Decode(doc.Body, &budget, content.MaxImagePixels).(*image.RGBA)
			return rgba, readable
		}
		// Its size is that of the turned picture, so one on its side stays turned.
		if o := content.Orientation(doc.Body, doc.MediaType); !turn && readable && o > 1 && o < 5 {
			c, _, err := d.computed(n, "")
			turn = !unturned && (err != nil || !c.Unturned)
		} else {
			turn = true
		}
		return decodeBitmap(doc.Body, budget, turn), readable
	}
	return nil, false
}

// mayRead is whether scripts may learn what an element's picture shows.
func (d *dom) mayRead(n *html.Node, doc *content.Document) bool {
	_, asked := state.Attr(n, "crossorigin")
	return doc.Readable || asked && doc.Shared
}

// sniffed gives a picture in a data URL its type, which a page need not say.
func sniffed(src string) string {
	_, text, _ := strings.Cut(src, ",")
	head, _ := base64.StdEncoding.DecodeString(text[:min(len(text), 64)&^3])
	// Match only the image signatures. Importing net/http for MIME
	// detection would link the HTTP client and TLS into the worker.
	var media string
	switch {
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		media = "image/png"
	case bytes.HasPrefix(head, []byte("\xff\xd8\xff")):
		media = "image/jpeg"
	case bytes.HasPrefix(head, []byte("GIF87a")), bytes.HasPrefix(head, []byte("GIF89a")):
		media = "image/gif"
	case len(head) >= 14 && string(head[:4]) == "RIFF" && string(head[8:14]) == "WEBPVP":
		media = "image/webp"
	case bytes.HasPrefix(head, []byte("BM")):
		media = "image/bmp"
	case bytes.HasPrefix(head, []byte("\x00\x00\x01\x00")), bytes.HasPrefix(head, []byte("\x00\x00\x02\x00")):
		media = "image/x-icon"
	default:
		return src
	}
	return "data:" + media + ";base64," + text
}

type canvasDraw struct {
	Source         int
	SX, SY, SW, SH float64
	Smooth         bool
	Turn, Unturned bool // whatever its own image-orientation says
	// A pattern has the matrix from the canvas to its picture, and whether
	// that repeats each way.
	Pattern *[6]float64
	Repeat  [2]bool
}

type canvasStroke struct {
	X, Y, W, H, Half float64
	Join             string
	inverse          [6]float64
}

// Each clip is the union of the transformed rectangles in a path.
type canvasGradient struct {
	Line    [4]float64
	Inverse [6]float64
	Stops   []struct {
		Offset float64
		Color  string
		ink    color.NRGBA
	}
}

// Sample in user space. Canvas interpolates unpremultiplied sRGB
// components, including the colours of fully transparent stops.
func (g *canvasGradient) at(i, j int) color.RGBA {
	m, l := g.Inverse, g.Line
	x, y := float64(i)+.5, float64(j)+.5
	u, v := x*m[0]+y*m[2]+m[4]-l[0], x*m[1]+y*m[3]+m[5]-l[1]
	dx, dy := l[2]-l[0], l[3]-l[1]
	t := (u*dx + v*dy) / (dx*dx + dy*dy)
	stops := g.Stops
	k := sort.Search(len(stops), func(k int) bool { return stops[k].Offset > t })
	a, b := stops[max(0, k-1)], stops[min(k, len(stops)-1)]
	f := 0.
	if b.Offset > a.Offset {
		f = (t - a.Offset) / (b.Offset - a.Offset)
	}
	mix := func(a, b uint8) float64 { return float64(a)*(1-f) + float64(b)*f }
	alpha := mix(a.ink.A, b.ink.A)
	channel := func(a, b uint8) uint8 { return uint8(mix(a, b)*alpha/255 + .5) }
	return color.RGBA{channel(a.ink.R, b.ink.R), channel(a.ink.G, b.ink.G), channel(a.ink.B, b.ink.B), uint8(alpha + .5)}
}

// Successive clips intersect. The matrices map back into a unit square.
type canvasState struct {
	Gradient  *canvasGradient
	Clips     [][][6]float64
	Stroke    *canvasStroke
	Alpha     float64
	Operation string
}

func (s canvasState) contains(x, y int) bool {
	a, b := float64(x)+.5, float64(y)+.5
	if stroke := s.Stroke; stroke != nil {
		m := stroke.inverse
		x, y := m[0]*a+m[2]*b+m[4]-stroke.X, m[1]*a+m[3]*b+m[5]-stroke.Y
		h := stroke.Half
		if x >= h && x < stroke.W-h && y >= h && y < stroke.H-h {
			return false
		}
		dx, dy := max(-x, x-stroke.W, 0), max(-y, y-stroke.H, 0)
		if stroke.Join == "round" && dx*dx+dy*dy > h*h || stroke.Join == "bevel" && dx+dy > h {
			return false
		}
	}
	for _, path := range s.Clips {
		hit := false
		for _, m := range path {
			u, v := m[0]*a+m[2]*b+m[4], m[1]*a+m[3]*b+m[5]
			if u >= 0 && u < 1 && v >= 0 && v < 1 {
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	return true
}

func (s canvasState) put(dst *image.RGBA, i, j int, c color.RGBA) {
	if !s.contains(i, j) {
		return
	}
	if s.Operation == "clear" {
		dst.SetRGBA(i, j, color.RGBA{})
		return
	}
	if c.A == 255 && s.Alpha == 1 && s.Operation == "source-over" {
		dst.SetRGBA(i, j, c)
		return
	}
	d := dst.RGBAAt(i, j)
	a, b := s.Alpha, 1-s.Alpha*float64(c.A)/255
	switch s.Operation {
	case "destination-over":
		a, b = s.Alpha*(1-float64(d.A)/255), 1
	case "source-in":
		a, b = s.Alpha*float64(d.A)/255, 0
	}
	blend := func(p, q uint8) uint8 { return uint8(float64(p)*a + float64(q)*b + .5) }
	dst.SetRGBA(i, j, color.RGBA{blend(c.R, d.R), blend(c.G, d.G), blend(c.B, d.B), blend(c.A, d.A)})
}

func (d *dom) canvas(n *html.Node, style, raw string) any {
	var r struct {
		Width, Height int
		X, Y, W, H    float64
		Transform     *[6]float64
		Image         *canvasDraw
		State         canvasState
	}
	c, valid := colour.Parse(style)
	if raw == "" {
		return valid
	}
	if !valid && style != "clear" && style != "png" && style != "image" || json.Unmarshal([]byte(raw), &r) != nil {
		return nil
	}
	size := image.Pt(r.Width, r.Height)
	if size.X <= 0 || size.Y <= 0 || !content.Fits(size, content.MaxImagePixels) {
		return nil
	}
	b := d.bitmap(n, size)
	if b == nil {
		return nil
	}
	if style == "png" {
		if b.tainted {
			return nil
		}
		return b.encode()
	}
	// Sample at pixel centers, including the leading edge only.
	clip := func(v float64, maxVal int) int { return int(math.Ceil(max(0, min(v, float64(maxVal))) - 0.5)) }
	m := [6]float64{1, 0, 0, 1, 0, 0}
	if r.Transform != nil {
		m = *r.Transform
	}
	if stroke := r.State.Stroke; stroke != nil {
		det := m[0]*m[3] - m[1]*m[2]
		if det == 0 {
			return nil
		}
		stroke.inverse = [6]float64{m[3] / det, -m[1] / det, -m[2] / det, m[0] / det, (m[2]*m[5] - m[3]*m[4]) / det, (m[1]*m[4] - m[0]*m[5]) / det}
	}
	x, y := m[0]*r.X+m[2]*r.Y+m[4], m[1]*r.X+m[3]*r.Y+m[5]
	dx, dy := m[0]*r.W, m[1]*r.W
	ex, ey := m[2]*r.H, m[3]*r.H
	op := draw.Over
	if style == "clear" {
		op = draw.Src
	}
	gradient := r.State.Gradient
	if gradient != nil {
		l := gradient.Line
		if len(gradient.Stops) == 0 || l[0] == l[2] && l[1] == l[3] {
			return nil
		}
		stops := gradient.Stops
		for i := range stops {
			_, stops[i].ink, _ = colour.ParseWritten(stops[i].Color)
		}
		sort.SliceStable(stops, func(i, j int) bool { return stops[i].Offset < stops[j].Offset })
	}
	src := image.NewUniform(c)
	dst := b.RGBA
	if style == "clear" {
		r.State.Operation = "clear"
	}
	// A source-in operation also clears the clipped pixels outside the mark.
	composite := r.State
	if composite.Operation == "source-in" {
		dst = image.NewRGBA(b.Rect)
		r.State = canvasState{Alpha: 1, Operation: "source-over", Stroke: composite.Stroke}
		composite.Stroke = nil
	}
	fill := func(rect image.Rectangle) {
		if gradient == nil && r.State.Stroke == nil && len(r.State.Clips) == 0 && (style == "clear" || r.State.Alpha == 1 && r.State.Operation == "source-over") {
			draw.Draw(dst, rect, src, image.Point{}, op)
			return
		}
		for j := rect.Min.Y; j < rect.Max.Y; j++ {
			for i := rect.Min.X; i < rect.Max.X; i++ {
				if gradient != nil {
					c = gradient.at(i, j)
				}
				r.State.put(dst, i, j, c)
			}
		}
	}
	if r.Image != nil {
		img, readable := d.sourceBitmap(r.Image.Source, r.Image.Turn, r.Image.Unturned)
		if img == nil {
			return nil
		}
		b.tainted = b.tainted || !readable
		if img == b.RGBA { // An overlapping self-copy reads the original pixels.
			snapshot := *img
			snapshot.Pix = bytes.Clone(img.Pix)
			img = &snapshot
		}
		r.Image.paint(dst, img, r.State, x, y, dx, dy, ex, ey)
	} else if dy == 0 && ex == 0 {
		rect := image.Rect(clip(x, size.X), clip(y, size.Y), clip(x+dx, size.X), clip(y+ey, size.Y))
		fill(rect)
	} else {
		// A transformed rectangle is convex. Each scanline intersects
		// at most two non-horizontal edges, even under reflection.
		xs := [...]float64{x, x + dx, x + dx + ex, x + ex, x}
		ys := [...]float64{y, y + dy, y + dy + ey, y + ey, y}
		top := clip(min(ys[0], ys[1], ys[2], ys[3]), size.Y)
		bottom := clip(max(ys[0], ys[1], ys[2], ys[3]), size.Y)
		for row := top; row < bottom; row++ {
			mid := float64(row) + 0.5
			left, right := size.X, 0
			for i := 0; i < 4; i++ {
				if (ys[i] > mid) == (ys[i+1] > mid) {
					continue
				}
				t := (mid - ys[i]) / (ys[i+1] - ys[i])
				edge := clip(xs[i]+t*(xs[i+1]-xs[i]), size.X)
				left, right = min(left, edge), max(right, edge)
			}
			if left < right {
				fill(image.Rect(left, row, right, row+1))
			}
		}
	}
	if dst != b.RGBA {
		for y := range size.Y {
			for x := range size.X {
				composite.put(b.RGBA, x, y, dst.RGBAAt(x, y))
			}
		}
	}
	b.encoded = ""
	d.unplace()
	return nil
}

// Invert the transformed destination parallelogram at each pixel center.
// Keeping the source bounds check after mapping clips both rectangles together.
func (r canvasDraw) paint(dst, src *image.RGBA, state canvasState, x, y, dx, dy, ex, ey float64) {
	det := dx*ey - dy*ex
	if det == 0 || state.Alpha == 0 || math.IsNaN(det) || math.IsInf(det, 0) {
		return
	}
	bounds := image.Rect(int(math.Floor(max(0, min(x, x+dx, x+ex, x+dx+ex)))), int(math.Floor(max(0, min(y, y+dy, y+ey, y+dy+ey)))),
		int(math.Ceil(min(float64(dst.Rect.Max.X), max(x, x+dx, x+ex, x+dx+ex)))), int(math.Ceil(min(float64(dst.Rect.Max.Y), max(y, y+dy, y+ey, y+dy+ey))))).Intersect(dst.Rect)
	for j := bounds.Min.Y; j < bounds.Max.Y; j++ {
		for i := bounds.Min.X; i < bounds.Max.X; i++ {
			a, b := float64(i)+.5-x, float64(j)+.5-y
			u, v := (a*ey-b*ex)/det, (b*dx-a*dy)/det
			if !(u >= 0 && u < 1 && v >= 0 && v < 1) {
				continue
			}
			sx, sy := r.SX+u*r.SW, r.SY+v*r.SH
			if m := r.Pattern; m != nil {
				a, b := float64(i)+.5, float64(j)+.5
				sx, sy = m[0]*a+m[2]*b+m[4], m[1]*a+m[3]*b+m[5]
				if w := float64(src.Rect.Max.X); r.Repeat[0] {
					sx -= w * math.Floor(sx/w)
				}
				if h := float64(src.Rect.Max.Y); r.Repeat[1] {
					sy -= h * math.Floor(sy/h)
				}
			}
			if !(sx >= 0 && sy >= 0 && sx < float64(src.Rect.Max.X) && sy < float64(src.Rect.Max.Y)) {
				continue
			}
			c := src.RGBAAt(int(sx), int(sy))
			if r.Smooth {
				c = sampleBitmap(src, sx-.5, sy-.5)
			}
			state.put(dst, i, j, c)
		}
	}
}

func sampleBitmap(src *image.RGBA, x, y float64) color.RGBA {
	x, y = max(x, 0), max(y, 0)
	i, j := int(x), int(y)
	a := src.RGBAAt(i, j)
	x -= float64(i)
	y -= float64(j)
	if x == 0 && y == 0 {
		return a
	}
	k, l := min(i+1, src.Rect.Max.X-1), min(j+1, src.Rect.Max.Y-1)
	b, c, d := src.RGBAAt(k, j), src.RGBAAt(i, l), src.RGBAAt(k, l)
	mix := func(a, b, c, d byte) byte {
		return byte((float64(a)*(1-x)+float64(b)*x)*(1-y) + (float64(c)*(1-x)+float64(d)*x)*y + .5)
	}
	return color.RGBA{mix(a.R, b.R, c.R, d.R), mix(a.G, b.G, c.G, d.G), mix(a.B, b.B, c.B, d.B), mix(a.A, b.A, c.A, d.A)}
}
