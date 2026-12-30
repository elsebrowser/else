package content

import (
	"encoding/base64"
	"strings"

	"github.com/elsebrowser/else/internal/lib/weburl"
)

// InlineDocument decodes a data URL if it has the requested media type.
func InlineDocument(address, media string) *Document {
	address = strings.TrimSpace(address)
	if len(address) < 5 || !strings.EqualFold(address[:5], "data:") {
		return nil
	}
	head, text, ok := strings.Cut(address[5:], ",")
	kind, _, _ := strings.Cut(head, ";")
	if !ok || !strings.EqualFold(strings.TrimSpace(kind), media) {
		return nil
	}
	body := weburl.Unescape(text)
	if strings.HasSuffix(strings.ToLower(head), ";base64") {
		decoded, err := base64.StdEncoding.DecodeString(body)
		if err != nil {
			return nil
		}
		body = string(decoded)
	}
	return &Document{Body: []byte(body), MediaType: media}
}

// FrameData decodes a static HTML frame within the remaining frame budget.
func FrameData(src string, budget int64) []byte {
	src, _, _ = strings.Cut(src, "#")
	if int64(len(src)) > 4*budget+128 {
		return nil
	}
	doc := InlineDocument(src, "text/html")
	if doc == nil || int64(len(doc.Body)) > budget {
		return nil
	}
	return doc.Body
}
