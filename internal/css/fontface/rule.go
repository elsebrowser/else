// Package fontface selects CSS font faces and resolves their sources.
package fontface

import (
	"math"
	"net/url"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/css/style/font"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
)

func weightRange(value string) (int, int, bool) {
	parts := syntax.SplitValues(strings.ToLower(value), false)
	if len(parts) == 0 || len(parts) > 2 {
		return 0, 0, false
	}
	low, ok := font.Weight(parts[0])
	high, valid := font.Weight(parts[len(parts)-1])
	return int(math.Round(min(low, high))), int(math.Round(max(low, high))), ok && valid
}

// Weights are the least and most weight that a font-weight descriptor is for, or
// every one for auto.
func Weights(value string) (low, high int) {
	if strings.EqualFold(value, "auto") {
		return 1, 1000
	}
	low, high, ok := weightRange(value)
	if !ok {
		return 400, 400
	}
	return low, high
}

// sizeAdjusts are the scales of size-adjust, which fits a fallback font to
// the font it stands in for, so is near one.
var sizeAdjusts = cssvalue.Range{Low: 1e-6, High: 10}

func percentage(value string) (m typography.Metric) {
	digits, ok := strings.CutSuffix(strings.TrimSpace(value), "%")
	x, err := cssvalue.Number(digits)
	if ok && err == nil && x >= 0 && x <= 1e4 {
		m = typography.Metric{Value: x / 100, Set: true}
	}
	return m
}

// Rule is an @font-face rule, read.
type Rule struct {
	upgrade        weburl.Upgrade
	Key            font.Key
	Range          font.FaceRange   // without its font
	Local          []font.FaceRange // a local face named by a leading local() source
	node           *html.Node
	src            string
	Swap, Blocking bool // from font-display
	described      typography.Descriptors
	weighed        bool // whether it says which weights it is for
}

// With returns the face that a font gives the rule.
func (r *Rule) With(web *typography.WebFont) font.FaceRange {
	face := r.Range
	if low, high, ok := web.AxisRange("wght"); ok && !r.weighed {
		face.Min, face.Max = int(math.Round(low)), int(math.Round(high))
	}
	face.Declared = true
	face.Font = web.Described(r.described)
	return face
}

// WithLocal keeps a named instance (such as OpenSans-Bold) fixed when
// the rule omits font-weight, even if the underlying font is variable.
func (r Rule) WithLocal(local font.FaceRange) (font.FaceRange, bool) {
	if local.Upright || local.Style != r.Range.Style {
		return font.FaceRange{}, false
	}
	if !r.weighed && local.Min == local.Max && len(local.Font.Axes) > 0 {
		r.Range.Min, r.Range.Max, r.weighed = local.Min, local.Max, true
	}
	if r.Range.Min < local.Min || r.Range.Max > local.Max {
		return font.FaceRange{}, false
	}
	return r.With(local.Font), true
}

// Current leaves out each rule that a later one replaces, which is for the same
// family, style, weights, widths and characters. Its font is never used.
func Current(rules []font.Rule, upgrade weburl.Upgrade) []Rule {
	type match struct {
		key    font.Key
		style  font.FaceStyle
		slopes [2]float64
		low    int
		high   int
		width  [2]float64
		ranges string
	}
	seen := map[match]bool{}
	var out []Rule
	for _, declared := range slices.Backward(rules) {
		r := Read(declared)
		r.upgrade = upgrade
		if m := (match{r.Key, r.Range.Style, r.described.Slopes, r.Range.Min, r.Range.Max, r.Range.Stretch, r.described.Ranges}); !seen[m] && (len(r.Local) > 0 || len(Sources(r.src, nowhere, upgrade)) > 0) {
			seen[m] = true
			out = append(out, r)
		}
	}
	slices.Reverse(out)
	return out
}

// nowhere stands for the address of a sheet where it makes no difference.
var nowhere = &url.URL{Scheme: "https", Host: "localhost", Path: "/"}

// Read collects the descriptors once, before resolving relative sources.
func Read(rule font.Rule) Rule {
	r := Rule{node: rule.Node, Blocking: true}
	r.Range.Min, r.Range.Max = 400, 400

	for _, d := range rule.Descriptors {
		switch d.Name {
		case "font-family":
			r.Key.Family = strings.ToLower(strings.Trim(d.Value, "'\""))
		case "font-display":
			r.Swap = strings.EqualFold(d.Value, "swap")
			r.Blocking = strings.EqualFold(d.Value, "block") || strings.EqualFold(d.Value, "auto")
		case "font-style":
			r.Range.Style = font.FaceStyleOf(d.Value)
			r.Key.Italic = r.Range.Style != font.NormalFace
			r.described.Slopes, r.described.Sloped = font.FaceSlopes(d.Value)
		case "font-stretch", "font-width":
			r.Range.Stretch = font.StretchRange(d.Value)
			r.described.Width = r.Range.Stretch
		case "font-feature-settings":
			if _, ok := typography.FeatureSettings(d.Value); ok && d.Value != "normal" {
				r.described.Features = d.Value
			}
		case "font-variation-settings":
			if _, ok := typography.VariationSettings(d.Value); ok && d.Value != "normal" {
				r.described.Settings = d.Value
			}
		case "size-adjust":
			if m := percentage(d.Value); m.Set {
				r.described.Scale = sizeAdjusts.Clamp(m.Value)
			}
		case "ascent-override":
			r.described.Ascent = percentage(d.Value)
		case "descent-override":
			r.described.Descent = percentage(d.Value)
		case "line-gap-override":
			r.described.Gap = percentage(d.Value)
		case "unicode-range":
			if r.Range.Coverage = typography.ParseUnicodeRanges(d.Value); len(r.Range.Coverage) > 0 {
				r.described.Ranges = d.Value
			}
		case "src":
			r.src = d.Value
		case "font-weight":
			// A calculation out of range counts as normal.
			r.weighed = !strings.EqualFold(d.Value, "auto")
			if low, high, ok := weightRange(d.Value); ok {
				r.Range.Min, r.Range.Max = low, high
			}
		}
	}
	// A custom family can name a recognised face explicitly. Do not move a
	// local alternative ahead of a URL, or search arbitrary installed fonts.
	if len(r.src) >= 6 && strings.EqualFold(r.src[:6], "local(") {
		for _, part := range syntax.SelectorList(r.src) {
			if len(part) < 6 || !strings.EqualFold(part[:6], "local(") {
				break
			}
			name, rest, ok := syntax.FunctionArgs(part[5:])
			if !ok || strings.TrimSpace(rest) != "" {
				continue
			}
			key := font.Key{Family: strings.ToLower(strings.Trim(strings.TrimSpace(name), "'\"")), Italic: r.Key.Italic}
			if faces := key.Preferred(); len(faces) > 0 && !faces[0].Upright {
				r.Local = faces
				break
			}
		}
	}
	return r
}

// Sources resolves URLs against the sheet that declared this face.
func (r *Rule) Sources(base *url.URL, sheets sheet.Sheets) []*url.URL {
	if s := sheets[r.node]; s != nil {
		base = s.URL
	}
	return Sources(r.src, base, r.upgrade)
}

// Sources lists the usable URLs of a src descriptor in preference order.
func Sources(src string, base *url.URL, upgrade weburl.Upgrade) []*url.URL {
	var sources []*url.URL
	for _, part := range syntax.SelectorList(src) {
		if !strings.HasPrefix(part, "url(") {
			continue
		}
		// A quoted address can have brackets of its own.
		end := syntax.AddressEnd(part)
		if !syntax.BareURL(part, 3) {
			_, tail, _ := syntax.FunctionArgs(part[3:])
			end = len(part) - len(tail) - 1
		}
		if end < 4 || end >= len(part) {
			continue
		}
		address, ok := syntax.Address(part[:end+1])
		if format := strings.ToLower(part[end+1:]); !ok || strings.Contains(format, "embedded-opentype") || strings.Contains(format, "svg") {
			continue
		}
		if u := weburl.DataURL(address); u != nil {
			sources = append(sources, u)
		} else if u := upgrade.Resolve(base, address); u != nil {
			sources = append(sources, u)
		}
	}
	return sources
}
