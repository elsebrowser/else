package content

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/draw"
	"io"
)

// Orientation returns how a picture says that its pixels are to be turned, as
// one of the values 1 to 8 of EXIF. 1 is as they are. In a PNG, what follows
// the pixels doesn't count, as the picture may be shown by then.
func Orientation(body []byte, media string) int {
	switch media {
	case "image/jpeg":
		for i := 2; i+4 <= len(body) && body[i] == 0xff; {
			kind := body[i+1]
			if kind == 0xff { // filler
				i++
				continue
			}
			end := i + 2 + int(binary.BigEndian.Uint16(body[i+2:]))
			if kind == 0xda || end > len(body) || end < i+4 {
				break
			}
			if exif, ok := bytes.CutPrefix(body[i+4:end], []byte("Exif\x00\x00")); ok && kind == 0xe1 {
				return orientation(exif)
			}
			i = end
		}
	case "image/png":
		for i := 8; i+8 <= len(body); {
			size, kind := binary.BigEndian.Uint32(body[i:]), string(body[i+4:i+8])
			if kind == "IDAT" || uint64(size) > uint64(len(body)-i-8) {
				break
			}
			data := body[i+8 : i+8+int(size)]
			if kind == "eXIf" {
				return orientation(data)
			}
			if exif := rawProfile(kind, data); exif != nil {
				return orientation(exif)
			}
			i += 12 + int(size)
		}
	}
	return 1
}

// rawProfile returns the EXIF that a text chunk of a PNG has as hexadecimal
// digits, after its name and length. Pictures had it there before eXIf chunks.
func rawProfile(kind string, data []byte) []byte {
	text, ok := bytes.CutPrefix(data, []byte("Raw profile type exif\x00"))
	if !ok {
		return nil
	}
	const most = 1 << 18
	switch {
	case kind == "zTXt" && len(text) > 0 && text[0] == 0:
		r, err := zlib.NewReader(bytes.NewReader(text[1:]))
		if err != nil {
			return nil
		}
		defer r.Close()
		if text, err = io.ReadAll(io.LimitReader(r, most+1)); err != nil || len(text) > most {
			return nil
		}
	case kind != "tEXt" || len(text) > most:
		return nil
	}
	fields := bytes.Fields(text)
	if len(fields) < 3 {
		return nil
	}
	exif, err := hex.DecodeString(string(bytes.Join(fields[2:], nil)))
	if err != nil {
		return nil
	}
	return bytes.TrimPrefix(exif, []byte("Exif\x00\x00"))
}

// orientation finds the tag in the first directory of a TIFF.
func orientation(b []byte) int {
	if len(b) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if string(b[:2]) == "II" {
		order = binary.LittleEndian
	} else if string(b[:2]) != "MM" {
		return 1
	}
	at := uint64(order.Uint32(b[4:]))
	if order.Uint16(b[2:]) != 42 || at < 8 || at+2 > uint64(len(b)) {
		return 1
	}
	list := b[at+2:]
	for range order.Uint16(b[at:]) {
		if len(list) < 12 {
			break
		}
		const tag, short = 0x112, 3
		if order.Uint16(list) == tag && order.Uint16(list[2:]) == short && order.Uint32(list[4:]) == 1 {
			if v := order.Uint16(list[8:]); v >= 1 && v <= 8 {
				return int(v)
			}
			break
		}
		list = list[12:]
	}
	return 1
}

// TurnedSize returns the size of a picture once it is turned.
func TurnedSize(size image.Point, orientation int) image.Point {
	if orientation >= 5 {
		return image.Pt(size.Y, size.X)
	}
	return size
}

// Turn returns a picture turned as its orientation says.
func Turn(img image.Image, orientation int) image.Image {
	if img == nil || orientation <= 1 {
		return img
	}
	switch img := img.(type) {
	case Blank:
		return NewBlank(TurnedSize(img.Size(), orientation))
	case Shrunk:
		return Shrunk{Rectangle: image.Rectangle{Max: TurnedSize(img.Size(), orientation)}, Pixels: turn(img.Pixels, orientation)}
	}
	return turn(img, orientation)
}

func turn(img image.Image, orientation int) *image.RGBA {
	src := image.NewRGBA(image.Rectangle{Max: img.Bounds().Size()})
	draw.Draw(src, src.Rect, img, img.Bounds().Min, draw.Src)
	out := image.NewRGBA(image.Rectangle{Max: TurnedSize(src.Rect.Size(), orientation)})
	w, h := src.Rect.Dx(), src.Rect.Dy()
	// How far a step to the right and a step down go in the source.
	start, right, down := 0, 1, w
	switch orientation {
	case 2:
		start, right = w-1, -1
	case 3:
		start, right, down = w*h-1, -1, -w
	case 4:
		start, down = w*(h-1), -w
	case 5:
		right, down = w, 1
	case 6:
		start, right, down = w*(h-1), -w, 1
	case 7:
		start, right, down = w*h-1, -w, -1
	case 8:
		start, right, down = w-1, w, -1
	}
	for y := range out.Rect.Dy() {
		row, from := out.Pix[y*out.Stride:], start+y*down
		for x := range out.Rect.Dx() {
			copy(row[4*x:4*x+4], src.Pix[4*from:4*from+4])
			from += right
		}
	}
	return out
}
