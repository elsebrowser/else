//go:build !renderer

package forms

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/textproto"
	"strings"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

// File values contain only the basename. Only multipart carries file bytes.
func Post(sub *ipc.Submission, encoding string) (io.Reader, string, int64, error) {
	fields := sub.Fields
	var body strings.Builder
	switch encoding {
	case "text/plain":
		for _, f := range fields {
			body.WriteString(lineBreaks(f.Name) + "=" + lineBreaks(f.Value) + "\r\n")
		}
		return strings.NewReader(body.String()), encoding, int64(body.Len()), nil
	case "multipart/form-data":
		size, err := sub.UploadSize()
		if err != nil {
			return nil, "", 0, err
		}
		if size > 0 && sub.Stream == nil {
			return nil, "", 0, errors.New("missing file stream")
		}
		// Buffer just the boundaries, headers and text. Interleave the file
		// readers so HTTP pulls bytes on demand with an exact Content-Length.
		var parts []io.Reader
		flush := func() {
			size += int64(body.Len())
			parts = append(parts, strings.NewReader(body.String()))
			body.Reset()
		}
		w := multipart.NewWriter(&body)
		escape := strings.NewReplacer("\r", "%0D", "\n", "%0A", "\"", "%22")
		for _, f := range fields {
			h := make(textproto.MIMEHeader)
			disposition := `form-data; name="` + escape.Replace(lineBreaks(f.Name)) + `"`
			if f.File != nil {
				disposition += `; filename="` + escape.Replace(f.Value) + `"`
				typ, _, err := mime.ParseMediaType(f.File.Type)
				if err != nil || !strings.Contains(typ, "/") {
					typ = "application/octet-stream"
				}
				h.Set("Content-Type", typ)
			}
			h.Set("Content-Disposition", disposition)
			part, err := w.CreatePart(h)
			if err != nil {
				return nil, "", 0, err
			}
			if f.File != nil {
				flush()
				if f.File.Size > 0 {
					parts = append(parts, io.LimitReader(sub.Stream, f.File.Size))
				}
			} else {
				_, err = part.Write([]byte(lineBreaks(f.Value)))
			}
			if err != nil {
				return nil, "", 0, err
			}
		}
		if err := w.Close(); err != nil {
			return nil, "", 0, err
		}
		flush()
		reader := io.MultiReader(parts...)
		if sub.Stream != nil {
			// HTTP may close the body concurrently with a blocked Read on
			// cancellation or an early response. Release the pipe in either case.
			reader = struct {
				io.Reader
				io.Closer
			}{reader, sub.Stream}
		}
		return reader, w.FormDataContentType(), size, nil
	default:
		encoded := Encode(fields)
		return strings.NewReader(encoded), "application/x-www-form-urlencoded", int64(len(encoded)), nil
	}
}
