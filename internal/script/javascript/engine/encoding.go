package engine

import (
	"context"
	_ "embed"
	"strings"
	"unicode/utf8"

	"github.com/hajimehoshi/ekuma"
)

//go:embed encoding.js
var encodingAPI string

func installEncoding(ctx context.Context, vm *ekuma.Realm) error {
	encode := vm.FuncOf("encodeUTF8", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		// Ekuma replaces unpaired UTF-16 surrogates during conversion.
		s := args[0].String()
		if len(args) == 1 {
			return vm.NewArrayBuffer([]byte(s)), nil
		}
		limit := args[2].Int()
		end := min(len(s), limit)
		for end > 0 && end < len(s) && !utf8.RuneStart(s[end]) {
			end--
		}
		read := 0
		for _, r := range s[:end] {
			read++
			if r > 0xffff {
				read++
			}
		}
		written := ekuma.CopyBytesToJS(args[1], []byte(s[:end]))
		return map[string]any{"read": read, "written": written}, nil
	})
	decode := vm.FuncOf("decodeUTF8", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		buf := make([]byte, args[1].Int())
		n := ekuma.CopyBytesToGo(buf, args[0])
		text, tail, ok := decodeUTF8(buf[:n], args[2].Bool(), args[3].Bool())
		if !ok {
			return nil, nil
		}
		return map[string]any{"text": text, "pending": len(tail)}, nil
	})
	if err := vm.Global().Set(ctx, "encodeUTF8", encode); err != nil {
		return err
	}
	if err := vm.Global().Set(ctx, "decodeUTF8", decode); err != nil {
		return err
	}
	if err := vm.Global().Set(ctx, "binaryString", vm.FuncOf("binaryString", binaryString)); err != nil {
		return err
	}
	return builtin(ctx, vm, "encoding.js", encodingAPI)
}

// Replace each malformed prefix once. A valid but incomplete prefix can
// span calls when streaming, so leave those final bytes for the next chunk.
func decodeUTF8(b []byte, stream, fatal bool) (string, []byte, bool) {
	if utf8.Valid(b) {
		return string(b), nil, true
	}
	var out strings.Builder
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n == 1 {
			if stream && !utf8.FullRune(b) {
				break
			}
			if fatal {
				return "", nil, false
			}
			for n < len(b) && !utf8.FullRune(b[:n+1]) {
				n++
			}
		}
		out.WriteRune(r)
		b = b[n:]
	}
	return out.String(), b, true
}
