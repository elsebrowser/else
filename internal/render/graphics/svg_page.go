package graphics

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"image"
	"io"
	"net/url"
	"strings"

	page "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/render/raster"
	"github.com/elsebrowser/else/internal/render/svg"
	"golang.org/x/image/draw"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func init() { svg.Page = drawPage }

// sealed is what the page of a picture loads from: nothing, as a picture can't
// reach the network or run scripts. What it holds as data still shows.
type sealed struct{}

func (sealed) LoadImage(context.Context, *url.URL, int) *content.Document { return nil }
func (sealed) Load(context.Context, *url.URL, resource.ResourceKind) *content.Document {
	return nil
}

// within marks the context of the page of a picture, in which no other picture
// gets a page of its own.
type within struct{}

func nested(ctx context.Context) bool { return ctx.Value(within{}) != nil }

// drawPage paints an SVG with text or HTML in it by laying it out as a page.
func drawPage(dst *image.RGBA, data []byte, view []float64, at [4]float64, dark bool) bool {
	root := drawingTree(data)
	if root == nil {
		return false
	}
	attrs := []html.Attribute{
		{Key: "viewBox", Val: fmt.Sprintf("%g %g %g %g", view[0], view[1], view[2], view[3])},
		{Key: "preserveAspectRatio", Val: "none"},
	}
	place := fmt.Sprintf(";display:block!important;position:absolute!important;inset:auto!important;left:%fpx!important;top:%fpx!important;width:%fpx!important;height:%fpx!important;min-width:0!important;min-height:0!important;max-width:none!important;max-height:none!important;margin:0!important;padding:0!important;border:0!important;background:none!important", at[0], at[1], at[2], at[3])
	for _, a := range root.Attr {
		switch a.Key {
		case "viewBox", "preserveAspectRatio", "width", "height":
		case "style":
			place = a.Val + place
		default:
			attrs = append(attrs, a)
		}
	}
	root.Attr = append(attrs, html.Attribute{Key: "style", Val: place})

	doc, err := html.Parse(strings.NewReader("<!DOCTYPE html><body style=\"margin:0\">"))
	if err != nil {
		return false
	}
	if dark {
		doc.Attr = append(doc.Attr, html.Attribute{Key: state.SchemeMark, Val: "dark"})
	}
	for n := range doc.Descendants() {
		if n.DataAtom == atom.Body {
			n.AppendChild(root)
			break
		}
	}
	made, err := page.FromTree(doc, &url.URL{Scheme: "about", Opaque: "blank"}, false)
	if err != nil {
		return false
	}
	size := dst.Bounds().Size()
	ctx := context.WithValue(context.Background(), within{}, true)
	p, err := PrepareOffline(ctx, &made, Display{Width: size.X, Height: size.Y, Density: 1})
	if err != nil {
		return false
	}
	list, err := p.Layout(size.X)
	if err != nil {
		return false
	}
	region := image.Rectangle{Max: size}
	list.Bounds = list.Bounds.Union(region)
	if len(list.Commands) > 0 {
		list.Commands[0].Colour = list.CanvasColor // which a page has white under
	}
	canvas, err := raster.Paint(list, region, 1)
	if err != nil {
		return false
	}
	draw.Draw(dst, dst.Bounds(), canvas.Image, canvas.Image.Bounds().Min, draw.Over)
	return true
}

// drawingTree reads an SVG document as the elements that it would be in a page.
// It leaves out scripts and the elements of other languages.
func drawingTree(data []byte) *html.Node {
	spaces := map[string]string{"http://www.w3.org/2000/svg": "svg", "http://www.w3.org/1999/xhtml": "", "http://www.w3.org/1998/Math/MathML": "math"}
	d := xml.NewDecoder(bytes.NewReader(data))
	var root, in *html.Node
	for {
		token, err := d.Token()
		if err == io.EOF {
			return root
		}
		if err != nil {
			return nil
		}
		switch t := token.(type) {
		case xml.StartElement:
			space, known := spaces[t.Name.Space]
			if t.Name.Space == "" {
				space, known = "svg", true
				if in != nil {
					space = in.Namespace
				}
			}
			if !known || t.Name.Local == "script" {
				if d.Skip() != nil {
					return nil
				}
				continue
			}
			n := &html.Node{Type: html.ElementNode, Data: t.Name.Local, DataAtom: atom.Lookup([]byte(t.Name.Local)), Namespace: space}
			for _, a := range t.Attr {
				if a.Name.Local != "xmlns" && (a.Name.Space == "" || a.Name.Local == "href") {
					n.Attr = append(n.Attr, html.Attribute{Key: a.Name.Local, Val: a.Value})
				}
			}
			if in != nil {
				in.AppendChild(n)
			} else if root != nil || space != "svg" || n.Data != "svg" {
				return nil
			} else {
				root = n
			}
			in = n
		case xml.EndElement:
			in = in.Parent
		case xml.CharData:
			if in != nil {
				in.AppendChild(&html.Node{Type: html.TextNode, Data: string(t)})
			}
		}
	}
}
