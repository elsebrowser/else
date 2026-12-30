package main

import (
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
)

func save(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err = encoder.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func loadReference(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return decodeReference(f)
}

func decodeReference(f io.ReadSeeker) (image.Image, error) {
	cfg, err := png.DecodeConfig(f)
	if err != nil {
		return nil, err
	}
	if _, err = parseSize(fmt.Sprintf("%dx%d", cfg.Width, cfg.Height)); err != nil {
		return nil, err
	}
	if _, err = f.Seek(0, 0); err != nil {
		return nil, err
	}
	return png.Decode(f)
}
