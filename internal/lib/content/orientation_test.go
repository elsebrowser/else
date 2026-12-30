package content

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"testing"
)

func TestOrientation(t *testing.T) {
	tiff := "MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00"
	little := "II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x08\x00\x00\x00"
	png := "\x89PNG\r\n\x1a\n"
	var packed bytes.Buffer
	z := zlib.NewWriter(&packed)
	fmt.Fprintf(z, "\nexif\n      32\n%x\n", "Exif\x00\x00"+tiff)
	z.Close()
	text := func(kind, data string) string {
		data = "Raw profile type exif\x00" + data
		return string(binary.BigEndian.AppendUint32(nil, uint32(len(data)))) + kind + data + "crc!"
	}
	exif, pixels := "\x00\x00\x00\x16eXIf"+tiff+"crc!", "\x00\x00\x00\x00IDATcrc!"
	for _, tc := range []struct {
		name, media, body string
		want              int
	}{
		{"jpeg", "image/jpeg", "\xff\xd8\xff\xe0\x00\x04ab\xff\xe1\x00\x1eExif\x00\x00" + tiff, 6},
		{"the other byte order", "image/jpeg", "\xff\xd8\xff\xe1\x00\x1eExif\x00\x00" + little, 8},
		{"cut short", "image/jpeg", "\xff\xd8\xff\xe1\x00\x1eExif\x00\x00MM", 1},
		{"no length", "image/jpeg", "\xff\xd8\xff\xe1\x00\x00\xff\xe1", 1},
		{"after the pixels", "image/jpeg", "\xff\xd8\xff\xda\x00\x02\xff\xe1\x00\x1eExif\x00\x00" + tiff, 1},
		{"png", "image/png", png + exif + pixels, 6},
		{"png with packed text", "image/png", png + text("zTXt", "\x00"+packed.String()) + pixels, 6},
		{"png with plain text", "image/png", png + text("tEXt", fmt.Sprintf("\nexif\n 26\n%x", tiff)) + pixels, 6},
		{"png with spoilt text", "image/png", png + text("zTXt", "\x00"+packed.String()[:20]) + text("tEXt", "\nexif\n 2\nzz") + pixels, 1},
		{"late png", "image/png", png + pixels + exif, 1},
		{"a directory outside", "image/png", png + "\x00\x00\x00\x08eXIfMM\x00*\xff\xff\xff\xff", 1},
		{"no value", "image/jpeg", "\xff\xd8", 1},
	} {
		if got := Orientation([]byte(tc.body), tc.media); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestTurn(t *testing.T) {
	// The pixels are abc over def.
	img := image.NewGray(image.Rect(0, 0, 3, 2))
	copy(img.Pix, "abcdef")
	for i, want := range []string{"abc/def", "cba/fed", "fed/cba", "def/abc", "ad/be/cf", "da/eb/fc", "fc/eb/da", "cf/be/ad"} {
		out, got := Turn(img, i+1), ""
		for y := range out.Bounds().Dy() {
			if y > 0 {
				got += "/"
			}
			for x := range out.Bounds().Dx() {
				got += string(rune(color.GrayModel.Convert(out.At(x, y)).(color.Gray).Y))
			}
		}
		if got != want {
			t.Errorf("%d: got %s, want %s", i+1, got, want)
		}
	}
}

func TestOrientationMetadataValidity(t *testing.T) {
	valid := []byte("MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00")
	for _, at := range []int{0, 3, 17} {
		bad := bytes.Clone(valid)
		bad[at] ^= 1
		if orientation(bad) != 1 {
			t.Errorf("accepted invalid TIFF field at %d", at)
		}
	}
	const prefix = "Raw profile type exif\x00\x00"
	var b bytes.Buffer
	z := zlib.NewWriter(&b)
	fmt.Fprintf(z, "exif 22 %x", valid)
	z.Write(bytes.Repeat([]byte(" "), 1<<18))
	z.Close()
	if rawProfile("zTXt", append([]byte(prefix), b.Bytes()...)) != nil {
		t.Error("accepted oversized profile prefix")
	}
}
