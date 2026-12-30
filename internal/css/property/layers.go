package property

import g "github.com/elsebrowser/else/internal/css/grammar"

// The shorthands and their longhands use the same rules for each layer.
type layerRules struct {
	background, mask                            *g.Rule
	image, position, maskPosition, size, repeat *g.Rule
	attachment, origin, clip                    *g.Rule
	maskOrigin, maskClip, composite, mode       *g.Rule
}

func (c *grammarRules) layers() layerRules {
	var r layerRules
	auto, center := c.auto, c.center
	size := c.size

	r.size = g.Choice(
		g.Sequence(auto, g.Omit(auto)), auto,
		g.Sequence(g.Choice(size, auto), g.Choice(size, auto, g.Literal("auto"))),
		g.Keyword("cover"), g.Keyword("contain"),
	)

	repeat, noRepeat := g.Keyword("repeat"), g.Keyword("no-repeat")
	r.repeat = g.Choice(
		g.WriteAs(g.Sequence(repeat, noRepeat), "repeat-x"),
		g.WriteAs(g.Sequence(noRepeat, repeat), "repeat-y"),
		g.Keyword("repeat-x"), g.Keyword("repeat-y"),
		g.ShortList(g.Choice(repeat, g.Keyword("space"), g.Keyword("round"), noRepeat), 2),
	)

	r.maskPosition = c.position
	offset := g.Optional(c.lengthPercentage)
	r.position = g.Choice(r.maskPosition, g.AllOf(
		g.Choice(center, g.Sequence(c.sideX, offset)),
		g.Choice(center, g.Sequence(c.sideY, offset)),
	))
	withSize := g.Optional(g.Sequence(c.slash, r.size))

	r.attachment = g.Keywords("scroll", "fixed", "local")
	r.origin = g.Keywords("border-box", "padding-box", "content-box")
	r.clip = g.Choice(r.origin, g.AnyOf(g.Keyword("border-area"), g.Keyword("text")))
	r.image = c.bgImage

	// Only the last layer can have a colour. Earlier layers can be
	// "none" on its own or a combination of background components.
	layer := func(image *g.Rule, extra ...*g.Rule) *g.Rule {
		parts := []*g.Rule{
			image, g.Sequence(r.position, withSize), r.repeat,
			r.attachment, r.origin, r.clip,
		}
		return g.AnyOf(append(parts, extra...)...)
	}
	earlier := g.Choice(c.none, layer(c.image))
	r.background = g.Sequence(
		g.ZeroOrMore(g.Sequence(earlier, c.comma)),
		layer(r.image, c.color),
	)

	r.maskOrigin = g.Choice(r.origin, g.Keyword("fill-box"), g.Keyword("stroke-box"), g.Keyword("view-box"))
	r.maskClip = g.Choice(r.maskOrigin, g.Keyword("no-clip"))
	r.composite = g.Keywords("add", "subtract", "intersect", "exclude")
	r.mode = g.Keywords("match-source", "alpha", "luminance")
	r.mask = g.CommaList(g.AnyOf(
		r.image, g.Sequence(r.maskPosition, withSize), r.repeat,
		r.maskOrigin, r.maskClip, r.composite, r.mode,
	))
	return r
}
