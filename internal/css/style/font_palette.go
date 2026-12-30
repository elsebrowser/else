package style

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/syntax"
)

// maxPaletteRules is how many @font-palette-values rules a page can have.
const maxPaletteRules = 256

// paletteKey is what an @font-palette-values rule is for.
type paletteKey struct{ name, family string }

// paletteRule is a palette as typography.Style takes it.
type paletteRule struct {
	palette string
	layer   int
}

// paletteRule reads an @font-palette-values rule, and reports whether r is one.
func (a *resolver) paletteRule(r parser.Rule, owner *html.Node) bool {
	const prefix = "@font-palette-values"
	if len(r.Selector) <= len(prefix) || !strings.EqualFold(r.Selector[:len(prefix)], prefix) {
		return false
	}
	name, rest := syntax.Identifier(strings.TrimSpace(r.Selector[len(prefix):]))
	// As for font faces, those in a shadow tree are not for the page.
	if a.scopes[owner] != nil || rest != "" || !strings.HasPrefix(name, "--") || len(a.palettes) >= maxPaletteRules {
		return true
	}
	base, families := "0", ""
	var changes strings.Builder
	for _, d := range r.Declarations {
		text, ok := descriptor(prefix, d.Name, d.Value)
		if !ok {
			continue
		}
		switch d.Name {
		case "font-family":
			families = text
		case "base-palette":
			base = text
			if n, whole := wholeNumber(text); whole {
				base = strconv.Itoa(n)
			}
		case "override-colors":
			changes.Reset()
			for _, part := range syntax.SelectorList(d.Value) {
				fields := syntax.SplitValues(part, false)
				if len(fields) != 2 {
					continue
				}
				entry, whole := wholeNumber(fields[0])
				c, ok := Colour(fields[1])
				if whole && ok {
					c := color.NRGBAModel.Convert(c).(color.NRGBA)
					fmt.Fprintf(&changes, " %d:%02x%02x%02x%02x", entry, c.R, c.G, c.B, c.A)
				}
			}
		}
	}
	for _, family := range syntax.SelectorList(families) {
		key := paletteKey{name, familyName(family)}
		if old, found := a.palettes[key]; found && a.sheetState.CompareLayers(r.Layer, old.layer) < 0 {
			continue
		}
		if a.palettes == nil {
			a.palettes = map[paletteKey]paletteRule{}
		}
		a.palettes[key] = paletteRule{base + changes.String(), r.Layer}
	}
	return true
}

func familyName(family string) string {
	return strings.Trim(strings.TrimSpace(syntax.ASCIILower(family)), "'\"")
}

// Resolve both endpoints for the same family before the font is bound.
func (a *resolver) paletteFor(name, family string) string {
	if strings.HasPrefix(name, "--") {
		return a.palettes[paletteKey{name, family}].palette
	}
	return name
}

// maxPaletteMixes is how deep palette-mix can be inside itself.
const maxPaletteMixes = 16

// mixedPalette is a mix as typography reads it, or empty for one that isn't valid.
func (a *resolver) mixedPalette(name, family string, depth int) string {
	if depth == maxPaletteMixes {
		return ""
	}
	parts := syntax.SplitValues(strings.TrimSuffix(strings.TrimPrefix(name, "palette-mix("), ")"), true)
	if len(parts) != 3 {
		return ""
	}
	var palettes [2]string
	weights := [2]float64{-1, -1}
	for i, item := range parts[1:] {
		for _, field := range syntax.SplitValues(item, false) {
			if pct, ok := strings.CutSuffix(field, "%"); ok {
				weight, err := strconv.ParseFloat(pct, 64)
				if err != nil || !(weight >= 0 && weight <= 100) {
					return ""
				}
				weights[i] = weight
			} else if strings.HasPrefix(field, "palette-mix(") {
				if palettes[i] = a.mixedPalette(field, family, depth+1); palettes[i] == "" {
					return ""
				}
			} else {
				palettes[i] = a.paletteFor(field, family)
			}
		}
	}
	x, y := weights[0], weights[1]
	switch {
	case x < 0 && y < 0:
		x, y = 50, 50
	case x < 0:
		x = 100 - y
	case y < 0:
		y = 100 - x
	}
	if x+y == 0 {
		return ""
	}
	return fmt.Sprintf("%s;%g;%g;%s;%s", parts[0], y/(x+y), min(1, (x+y)/100), palettes[0], palettes[1])
}

// choosePalette finds the colours that font-palette asks of a colour font.
// Those of a named palette wait until the font of each family is known.
func (c *Computed) choosePalette(a *resolver) {
	c.palettes = ""
	c.Palette, c.ThenPalette = c.paletteName, c.paletteName
	mix := strings.HasPrefix(c.paletteName, "palette-mix(")
	if !mix && !strings.HasPrefix(c.paletteName, "--") {
		return
	}
	c.Palette, c.ThenPalette = "", ""
	for family := range strings.SplitSeq(c.Families, ",") {
		family = familyName(family)
		if mix {
			c.palettes += family + "\x00" + a.mixedPalette(c.paletteName, family, 0) + "\x00"
		} else if rule, ok := a.palettes[paletteKey{c.paletteName, family}]; ok {
			c.palettes += family + "\x00" + rule.palette + "\x00"
		}
	}
}

// bindPalettes gives the two downloaded fonts of a style their colours.
func (c *Computed) bindPalettes(web, then string) {
	if !strings.HasPrefix(c.paletteName, "--") && !strings.HasPrefix(c.paletteName, "palette-mix(") {
		return
	}
	c.Palette, c.ThenPalette = "", ""
	fields := strings.Split(c.palettes, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		if fields[i] == web {
			c.Palette = fields[i+1]
		}
		if fields[i] == then {
			c.ThenPalette = fields[i+1]
		}
	}
}
