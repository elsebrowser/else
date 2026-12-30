package content

import (
	"encoding/base64"
	"net/url"
	"strings"

	"github.com/elsebrowser/else/internal/lib/weburl"
)

// InlineImage reads the image that an address holds.
func InlineImage(u *url.URL) *Document {
	header, text, _ := strings.Cut(u.Opaque, ",")
	media, parameters, _ := strings.Cut(strings.ToLower(header), ";")
	text = weburl.Unescape(text)
	body := []byte(text)
	if strings.HasSuffix(strings.TrimSpace(parameters), "base64") {
		// White space and the padding at the end are optional.
		text = strings.TrimRight(strings.Join(strings.Fields(text), ""), "=")
		var err error
		if body, err = base64.RawStdEncoding.DecodeString(text); err != nil {
			return nil
		}
	}
	doc := &Document{Body: body, MediaType: strings.TrimSpace(media)}
	if doc.MediaType == "image/svg+xml" && len(body) > MaxSVGBytes {
		return nil
	}
	return doc
}
