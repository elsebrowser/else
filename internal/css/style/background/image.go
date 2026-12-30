package background

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"

	"golang.org/x/net/html"
)

type Option struct {
	Src, Gradient, Fade string
	Density             float64
}

// imageChoice checks nested images before light-dark() selects a branch.
// An image-set cannot itself occur inside an option.
func imageChoice(text string, depth int) bool {
	if depth > 16 {
		return false
	}
	name, tail := syntax.Identifier(strings.TrimSpace(text))
	args, rest, ok := syntax.FunctionArgs(tail)
	if !ok || rest != "" {
		return false
	}
	switch syntax.ASCIILower(name) {
	case "url":
		_, ok := syntax.Address(text)
		return ok
	case "light-dark":
		parts := syntax.SplitTop(args, ',')
		if len(parts) != 2 {
			return false
		}
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if !strings.EqualFold(part, "none") && !imageChoice(part, depth+1) {
				return false
			}
		}
		return true
	case "-webkit-cross-fade":
		_, ok := legacyFade(args, depth)
		return ok
	}
	return IsGradient(syntax.ASCIILower(text))
}

// The legacy final argument is the fraction of the second input.
func legacyFade(args string, depth int) (string, bool) {
	parts := syntax.SelectorList(args)
	if len(parts) != 3 || !imageChoice(parts[0], depth+1) || !imageChoice(parts[1], depth+1) {
		return "", false
	}
	n, u, ok := value.Dimension(parts[2])
	if !ok || (u != "" && u != "%") {
		return "", false
	}
	if u == "" {
		n *= 100
	}
	return "cross-fade(" + parts[0] + ", " + parts[1] + " " + value.FormatNumber(min(100, max(0, n))) + "%)", true
}

// ImageSet validates every option, including the ones the device cannot
// display. The device ratio is one. Prefer the smallest adequate resolution,
// then the largest available, keeping the first of equal candidates.
func ImageSet(text string, computed func(string) string) (string, Option, bool) {
	var best Option
	_, body, ok := strings.Cut(text, "(")
	if !ok || !strings.HasSuffix(body, ")") {
		return "", Option{}, false
	}
	options := syntax.SplitTop(body[:len(body)-1], ',')
	for i, option := range options {
		fields := syntax.SplitValues(option, false)
		if len(fields) < 1 || len(fields) > 3 {
			return "", Option{}, false
		}
		candidate := Option{Density: 1}
		source := fields[0]
		lower := syntax.ASCIILower(source)
		if strings.HasPrefix(lower, "light-dark(") {
			if !imageChoice(source, 0) {
				return "", Option{}, false
			}
		} else if strings.HasPrefix(lower, "-webkit-cross-fade(") {
			args, rest, ok := syntax.FunctionArgs(source[len("-webkit-cross-fade"):])
			if !ok || rest != "" {
				return "", Option{}, false
			}
			candidate.Fade, ok = legacyFade(args, 0)
			if !ok {
				return "", Option{}, false
			}
		} else if IsGradient(lower) {
			candidate.Gradient = syntax.ASCIILower(source)
			if computed != nil {
				source = computed(source)
			}
		} else {
			if !strings.HasPrefix(syntax.ASCIILower(source), "url(") && !strings.HasPrefix(source, "'") && !strings.HasPrefix(source, "\"") {
				return "", Option{}, false
			}
			address, ok := syntax.Address(source)
			if !ok {
				return "", Option{}, false
			}
			candidate.Src = address
			source = "url(" + syntax.StringText(address) + ")"
		}
		resolution, kind := "", ""
		supported := true
		for _, field := range fields[1:] {
			if strings.HasPrefix(syntax.ASCIILower(field), "type(") && strings.HasSuffix(field, ")") {
				mime, tail, ok := syntax.Quoted(strings.TrimSpace(field[5 : len(field)-1]))
				if kind != "" || !ok || tail != "" {
					return "", Option{}, false
				}
				kind = " type(" + syntax.StringText(mime) + ")"
				switch syntax.ASCIILower(mime) {
				case "image/png", "image/jpeg", "image/webp", "image/gif", "image/svg+xml":
				default:
					supported = false
				}
				continue
			}
			specified, k, _, ok := value.ReadNumber(field, false)
			if resolution != "" || !ok || k != value.KindResolution {
				return "", Option{}, false
			}
			resolution = specified
			if n, _, ok := value.Dimension(field); ok && n < 0 {
				return "", Option{}, false
			}
			if n, kind, ok := value.ResolveDimension(field, nil); ok && kind == value.KindResolution {
				candidate.Density = max(0, n)
			} else if computed != nil {
				return "", Option{}, false
			}
		}
		if resolution == "" {
			resolution = "1x"
		}
		if computed != nil {
			resolution = value.FormatNumber(candidate.Density) + "dppx"
		}
		options[i] = source + " " + resolution + kind
		d := candidate.Density
		if supported && d > 0 && (best.Density < 1 && d > best.Density || d >= 1 && d < best.Density) {
			best = candidate
		}
	}
	return "image-set(" + strings.Join(options, ", ") + ")", best, len(options) > 0
}

// ImageSource retains the stylesheet for resolving relative CSS URLs.
type ImageSource struct {
	Resolution float64 // selected image-set density for replaced content
	Sheet      *html.Node
	Src        string
	// Gradient is what a list item has in place of an address.
	Gradient string
	Unturned bool // image-orientation: none, on what shows it
	Mask     bool // it needs leave from another origin that it is on
}

// Set reads the image specified for a list marker or replaced element.
func (s *ImageSource) Set(value string) {
	s.Resolution = 0
	if strings.HasPrefix(value, "image-set(") || strings.HasPrefix(value, "-webkit-image-set(") {
		_, chosen, _ := ImageSet(value, nil)
		s.Src, s.Gradient, s.Resolution = chosen.Src, chosen.Gradient, chosen.Density
		return
	}
	s.Src, s.Gradient = Linked(value), ""
	if v := syntax.ASCIILower(value); IsGradient(v) {
		s.Gradient = v
	} else if solid := SolidImage(v); solid != "" {
		s.Gradient = solid
	}
}

// Linked returns the address in a value that is only url().
func Linked(value string) string {
	for _, name := range []string{"image-set(", "-webkit-image-set("} {
		if len(value) > len(name) && strings.EqualFold(value[:len(name)], name) {
			_, best, _ := ImageSet(value, nil)
			return best.Src
		}
	}
	if len(value) < 4 || !strings.EqualFold(value[:4], "url(") {
		return ""
	}
	address, _ := syntax.Address(value)
	return address
}

// SolidImage gives the gradient that paints image(<color>), an image of one
// colour, or nothing for any other value.
func SolidImage(lower string) string {
	ink, ok := strings.CutPrefix(lower, "image(")
	if !ok || !strings.HasSuffix(ink, ")") {
		return ""
	}
	ink = strings.TrimSpace(ink[:len(ink)-1])
	if _, _, ok := colour.ParseWritten(ink); !ok {
		return ""
	}
	return "linear-gradient(" + ink + ", " + ink + ")"
}

// URL inputs share any percentage left unspecified. Excess weights
// normalize to one, while a short total leaves transparency.
func CrossFade(text string, sheet *html.Node, generated func(string) bool) *ImageMix {
	if !strings.HasSuffix(text, ")") {
		return nil
	}
	mix := &ImageMix{}
	total, missing := 0., 0
	for _, part := range syntax.SplitTop(text[len("cross-fade("):len(text)-1], ',') {
		fields := syntax.SplitValues(part, false)
		weight := -1.
		if len(fields) == 2 {
			if strings.HasSuffix(fields[0], "%") {
				fields[0], fields[1] = fields[1], fields[0]
			}
			pct, u, ok := value.Dimension(fields[1])
			if !ok || u != "%" || !(pct >= 0 && pct <= 100) {
				return nil
			}
			weight = pct / 100
			total += weight
		} else if len(fields) == 1 {
			missing++
		} else {
			return nil
		}
		address := ""
		if strings.HasPrefix(syntax.ASCIILower(fields[0]), "url(") {
			var ok bool
			address, ok = syntax.Address(fields[0])
			if !ok || address == "" {
				return nil
			}
		} else if !generated(fields[0]) {
			return nil
		}
		mix.Sources = append(mix.Sources, ImageSource{Sheet: sheet, Src: address})
		mix.Weights = append(mix.Weights, weight)
	}
	for i, w := range mix.Weights {
		if w < 0 {
			w = max(0, 1-total) / float64(missing)
		}
		mix.Weights[i] = w / max(1, total)
	}
	return mix
}
