package client

import (
	"bytes"
	"fmt"
	"mime"
	"net/http"
	"strings"

	"github.com/elsebrowser/else/internal/lib/ipc"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Inspect only bytes already read by the loader. Never fetch a missing body
// or send unredacted source through the progress pipe.
const maxTraceBody = 128 << 10

func (b *observedBody) beginTrace(kind string, req *http.Request, resp *http.Response) {
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	trace := &ipc.LocalResponse{Method: req.Method, Kind: kind, Protocol: resp.Proto, Media: media}
	b.info.LocalResponse = trace
	if cached, ok := resp.Body.(*cachedBody); ok {
		trace.Cache = "local"
		if cached.revalidated {
			trace.Cache = "revalidated (304)"
		}
	}
	if req.Method != http.MethodGet {
		return
	}
	switch kind {
	case "Document", "Frame":
		if media != "text/html" {
			return
		}
	case "Script", "Module":
		switch media {
		case "text/javascript", "application/javascript", "text/ecmascript", "application/ecmascript":
		default:
			return
		}
	default:
		return
	}
	b.capture = []byte{}
}

func (b *observedBody) finishTrace() {
	t := b.info.LocalResponse
	if len(b.capture) == 0 {
		return
	}
	var out strings.Builder
	if t.Media == "text/html" {
		t.Summary = strings.TrimSpace(t.Summary + " " + traceHTML(&out, b.capture))
	} else {
		traceScript(&out, b.capture)
	}
	if b.info.Bytes > int64(len(b.capture)) || out.Len() > maxTraceBody || !b.complete {
		t.Summary = strings.TrimSpace(t.Summary + " [partial]")
	}
	t.Body = out.String()[:min(out.Len(), maxTraceBody)]
	b.capture = nil
}

const restriction = "access is temporarily restricted"

// Keep only fixed structural names. A cookie or a URL may be echoed in
// arbitrary text, attributes, comments or inline data, not only in forms.
func traceHTML(out *strings.Builder, src []byte) string {
	z := html.NewTokenizer(bytes.NewReader(src))
	var inline, external int
	var script, style bool
	var text strings.Builder
	for {
		switch z.Next() {
		case html.ErrorToken:
			message := strings.Contains(strings.Join(strings.Fields(text.String()), " "), restriction)
			literal := strings.Contains(strings.ToLower(string(src)), restriction)
			return fmt.Sprintf("script tags inline=%d external=%d restriction in HTML text=%t literal in source=%t", inline, external, message, literal)
		case html.StartTagToken, html.SelfClosingTagToken, html.EndTagToken:
			token := z.Token()
			end := token.Type == html.EndTagToken
			name := token.DataAtom.String()
			if name == "" {
				name = "unknown"
			}
			out.WriteByte('<')
			if end {
				out.WriteByte('/')
			}
			out.WriteString(name)
			switch token.DataAtom {
			case atom.Script:
				script = !end
				if script {
					remote := false
					for _, attr := range token.Attr {
						if attr.Key == "src" {
							remote = true
							break
						}
					}
					if remote {
						external++
						out.WriteString(" src=\"[redacted]\"")
					} else {
						inline++
					}
				}
			case atom.Style:
				style = !end
			}
			out.WriteString(">\n")
		case html.TextToken:
			data := z.Text()
			if script {
				traceScript(out, data)
				out.WriteByte('\n')
				continue
			}
			if style || len(bytes.TrimSpace(data)) == 0 {
				continue
			}
			value := strings.ToLower(string(data))
			text.WriteString(value)
			text.WriteByte(' ')
			if strings.Contains(strings.Join(strings.Fields(value), " "), restriction) {
				out.WriteString("Access is temporarily restricted\n")
			} else {
				out.WriteString("[text]\n")
			}
		}
	}
}

// Keep the shape of scripts including inline configuration, never their
// identifiers or values. Emit only punctuation and a small fixed vocabulary.
func traceScript(out *strings.Builder, src []byte) {
	for len(src) > 0 {
		i := bytes.IndexAny(src, "{}[]();=,: \n\t")
		if i < 0 {
			i = len(src)
		}
		if i > 0 {
			word := string(src[:i])
			switch word {
			case "if", "else", "return", "function", "var", "let", "const", "try", "catch", "throw", "new", "async", "await":
				out.WriteString(word)
			default:
				out.WriteByte('_')
			}
		}
		if i == len(src) {
			return
		}
		out.WriteByte(src[i])
		src = src[i+1:]
	}
}
