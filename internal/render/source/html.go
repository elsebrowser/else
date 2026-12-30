package source

import (
	"bytes"
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/elsebrowser/else/internal/lib/ipc"

	"golang.org/x/net/html"
)

// Only scan attributes within a start tag already delimited by the HTML tokenizer.
var sourceAttribute = regexp.MustCompile(`[\t\n\f\r ]+([^\s=/>]+)(?:\s*=\s*("[^"]*"|'[^']*'|[^\s>]+))?`)

// Track UTF-16 offsets for AppKit, including text with no formatting.
type syntaxRanges struct {
	offset int
	spans  []ipc.SourceSpan
}

func (r *syntaxRanges) add(data []byte, kind string) {
	start := r.offset
	for _, ch := range string(data) {
		r.offset += utf16.RuneLen(ch)
	}
	if kind != "" && r.offset > start {
		r.spans = append(r.spans, ipc.SourceSpan{Start: start, Length: r.offset - start, Kind: kind})
	}
}

func writeStartTag(raw []byte, write func([]byte, string)) {
	pos := 0
	for _, match := range sourceAttribute.FindAllSubmatchIndex(raw, -1) {
		write(raw[pos:match[2]], "tag")
		write(raw[match[2]:match[3]], "attribute")
		pos = match[3]
		if match[4] >= 0 {
			write(raw[pos:match[4]], "tag")
			write(raw[match[4]:match[5]], "value")
			pos = match[5]
		}
	}
	write(raw[pos:], "tag")
}

// Keep the original token bytes, including case, quotes and entity references.
// The formatted view adds line breaks around structural elements, leaving mixed
// inline content and whitespace-sensitive regions intact.
func HTML(src []byte, formatted bool) ipc.SourceView {
	var out strings.Builder
	out.Grow(len(src))
	ranges := syntaxRanges{spans: []ipc.SourceSpan{}}
	write := func(data []byte, kind string) {
		out.Write(data)
		ranges.add(data, kind)
	}
	z := html.NewTokenizer(bytes.NewReader(src))
	var preserve, language string
	var whitespace []byte
	depth := 0
	afterBlock := false
	for {
		token := z.Next()
		if token == html.ErrorToken {
			// A truncated last tag is still part of the source.
			out.Write(src)
			break
		}
		size := len(z.Raw())
		raw := src[:size]
		src = src[size:]
		name, _ := z.TagName()
		tag := string(name)
		if formatted && preserve == "" {
			block := sourceBlock(tag) || token == html.DoctypeToken || token == html.CommentToken
			closing := token == html.EndTagToken
			if block && closing && depth > 0 {
				depth--
			}
			// Keep separators between inline elements, replacing only whitespace
			// at structural line breaks.
			if token == html.TextToken && len(bytes.Trim(raw, " \t\r\n\f")) == 0 {
				whitespace = raw
				continue
			}
			if out.Len() > 0 && (afterBlock || (block && !closing)) {
				// Limit indentation growth on pathological nesting.
				indent := 2 * min(depth, 32)
				out.WriteByte('\n')
				out.WriteString(strings.Repeat(" ", indent))
				ranges.offset += 1 + indent
			} else if !block && out.Len() > 0 {
				write(whitespace, "")
			}
			whitespace = nil
			afterBlock = block && (token != html.StartTagToken || sourceVoidBlock(tag))
			if block && !afterBlock {
				depth++
			}
			if token == html.StartTagToken {
				switch tag {
				case "pre", "textarea", "script", "style", "title", "xmp":
					preserve = tag
				}
			}
		} else if preserve != "" && token == html.EndTagToken && tag == preserve {
			preserve = ""
			afterBlock = sourceBlock(tag)
			if afterBlock && depth > 0 {
				depth--
			}
		}
		switch token {
		case html.StartTagToken, html.SelfClosingTagToken:
			if tag == "script" || tag == "style" {
				language = tag
				for {
					key, value, more := z.TagAttr()
					if string(key) == "type" {
						language = sourceLanguage(tag, string(value))
						break
					}
					if !more {
						break
					}
				}
			}
			writeStartTag(raw, write)
		case html.EndTagToken:
			language = ""
			write(raw, "tag")
		case html.TextToken:
			if language != "" {
				writeEmbedded(raw, language, write)
			} else {
				write(raw, "")
			}
		case html.CommentToken, html.DoctypeToken:
			write(raw, "comment")
		default:
			write(raw, "")
		}
	}
	return ipc.SourceView{Text: out.String(), Spans: ranges.spans}
}

func sourceBlock(name string) bool {
	switch name {
	case "html", "head", "body", "title", "style", "script", "noscript", "template",
		"article", "section", "header", "footer", "main", "nav", "aside", "address", "div", "p", "pre", "blockquote",
		"h1", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "li", "dl", "dt", "dd", "figure", "figcaption",
		"table", "thead", "tbody", "tfoot", "tr", "th", "td", "form", "fieldset", "legend", "details", "summary", "select", "option":
		return true
	}
	return sourceVoidBlock(name)
}

func sourceVoidBlock(name string) bool {
	switch name {
	case "base", "meta", "link", "hr":
		return true
	}
	return false
}
