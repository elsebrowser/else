package layout

import (
	"image"
	"strings"

	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/typography"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/net/html"
)

// TextSample describes a visible text fragment in CSS pixels. The bounds
// represent layout geometry, not the tight bounding box of the ink.
type TextSample struct {
	Text, Family, Face, CSSFamily                                  string
	Weight, FaceWeight                                             int
	X, Y, Width, Height, Baseline, Size, LineHeight, LetterSpacing float64
	Element                                                        string
	Group                                                          int
}

// TextSamples reads the retained display list without requesting resources
// or running a second layout. Keep inspection bounded even for tiny text.
func (p *Prepared) TextSamples(list *paint.List, viewport image.Rectangle) []TextSample {
	if list == nil {
		return nil
	}
	var rows []TextSample
	groups := map[*html.Node]int{}
	faces := typography.Faces{}
	defer faces.Close()
	names := map[*typography.WebFont]string{}
	for key, entries := range p.Fonts {
		for _, e := range entries {
			if old := names[e.Font]; old == "" || key.Family < old {
				names[e.Font] = key.Family
			}
		}
	}
	for _, layer := range []*paint.List{list, list.Fixed} {
		if layer == nil {
			continue
		}
		for _, c := range layer.Commands {
			if len(rows) >= 1500 {
				return rows
			}
			if c.Node == nil || c.Transform != nil || len(c.Text) > 512 || strings.TrimSpace(c.Text) == "" {
				continue
			}
			box := c.Bounds.Intersect(viewport)
			if c.Clip != nil {
				box = box.Intersect(*c.Clip)
			}
			if box.Empty() {
				continue
			}
			n := c.Node
			if n.Type == html.TextNode {
				n = n.Parent
			}
			if n == nil {
				continue
			}
			if _, ok := groups[n]; !ok {
				groups[n] = len(groups) + 1
			}
			css := p.Styles[n]
			if len(css.Families) > 1024 || len(n.Data) > 128 {
				continue
			}
			s := c.FontStyle()
			family, face := names[s.Web], ""
			if s.Web == nil {
				family = "Go"
				if s.Mono {
					family = "Go Mono"
				}
			} else if f := s.Web.Static; f != nil {
				if name, err := f.Name(nil, sfnt.NameIDFamily); err == nil {
					family = name
				}
				face, _ = f.Name(nil, sfnt.NameIDPostScript)
			}
			_, w := faces.Measure(s, c.Shown())
			w = faces.PlacementWidth(s, c.Shown(), w)
			line := css.Line.CSSPixels(s.Size)
			if !css.Line.Set {
				a, b := faces.Line(s)
				line = float64(a + b)
			}
			rows = append(rows, TextSample{
				Text: c.Text, Element: n.Data, Group: groups[n],
				Family: family, Face: face, CSSFamily: css.Families,
				Weight: css.Weight, FaceWeight: s.WebWeight,
				Size: s.Size, LineHeight: line, LetterSpacing: s.LetterSpacing,
				X: float64(c.Dot.X) / 64, Y: float64(c.Bounds.Min.Y),
				Width: float64(w) / 64, Height: float64(c.Bounds.Dy()),
				Baseline: float64(c.Dot.Y) / 64,
			})
		}
	}
	return rows
}
