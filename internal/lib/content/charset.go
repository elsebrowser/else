package content

import (
	"bytes"
	"mime"

	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

// StyleText returns a style sheet as UTF-8. A byte order mark names its
// encoding first, then the Content-Type and then an @charset rule.
// https://drafts.csswg.org/css-syntax-3/#input-byte-stream
func StyleText(body []byte, contentType string) []byte {
	name := styleEncoding(body, contentType)
	e, err := htmlindex.Get(name)
	if err != nil {
		return body
	}
	out, _, err := transform.Bytes(unicode.BOMOverride(e.NewDecoder()), body)
	if err != nil {
		return body
	}
	return out
}

// UTF8Style reports whether the sheet declares UTF-8 or defaults to it.
func UTF8Style(body []byte, contentType string) bool {
	if bytes.HasPrefix(body, []byte("\uFEFF")) {
		return true
	}
	enc, _ := htmlindex.Get(styleEncoding(body, contentType))
	return enc == unicode.UTF8
}

func styleEncoding(body []byte, contentType string) string {
	name := "utf-8"
	if _, params, err := mime.ParseMediaType(contentType); err == nil && known(params["charset"]) {
		name = params["charset"]
	} else if rest, ok := bytes.CutPrefix(body, []byte(`@charset "`)); ok {
		label, _, found := bytes.Cut(rest[:min(len(rest), 1024)], []byte(`";`))
		if found && known(string(label)) {
			name = string(label)
			// The rule was read as single bytes, so this can't be true.
			if e, _ := htmlindex.Get(name); e == utf16le || e == utf16be {
				name = "utf-8"
			}
		}
	}
	return name
}

var (
	utf16le, _ = htmlindex.Get("utf-16le")
	utf16be, _ = htmlindex.Get("utf-16be")
)

func known(label string) bool {
	_, err := htmlindex.Get(label)
	return err == nil
}
