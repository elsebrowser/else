// Package decoration turns an element's style and its box into the commands
// that paint its background, borders and shadows. It knows nothing about how
// the box was laid out.
package decoration

import (
	"image"
	"image/color"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

// Images holds the decoded background images that are available.
type Images map[styles.ImageSource]image.Image

// Box is an element's border box and the edges inside it, clockwise from
// the top.
type Box struct {
	Bounds                  image.Rectangle
	Border, Padding, Margin [4]int
	// Canvas is the area to cover when it is that of the root element, whose
	// background goes on past its box.
	Canvas image.Rectangle
	// Whole is the box that backgrounds are placed in when this is one part
	// of it, on one line of several.
	Whole *Box
	// Gap is the part of the block-start border that a legend takes the place of.
	Gap image.Rectangle
	// Letters are those that background-clip: text shows a background through.
	Letters *paint.Letters
	Exact   [4]float64      // The content box before rounding: left, top, right, bottom
	Lost    [2]float64      // What rounding took from the left and top of Bounds
	View    image.Rectangle // of the drawing that it is in, if any
}

// placing returns the areas that a box's backgrounds are placed in.
func (b Box) placing() areas {
	if b.Whole != nil {
		return b.Whole.areas()
	}
	return b.areas()
}

// PaddingBox is the area inside the borders.
func (b Box) PaddingBox() image.Rectangle { return Inset(b.Bounds, b.Border) }

// Without returns the box with no border or padding on one side.
func (b Box) Without(side int) Box {
	b.Border[side], b.Padding[side] = 0, 0
	return b
}

// Content is the area inside the padding.
func (b Box) Content() image.Rectangle { return Inset(b.PaddingBox(), b.Padding) }

// Inset moves in each side of a rectangle, without reordering its corners.
func Inset(r image.Rectangle, edges [4]int) image.Rectangle {
	return image.Rectangle{Min: r.Min.Add(image.Pt(edges[3], edges[0])), Max: r.Max.Sub(image.Pt(edges[1], edges[2]))}
}

// Commands returns the commands that paint an element's box below its
// contents. Their number does not depend on the size of the box.
func Commands(n *html.Node, c *styles.Computed, box Box, images Images) []paint.Command {
	if c.Invisible {
		return nil
	}
	var commands []paint.Command
	corners := OuterCorners(c, box)
	shadows := Shadows(c.Shadows, c.Colour)
	if whole := box.Whole; whole != nil && len(shadows) > 0 {
		// Slice a single continuous outer shadow at fragment boundaries.
		clip := Unbounded(box.Bounds)
		if box.Bounds.Min.X > whole.Bounds.Min.X {
			clip.Min.X = box.Bounds.Min.X
		}
		if box.Bounds.Min.Y > whole.Bounds.Min.Y {
			clip.Min.Y = box.Bounds.Min.Y
		}
		if box.Bounds.Max.X < whole.Bounds.Max.X {
			clip.Max.X = box.Bounds.Max.X
		}
		if box.Bounds.Max.Y < whole.Bounds.Max.Y {
			clip.Max.Y = box.Bounds.Max.Y
		}
		var outer, inner []paint.Shadow
		for _, sh := range shadows {
			if sh.Inset {
				inner = append(inner, sh)
			} else {
				outer = append(outer, sh)
			}
		}
		if len(outer) > 0 {
			commands = append(commands, paint.Command{Node: n, Bounds: whole.Bounds, Clip: &clip, Box: &paint.Box{Corners: OuterCorners(c, *whole), Shadows: outer}})
		}
		shadows = inner
	}
	if c.Backdrop != nil {
		filter := c.Backdrop
		if c.Corners != nil && !box.Bounds.Empty() {
			used := *filter
			used.Corners = corners
			filter = &used
		}
		commands = append(commands, paint.Command{Node: n, Bounds: box.Bounds, Backdrop: filter})
	}
	blend := grouped(c)
	bg := !blend && c.Background.A != 0
	// Reuse the border painter for the clip, including gaps in double
	// and dashed borders. Border colour and opacity don't affect its area.
	mask := func(clip string) *paint.Letters {
		if !box.Canvas.Empty() {
			return nil
		}
		switch clip {
		case "text":
			return box.Letters
		case "border-area", "border-area text":
			m := &paint.Letters{}
			if clip == "border-area text" {
				m.Text = box.Letters
			}
			if box.Border != [4]int{} {
				border := &paint.Box{Border: box.Border, BorderStyle: c.Borders.Styles(), Corners: corners}
				for i := range border.BorderColour {
					border.BorderColour[i].A = 255
				}
				m.Commands = []paint.Command{{Bounds: box.Bounds, Box: border}}
			}
			return m
		}
		return nil
	}
	behind := mask(c.Backgrounds.ColourClip())
	text := bg && behind != nil
	bg = bg && !text
	// A colour kept to a smaller box is under the border and shadows.
	if clip := c.Backgrounds.ColourClip(); bg && box.Canvas.Empty() && (clip == "padding-box" || clip == "content-box") {
		cmd := paint.Command{Node: n, Bounds: box.areas().get(clip), Colour: c.Background}
		if round := Rounded(c, box, clip, image.Point{}); round != nil {
			cmd.Box = &paint.Box{Corners: round.Corners, Inner: true}
		}
		if !cmd.Bounds.Empty() {
			commands = append(commands, cmd)
		}
		bg = false
	}
	if box.Border != [4]int{} || c.Corners != nil && bg || len(c.Shadows) > 0 {
		cmd := paint.Command{Node: n, Bounds: box.Bounds, Box: &paint.Box{Border: box.Border, BorderColour: c.BorderColours(n), BorderStyle: c.Borders.Styles(), Corners: corners}}
		if bg {
			cmd.Colour = c.Background
		}
		cmd.Box.Shadows = shadows
		commands = append(commands, cmd)
	} else if bg {
		commands = append(commands, paint.Command{Node: n, Bounds: box.Bounds, Colour: c.Background})
	}
	whole, boxes := box.placing(), box.areas()
	if !blend {
		order := layers(c, images)
		var over *paint.Command
		if len(order) > 0 || text {
			over = edge(commands)
		}
		if text {
			commands = append(commands, paint.Command{Node: n, Bounds: box.Bounds, Colour: c.Background, Letters: behind})
		}
		for _, k := range order {
			layer := c.Backgrounds.Layer(k)
			cmd := paint.Command{Node: n, Image: images.picture(layer.LayerImage), Gradient: layer.Gradient, Pixelated: c.Pixelated}
			place(&cmd, layer, whole, boxes)
			if box.Canvas.Empty() {
				cmd.Letters = mask(layer.Clip)
				if cmd.Letters == nil {
					cmd.ImageClip = Rounded(c, box, layer.Clip, cmd.Bounds.Min)
				}
			}
			commands = append(commands, cmd)
		}
		if over != nil {
			commands = append(commands, *over)
		}
		return commands
	}
	over := edge(commands)
	group := paint.Command{Node: n, Bounds: boxes.border, Colour: c.Background}
	if behind != nil {
		group.Colour = color.RGBA{}
		group.Layers = append(group.Layers, paint.Layer{Mode: "normal", Content: paint.Command{Bounds: group.Bounds.Sub(group.Bounds.Min), Colour: c.Background, Letters: behind}})
	}
	if !boxes.canvas.Empty() {
		group.Bounds = boxes.canvas
	}
	origin := group.Bounds.Min
	whole, boxes = whole.sub(origin), boxes.sub(origin)
	for _, k := range layers(c, images) {
		layer := c.Backgrounds.Layer(k)
		child := paint.Layer{Mode: "normal", Fixed: layer.Fixed, Content: paint.Command{Image: images.picture(layer.LayerImage), Gradient: layer.Gradient, Pixelated: c.Pixelated}}
		if len(c.BlendModes) > 0 {
			child.Mode = c.BlendModes[k%len(c.BlendModes)]
		}
		child.Content.Letters = mask(layer.Clip)
		if !layer.Fixed {
			place(&child.Content, layer, whole, boxes)
		}
		group.Layers = append(group.Layers, child)
	}
	commands = append(commands, group)
	if over != nil {
		commands = append(commands, *over)
	}
	return commands
}

// OuterCorners returns the radii of the corners of a box, as they are asked for.
func OuterCorners(c *styles.Computed, box Box) (corners [4]image.Point) {
	if c.Corners != nil {
		for i, d := range c.Corners {
			corners[i] = image.Pt(d[0].Pixels(box.Bounds.Dx()), d[1].Pixels(box.Bounds.Dy()))
		}
	}
	return corners
}

// Mask returns the command that masks an element's group for one of its boxes.
// Images that are missing count as fully transparent, and so does what is
// outside its rounded corners.
func Mask(n *html.Node, c *styles.Computed, box Box, images Images) paint.Command {
	cmd := paint.Command{Node: n, Bounds: box.Bounds}
	at := box.Bounds.Min
	box.Canvas = image.Rectangle{}
	whole, boxes := box.placing().sub(at), box.areas().sub(at)
	for k := len(c.Mask.Images) - 1; k >= 0; k-- {
		layer, composite := c.Mask.Layer(k)
		content := paint.Command{Image: images[layer.ImageSource], Gradient: layer.Gradient, Pixelated: c.Pixelated}
		if content.Image != nil || content.Gradient != nil {
			place(&content, layer, whole, boxes)
			if layer.Clip != "no-clip" {
				round := box
				round.Bounds = box.Bounds.Sub(at)
				content.ImageClip = Rounded(c, round, layer.Clip, content.Bounds.Min)
			}
		}
		cmd.Mask = append(cmd.Mask, paint.MaskLayer{Content: content, Composite: composite, Luminance: c.Mask.Luminance(k)})
	}
	return cmd
}

// edge takes the border and inset shadows out of the last command, as they
// paint over background images while the colour and outer shadows are below.
// It is nil when there are none.
func edge(commands []paint.Command) *paint.Command {
	if len(commands) == 0 || commands[len(commands)-1].Box == nil {
		return nil
	}
	below := commands[len(commands)-1].Box
	above := &paint.Box{Border: below.Border, BorderColour: below.BorderColour, BorderStyle: below.BorderStyle, Corners: below.Corners}
	var outer []paint.Shadow
	for _, shadow := range below.Shadows {
		if shadow.Inset {
			above.Shadows = append(above.Shadows, shadow)
		} else {
			outer = append(outer, shadow)
		}
	}
	if above.Border == [4]int{} && above.Shadows == nil {
		return nil
	}
	below.Border, below.Shadows = [4]int{}, outer
	last := commands[len(commands)-1]
	return &paint.Command{Node: last.Node, Bounds: last.Bounds, Box: above}
}

// Fixed is a background layer that is placed against the viewport, so has no
// position until its size is known.
type Fixed struct {
	child *paint.Layer
	layer styles.BackgroundLayer
}

// Place positions the layer in the viewport.
func (f Fixed) Place(viewport image.Rectangle) {
	all := areas{border: viewport, padding: viewport, content: viewport}
	place(&f.child.Content, f.layer, all, all)
}

// FixedLayers returns the layers to place in the commands for an element.
func FixedLayers(commands []paint.Command, c *styles.Computed, images Images) []Fixed {
	if len(commands) == 0 || !grouped(c) {
		return nil
	}
	var fixed []Fixed
	order := layers(c, images)
	for j := len(commands) - 1; j >= 0; j-- {
		group := &commands[j]
		if len(group.Layers) == 0 || len(group.Layers) < len(order) {
			continue
		}
		// A clipped colour may precede the image layers.
		for i, k := range order {
			layer := &group.Layers[len(group.Layers)-len(order)+i]
			if layer.Fixed {
				fixed = append(fixed, Fixed{layer, c.Backgrounds.Layer(k)})
			}
		}
		break
	}
	return fixed
}

// grouped reports whether an element's backgrounds are painted as a group.
func grouped(c *styles.Computed) bool {
	if len(c.Backgrounds.Images) == 0 {
		return false
	}
	for _, fixed := range c.Backgrounds.Fixed {
		if fixed {
			return true
		}
	}
	for _, mode := range c.BlendModes {
		if mode != "normal" {
			return true
		}
	}
	return false
}

// layers returns the available images in paint order. CSS lists the
// frontmost image first.
func layers(c *styles.Computed, images Images) []int {
	var order []int
	for k := len(c.Backgrounds.Images) - 1; k >= 0; k-- {
		im := c.Backgrounds.Images[k]
		if images[im.ImageSource] != nil || im.Gradient != nil || im.Mix != nil {
			order = append(order, k)
		}
	}
	return order
}

// Shadows resolves the colours of box or text shadows.
func Shadows(list []styles.Shadow, current color.RGBA) []paint.Shadow {
	var out []paint.Shadow
	for _, sh := range list {
		if sh.Current {
			sh.Colour = current
		}
		out = append(out, paint.Shadow{Inset: sh.Inset, Offset: image.Pt(sh.X, sh.Y), Blur: sh.Blur, Spread: sh.Spread, Colour: sh.Colour})
	}
	return out
}
