package box

import (
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/box/alignment"
)

// across returns how a block is aligned across its container, or nothing if it
// just fills it.
func (b *Box) across() string {
	if b.Parent != nil && b.Parent.Legend == b {
		if alignment.Ordinary(b.Style.JustifySelf) {
			if b.Parent.Style.RTL {
				return "right"
			}
			return "left"
		}
		return b.selfSide(b.Style.JustifySelf)
	}
	if b.Node == nil || b.Kind != Block || b.Parent == nil || b.Parent.Format != Flow || floated(b) || b.Out {
		return ""
	}
	mode := b.Style.JustifySelf
	if p := b.Parent; mode == "" && p.Node != nil && p.Node == b.Node.Parent {
		mode = p.Style.JustifyItems
	}
	if alignment.Ordinary(mode) {
		return ""
	}
	if b.Parent.Style.Sideways {
		return alignment.Self(mode, startsBottom(b.Style) != startsBottom(b.Parent.Style))
	}
	return b.selfSide(mode)
}

// beside returns the left margin that places a block in the free space of its
// container. Automatic margins come before its alignment.
func (b *Box) beside(free unit) unit {
	c, mode := b.Style, b.across()
	if floated(b) || b.Out || b.Kind == Atomic {
		return 0
	}
	rtl := b.Parent != nil && b.Parent.Format == Flow && startsRight(b.Parent.Style)
	if mode == "" && free > 0 && !c.Margin[1].Auto && !c.Margin[3].Auto && b.Parent != nil && b.Parent.Format == Flow {
		switch b.Parent.Style.BlockAlign() {
		case "center":
			return free / 2
		case "right":
			return free
		case "left":
			return 0
		}
	}
	if mode == "" || c.Margin[1].Auto || c.Margin[3].Auto {
		if rtl && (free <= 0 || !c.Margin[1].Auto && !c.Margin[3].Auto) {
			return free
		}
		return autoMargin(c, free)
	}
	if rtl {
		return free - alignment.Offset(alignment.Mirror(mode), free)
	}
	return alignment.Offset(mode, free)
}

func startsRight(c *styles.Computed) bool {
	if c.Sideways {
		return c.VerticalRL
	}
	return c.RTL
}

func startsBottom(c *styles.Computed) bool {
	if c.Physical {
		return c.InlineUp
	}
	return c.Sideways && c.RTL != c.BottomUp
}

func itemAlignment(k *Box, items string) string {
	if k.sub[1] != nil {
		return "stretch" // a subgrid always fills its rows
	}
	if s := k.Style.AlignSelf; s != "" && (k.Parent == nil || !k.Parent.Style.LegacyBox) {
		items = strings.TrimPrefix(s, "unsafe ")
	}
	if p := k.Parent; p != nil && p.Format == FlexRow && p.Style.InlineUp {
		items = alignment.FlipLogical(items)
	}
	flip := startsBottom(k.Style)
	if p := k.Parent; p != nil && p.Format == FlexColumn {
		flip = startsRight(k.Style) != p.Style.RTL
	}
	return alignment.Self(items, flip)
}
