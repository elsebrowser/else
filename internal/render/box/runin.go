package box

import styles "github.com/elsebrowser/else/internal/css/style"

// inlined makes the style of a run-in that of the inline box it is built as.
func inlined(c *styles.Computed) {
	switch c.Display {
	case styles.Flex:
		c.Display = styles.InlineFlex
	case styles.Grid:
		c.Display = styles.InlineGrid
	case styles.Block:
		c.Display = styles.Inline
		if c.FlowRoot || c.Table {
			c.Display = styles.InlineBlock
		}
	}
}

func (b *Box) runsIn() bool {
	return (b.Kind == Inline || b.Kind == Atomic) && b.Style.RunIn && !b.Out && !floated(b)
}

// leadable reports whether a run-in before b goes at its start, which takes a
// block of ordinary flow.
func (b *Box) leadable(parent *Box) bool {
	c := b.Style
	return b.Kind == Block && !b.Out && !floated(b) && !c.FlowRoot && c.Display == styles.Block &&
		!c.Table && part(b.Node, c) == "" && !parent.Style.HoldsItems()
}

// runIn takes the run-in from the end of a list of siblings, for the block b
// that comes next. Space and what is out of the flow can be between them. A
// block takes only one: what comes before that has the block's own line in
// its way.
func (b *Box) runIn(dst []*Box) (rest, led []*Box) {
	for i := len(dst) - 1; i >= 0; i-- {
		k := dst[i]
		if k.runsIn() {
			if k.Style.Clear != "" && k.Style.Clear != "none" {
				b.Style.Clear = k.Style.Clear // an inline box clears nothing
			}
			k.Style.RunIn = false
			return append(dst[:i:i], dst[i+1:]...), []*Box{k}
		}
		if !k.Out && !floated(k) && !blank(k) && (k.Kind != Text || k.Text != "") {
			break
		}
	}
	return dst, nil
}

// standAlone makes a block of each run-in that has no block to run into.
func (g *generator) standAlone(kids []*Box) {
	for _, k := range kids {
		if !k.runsIn() {
			continue
		}
		c := k.Style
		c.RunIn = false
		switch c.Display {
		case styles.InlineFlex:
			c.Display = styles.Flex
		case styles.InlineGrid:
			c.Display = styles.Grid
		default:
			c.Display = styles.Block
		}
		inline := k.Kind == Inline
		if k.Kind = Block; inline {
			g.arrange(k)
		}
	}
}
