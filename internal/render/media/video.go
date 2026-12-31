package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/elsebrowser/else/internal/lib/worker"
	"github.com/elsebrowser/else/internal/network/client"
)

var ErrVideoFrame = errors.New("video preview unavailable")

func Path() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "else-media")
}

// Never let a request choose a path or pass a playlist URL to AVFoundation.
// The parent owns cleanup even when cancellation kills the decoder.
func ExtractFrame(ctx context.Context, decoder string, movie []byte) (image.Image, []byte, error) {
	if !validMovie(movie) {
		return nil, nil, ErrVideoFrame
	}
	suffix := ".mp4"
	if string(movie[8:12]) == "qt  " {
		suffix = ".mov"
	}
	f, err := os.CreateTemp("", "else-preview-*"+suffix)
	if err != nil {
		return nil, nil, ErrVideoFrame
	}
	defer os.Remove(f.Name())
	_, err = f.Write(movie)
	if f.Close() != nil || err != nil {
		return nil, nil, ErrVideoFrame
	}
	cmd := exec.CommandContext(ctx, decoder, f.Name())
	return readFrame(ctx, cmd)
}

// Preview passes only bounded bytes to the independently sandboxed helper.
func Preview(ctx context.Context, open worker.Launcher, movie []byte) (image.Image, error) {
	if !validMovie(movie) {
		return nil, ErrVideoFrame
	}
	if open != nil {
		p, err := open(worker.Movie)
		if err != nil {
			return nil, err
		}
		defer p.Close()
		stop := context.AfterFunc(ctx, p.Close)
		defer stop()
		if _, err = p.In.Write(movie); err != nil {
			return nil, err
		}
		p.In.Close()
		return readPixels(p.Out)
	}
	cmd := exec.CommandContext(ctx, Path(), "--movie")
	cmd.Stdin = bytes.NewReader(movie)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	var out previewBuffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, ErrVideoFrame
	}
	return readPixels(&out.buf)
}

// The one-shot movie worker sends two big-endian dimensions and exactly
// one tightly packed premultiplied sRGB RGBA frame, followed by EOF.
func readPixels(r io.Reader) (image.Image, error) {
	var header [8]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, ErrVideoFrame
	}
	w, h := binary.BigEndian.Uint32(header[:]), binary.BigEndian.Uint32(header[4:])
	if w == 0 || h == 0 || w > 640 || h > 360 {
		return nil, ErrVideoFrame
	}
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	if _, err := io.ReadFull(r, img.Pix); err != nil {
		return nil, ErrVideoFrame
	}
	if _, err := io.ReadFull(r, header[:1]); err != io.EOF {
		return nil, ErrVideoFrame
	}
	return img, nil
}

func readFrame(ctx context.Context, cmd *exec.Cmd) (image.Image, []byte, error) {
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	var out previewBuffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, ErrVideoFrame
	}
	return decodePreview(out.buf.Bytes())
}

func decodePreview(data []byte) (image.Image, []byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 640 || cfg.Height > 360 {
		return nil, nil, ErrVideoFrame
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, nil, ErrVideoFrame
	}
	return img, data, nil
}

type previewBuffer struct{ buf bytes.Buffer }

func (b *previewBuffer) Write(p []byte) (int, error) {
	if len(p) > (2<<20)-b.buf.Len() {
		return 0, io.ErrShortWrite
	}
	return b.buf.Write(p)
}

func validMovie(movie []byte) bool {
	if len(movie) < 16 || len(movie) > client.MaxVideoBytes || string(movie[4:8]) != "ftyp" {
		return false
	}
	size := binary.BigEndian.Uint32(movie)
	return size >= 16 && size <= uint32(len(movie))
}
