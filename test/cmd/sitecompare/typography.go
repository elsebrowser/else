package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"image"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/test/pixeldiff"
)

//go:embed typography.html
var typeHTML string

type wordPair struct {
	Left, Right                        int
	Box                                image.Rectangle
	Pixels, Changed, Remaining, DX, DY int
}

type typeStats struct {
	Matched, Left, Right, Known, Same, DriftPixels, Pixels, Changed, Remaining int
	X, Baseline, Width, Drift                                                  float64
}

type typeReport struct {
	URL, ElsePNG, ChromePNG, JSON string
	Scale                         int
	Else, Chrome                  []layout.TextSample
	Pairs                         []wordPair
	Stats                         typeStats
}

// Prefer the nearest same-tag occurrence. Reserve exact matches first so
// a missing repeated label cannot shift all later matches by one.
func matchWords(a, b []layout.TextSample) []wordPair {
	byText := map[string][]int{}
	for j, w := range b {
		byText[w.Text] = append(byText[w.Text], j)
	}
	used := make([]bool, len(b))
	paired := make([]bool, len(a))
	pairs := []wordPair{}
	for _, limit := range []float64{0, 1, 6, 16, math.Inf(1)} {
		for i, w := range a {
			if paired[i] {
				continue
			}
			best, d := -1, min(limit, max(32, 2*w.Size))
			for _, j := range byText[w.Text] {
				if used[j] {
					continue
				}
				v := b[j]
				dist := math.Hypot(w.X-v.X, w.Baseline-v.Baseline)
				if w.Element != v.Element {
					dist += 5
				}
				if dist <= d {
					best, d = j, dist
				}
			}
			if best >= 0 {
				paired[i], used[best] = true, true
				pairs = append(pairs, wordPair{Left: i, Right: best})
			}
		}
	}
	return pairs
}

func rgbaCopy(src image.Image) *image.RGBA {
	dst := image.NewRGBA(src.Bounds())
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Src)
	return dst
}

// Count each screen pixel only once, even for overlapping inline boxes.
// Shifts are independent diagnostics and never change the scored images.
func measurePair(p *wordPair, w layout.TextSample, scale int, a, b *image.RGBA, seen *image.Alpha) {
	s := float64(scale)
	box := image.Rect(int(math.Floor(w.X*s)), int(math.Floor(w.Y*s)), int(math.Ceil((w.X+w.Width)*s)), int(math.Ceil((w.Y+w.Height)*s))).Intersect(b.Bounds())
	p.Box = box
	if box.Empty() {
		return
	}
	var offsets []int
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			if seen.AlphaAt(x, y).A != 0 {
				continue
			}
			seen.Pix[seen.PixOffset(x, y)] = 255
			offsets = append(offsets, b.PixOffset(x, y))
		}
	}
	p.Pixels = len(offsets)
	count := func(dx, dy int) int {
		delta := dy*a.Stride + 4*dx
		n := 0
		for _, i := range offsets {
			for k := range 3 {
				d := int(a.Pix[i+delta+k]) - int(b.Pix[i+k])
				if d > pixeldiff.Tolerance || d < -pixeldiff.Tolerance {
					n++
					break
				}
			}
		}
		return n
	}
	p.Changed = count(0, 0)
	p.Remaining = p.Changed
	radius := 3 * scale
	for dy := -radius; dy <= radius && p.Remaining > 0; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			if !box.Add(image.Pt(dx, dy)).In(a.Bounds()) {
				continue
			}
			n := count(dx, dy)
			if n < p.Remaining || n == p.Remaining && dx*dx+dy*dy < p.DX*p.DX+p.DY*p.DY {
				p.Remaining, p.DX, p.DY = n, dx, dy
			}
		}
	}
}

func writeTypography(dir, prefix string, r *result, a, b, ref image.Image, left, right []layout.TextSample) (string, error) {
	if a.Bounds() != b.Bounds() || ref.Bounds() != b.Bounds() {
		return "", fmt.Errorf("inconsistent typography viewports")
	}
	t := typeReport{URL: r.URL, Scale: r.Scale, ElsePNG: r.Else.File, ChromePNG: r.Chrome.File, JSON: prefix + "type.json", Else: left, Chrome: right, Pairs: matchWords(left, right)}
	s := &t.Stats
	s.Matched, s.Left, s.Right = len(t.Pairs), len(left), len(right)
	s.Drift = pixeldiff.Percent(b, ref, nil)
	seen := image.NewAlpha(b.Bounds())
	aa, bb := rgbaCopy(a), rgbaCopy(b)
	for i := range t.Pairs {
		p := &t.Pairs[i]
		u, v := left[p.Left], right[p.Right]
		if u.Face != "" && v.Face != "" && !strings.Contains(v.Face, ",") {
			s.Known++
			if u.Face == v.Face {
				s.Same++
			}
		}
		s.X += math.Abs(u.X - v.X)
		s.Baseline += math.Abs(u.Baseline - v.Baseline)
		s.Width += math.Abs(u.Width - v.Width)
		measurePair(p, v, r.Scale, aa, bb, seen)
		s.Changed += p.Changed
		s.Remaining += p.Remaining
		s.Pixels += p.Pixels
	}
	if s.Drift > 0 {
		for i, alpha := range seen.Pix {
			if alpha != 0 {
				x, y := i%seen.Stride, i/seen.Stride
				r, g, bl := pixeldiff.RGB(b, x, y)
				u, v, w := pixeldiff.RGB(ref, x, y)
				if pixeldiff.ChannelsChanged(r, g, bl, u, v, w) {
					s.DriftPixels++
				}
			}
		}
	}
	n := float64(max(1, s.Matched))
	s.X /= n
	s.Width /= n
	s.Baseline /= n
	sort.SliceStable(t.Pairs, func(i, j int) bool { return t.Pairs[i].Changed > t.Pairs[j].Changed })
	data, err := json.Marshal(t)
	if err != nil {
		return "", err
	}
	if err = os.WriteFile(filepath.Join(dir, t.JSON), data, 0600); err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err = template.Must(template.New("type").Funcs(templateFuncs).Parse(typeHTML)).Execute(&buf, t); err != nil {
		return "", err
	}
	name := prefix + "type.html"
	r.stats = s
	return name, os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0600)
}

func ratio(n, d int) string {
	if d == 0 {
		return "—"
	}
	return fmt.Sprintf("%.2f%%", 100*float64(n)/float64(d))
}

func writeTypeIndex(dir string, rows []result) error {
	var b strings.Builder
	b.WriteString("# Offline typography\n\nOpen a viewport to inspect individual words and enlarged screenshots.\n\n| Page | Matched / Else / Chrome | Same face | Mean Δx | Mean Δbaseline | Mean Δwidth | Mismatched pixels in boxes | After alignment | Share of mismatches removed | Chrome drift (page / boxes) |\n|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, r := range rows {
		s := r.stats
		if s == nil {
			fmt.Fprintf(&b, "| %s %d | unavailable | — | — | — | — | — | — | — | — |\n", r.URL, r.Width)
			continue
		}
		fmt.Fprintf(&b, "| [%s %d×%d](%s) | %d / %d / %d | %s (%d/%d) | %.2f | %.2f | %.2f | %s | %s | %s | %.3f%% / %d px |\n", r.URL, r.Width, r.Height, r.Typography, s.Matched, s.Left, s.Right, ratio(s.Same, s.Known), s.Same, s.Known, s.X, s.Baseline, s.Width, ratio(s.Changed, s.Pixels), ratio(s.Remaining, s.Pixels), ratio(s.Changed-s.Remaining, s.Changed), s.Drift, s.DriftPixels)
	}
	b.WriteString(`
Distances are absolute CSS pixels. Chrome baselines are estimates from Range bounds and canvas ascent. Face agreement compares Else’s primary PostScript name with single-face Chrome parent elements. Mixed or unknown faces are excluded.

Matching uses identical text and nearby positions, up to 1,500 samples per engine. Split, transformed and displaced words may be missed. Both mismatch rates count pixels with any RGB channel differing by more than ` + fmt.Sprint(pixeldiff.Tolerance) + ` out of 255, divided by all pixels in the union of matched Chrome word rectangles. The share removed is the fraction of these differences removed by independently shifting each crop up to three CSS pixels per axis at device-pixel precision. Residuals can include spacing, weight, glyph shapes, antialiasing and nearby content.

Chrome drift measures the whole replay screenshot against the archived Chrome image and counts drift pixels within matched word boxes. This diagnostic does not update the comparison table.
`)
	return os.WriteFile(filepath.Join(dir, "TYPOGRAPHY.md"), []byte(b.String()), 0600)
}
