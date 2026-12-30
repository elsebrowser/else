package box

import (
	"image"
	"math"
	"strconv"
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/svg"
	"golang.org/x/net/html"
)

// A generated filter image replaces the source graphic, even if that graphic
// has no pixels. Its region can be independent of the element's box.
func (p *painter) generatedFilter(n *html.Node, filters []paint.Filter, b image.Rectangle, at spot, backdrop bool) bool {
	f := p.referenceFilter(n, filters)
	if f == nil {
		return false
	}
	var previous, last *html.Node
	for child := range f.ChildNodes() {
		if child.Type == html.ElementNode && strings.HasPrefix(child.Data, "fe") {
			// A backdrop is not origin-clean. When used as the second
			// input of a displacement map it cannot drive sampling, so
			// the primitive returns its first input unchanged.
			if backdrop && child.Data == "feDisplacementMap" && last != nil {
				first, second := attribute(child, "in"), attribute(child, "in2")
				if (first == "" || first == attribute(last, "result")) && (second == "SourceGraphic" || second == "SourceAlpha") {
					continue
				}
			}
			previous, last = last, child
		}
	}
	if last == nil {
		return false
	}
	var transfer *html.Node
	if previous != nil && previous.Data == "feTurbulence" && last.Data != "feTurbulence" && last.Data != "feFlood" {
		transfer, last = last, previous
	}
	if last.Data != "feTurbulence" && last.Data != "feFlood" {
		return false
	}
	margin := image.Pt(int(math.Round(.1*float64(b.Dx()))), int(math.Round(.1*float64(b.Dy()))))
	region := p.filterRegion(f, b, attribute(f, "filterUnits") == "userSpaceOnUse", image.Rectangle{Min: b.Min.Sub(margin), Max: b.Max.Add(margin)})
	region = region.Intersect(p.filterRegion(last, b, attribute(f, "primitiveUnits") != "objectBoundingBox", region))
	if backdrop {
		region = region.Intersect(b)
	}
	if last.Data == "feTurbulence" {
		img := svg.Turbulence(last, transfer, region.Sub(b.Min), &p.noiseWork)
		if img == nil {
			return false
		}
		p.emit(at, paint.Command{Node: n, Bounds: region, Image: img})
	} else {
		source := p.page.Styles[last]
		raw := source.Declared("flood-color")
		if raw == "" {
			raw = attribute(last, "flood-color")
		}
		ink, ok := styles.Colour(raw)
		if !ok {
			ink.A = 255
		}
		if strings.EqualFold(raw, "currentcolor") {
			ink = source.Colour
		}
		alpha := source.Declared("flood-opacity")
		if alpha == "" {
			alpha = attribute(last, "flood-opacity")
		}
		if v, err := strconv.ParseFloat(alpha, 64); err == nil {
			ink = svg.Fade(ink, min(1, max(0, v)))
		}
		if !region.Empty() && ink.A != 0 {
			p.emit(at, paint.Command{Node: n, Bounds: region, Colour: ink})
		}
	}
	if !backdrop {
		// Discard subsequent source paint without suppressing geometry or hits.
		p.groups[n] = &paint.Group{}
	}
	return true
}

func (p *painter) filterRegion(f *html.Node, b image.Rectangle, user bool, defaults image.Rectangle) image.Rectangle {
	axis := func(name string, size, view, def int) int {
		raw := attribute(f, name)
		if raw == "" {
			return def
		}
		base, scale := 1., float64(size)
		if user {
			base, scale = float64(view), 1
		}
		v := styles.SVGLength(f, p.page.Styles[f], p.page.Width, p.page.Height, nil, raw, base)
		return int(math.Round(v * scale))
	}
	start := b.Min.Add(image.Pt(axis("x", b.Dx(), p.page.Width, defaults.Min.X-b.Min.X), axis("y", b.Dy(), p.page.Height, defaults.Min.Y-b.Min.Y)))
	return image.Rectangle{Min: start, Max: start.Add(image.Pt(axis("width", b.Dx(), p.page.Width, defaults.Dx()), axis("height", b.Dy(), p.page.Height, defaults.Dy())))}
}

func (p *painter) referenceFilter(n *html.Node, filters []paint.Filter) *html.Node {
	if len(filters) != 1 || filters[0].Reference == "" {
		return nil
	}
	ref := filters[0]
	if !strings.HasPrefix(ref.Reference, "#") {
		return svg.RemoteFilter(p.backgrounds[styles.ImageSource{Src: ref.Reference, Sheet: ref.Sheet}], ref.Reference)
	}
	if p.filterIDs == nil {
		p.filterIDs = state.SVGByID(p.page.Root, "filter")
	}
	f := p.filterIDs.For(n, ref.Reference[1:], p.page.Root)
	if f == nil {
		return nil
	}
	for a := f.Parent; a != nil; a = a.Parent {
		if p.page.Styles[a].Skipped || p.page.Idle[a] {
			return nil
		}
	}

	return f
}

// Only a linear chain taking the previous result maps to a group filter.
func (p *painter) groupFilters(n *html.Node, filters []paint.Filter) []paint.Filter {
	f := p.referenceFilter(n, filters)
	if f == nil {
		return filters
	}
	var chain []paint.Filter
	for child := range f.ChildNodes() {
		if child.Type != html.ElementNode || !strings.HasPrefix(child.Data, "fe") {
			continue
		}
		if input := attribute(child, "in"); input != "" && (len(chain) != 0 || input != "SourceGraphic") {
			return nil
		}
		switch child.Data {
		case "feColorMatrix":
			m := styles.SVGColourMatrix(attribute(child, "type"), attribute(child, "values"))
			if m == nil {
				return nil
			}
			chain = append(chain, paint.Filter{Colours: m})
		case "feComponentTransfer":
			m := new([4][5]float64)
			for i := range m {
				m[i][i] = 1
			}
			for fn := range child.ChildNodes() {
				if fn.Type != html.ElementNode {
					continue
				}
				channel, ok := strings.CutPrefix(fn.Data, "feFunc")
				if !ok || len(channel) != 1 || attribute(fn, "type") != "table" {
					return nil
				}
				i := strings.Index("RGBA", channel)
				if i < 0 {
					return nil
				}
				// A two-entry table interpolates linearly between its endpoints.
				values := strings.Fields(strings.ReplaceAll(attribute(fn, "tableValues"), ",", " "))
				if len(values) != 2 {
					return nil
				}
				a, errA := strconv.ParseFloat(values[0], 64)
				z, errZ := strconv.ParseFloat(values[1], 64)
				if errA != nil || errZ != nil || math.IsNaN(z-a) || math.IsInf(z-a, 0) {
					return nil
				}
				m[i][i], m[i][4] = z-a, a
			}
			chain = append(chain, paint.Filter{Colours: m})
		case "feGaussianBlur":
			sigma, err := strconv.ParseFloat(attribute(child, "stdDeviation"), 64)
			if err != nil || !(sigma >= 0 && sigma <= math.MaxFloat32) {
				return nil
			}
			chain = append(chain, paint.Filter{Blur: sigma})
		default:
			return nil
		}
	}
	return chain
}
