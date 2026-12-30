package engine

import (
	"encoding/base64"
	"net/url"
	"strings"

	"github.com/elsebrowser/else/internal/css/fontface"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/render/typography/webfont"
	"github.com/elsebrowser/else/internal/script/protocol"

	"github.com/hajimehoshi/ekuma"
)

// maxFontData limits the fonts that a page's scripts make out of bytes. They
// travel inside the page's text, which has a limit of its own.
const maxFontData = 768 << 10

// fontSources lists the whole addresses that the src of a font face gives.
func (d *dom) fontSources(src, from string) []any {
	base, err := url.Parse(from)
	if err != nil {
		return nil
	}
	sources := fontface.Sources(src, base, d.upgrade)
	out := make([]any, len(sources))
	for i, u := range sources {
		out[i] = u.String()
	}
	return out
}

// holdsFont is whether the page already has the font at an address, or the
// address is the font itself.
func (d *dom) holdsFont(address string) bool {
	u, err := url.Parse(address)
	return err == nil && (u.Scheme == "data" || d.window.Fonts[address] != nil) && d.font(u) != nil
}

// addFont takes in the font at an address, with which the page is measured from
// then on. It is false for one that can't draw text.
func (d *dom) addFont(address string, data ekuma.Value) bool {
	u, err := url.Parse(address)
	body := fontBytes(data, protocol.MaxFont)
	if err != nil || body == nil || d.window.Fonts[address] == nil && len(d.window.Fonts) >= webfont.MaxPageFaces {
		return false
	}
	d.loaded(nil, map[string]*content.Document{address: webfont.Document(body)})
	if d.font(u) == nil {
		delete(d.window.Fonts, address)
		return false
	}
	return true
}

// fontData is the address that holds the bytes of a font, or nil if they are not
// those of one.
func (d *dom) fontData(data ekuma.Value) any {
	body := fontBytes(data, maxFontData-d.fontDataSize)
	if body == nil {
		return nil
	}
	doc := webfont.Document(body)
	address := "data:" + doc.MediaType + ";base64," + base64.StdEncoding.EncodeToString(body)
	if !d.holdsFont(address) {
		return nil
	}
	d.fontDataSize += len(body)
	d.loaded(nil, nil)
	return address
}

func fontBytes(data ekuma.Value, limit int) []byte {
	if limit <= 0 {
		return nil
	}
	body := make([]byte, limit+1)
	n := ekuma.CopyBytesToGo(body, data)
	if n == 0 || n > limit {
		return nil
	}
	return append([]byte(nil), body[:n]...)
}

// fontUsed is whether an element that is shown names a font family.
func (d *dom) fontUsed(family string) (bool, error) {
	if _, _, err := d.computed(d.nodes[1], ""); err != nil {
		return false, err
	}
	family = strings.ToLower(family)
	for _, c := range d.styles {
		for key := range c.FontKeys {
			if key.Family == family && c.Display != style.None {
				return true, nil
			}
		}
	}
	return false, nil
}
