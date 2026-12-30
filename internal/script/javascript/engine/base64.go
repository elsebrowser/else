package engine

import (
	"context"
	"encoding/base64"
	"strings"

	"github.com/hajimehoshi/ekuma"
)

// A binary string maps each code unit to a byte, without UTF-8 encoding.
func binaryString(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
	s := args[0].String()
	if args[1].Bool() {
		data := make([]byte, 0, len(s))
		for _, r := range s {
			if r > 255 {
				return nil, nil
			}
			data = append(data, byte(r))
		}
		return base64.StdEncoding.EncodeToString(data), nil
	}
	s = strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\n', '\r', '\f':
			return -1
		}
		return r
	}, s)
	codec := base64.RawStdEncoding
	if len(s)%4 == 0 {
		codec = base64.StdEncoding
	}
	data, err := codec.DecodeString(s)
	if err != nil {
		return nil, nil
	}
	var result strings.Builder
	result.Grow(len(data))
	for _, b := range data {
		result.WriteRune(rune(b))
	}
	return result.String(), nil
}
