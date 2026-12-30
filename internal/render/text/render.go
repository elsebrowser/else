package text

import (
	"html"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/dom/document"
)

// MaxOutputBytes includes the trailing newline written by the CLI.
var MaxOutputBytes = 1 << 20 // 1 MiB

// Render formats a page for plain-text output.
func Render(page document.Page) string {
	return render(page, 0)
}

// Linked renders the same text for an HTML pre element. Only generated
// markers and references become links, never bracketed numbers in page text.
func Linked(page document.Page, maxLinks int) string {
	return render(page, maxLinks)
}

func render(page document.Page, maxLinks int) string {
	var parts []string
	refs := references{linked: maxLinks > 0}
	if page.Title != "" {
		parts = append(parts, refs.escape(page.Title))
	}
	ranked := make(map[int]bool)
	for row, detail := range RankedRows(page) {
		ranked[row.BodyStart] = detail.Node != nil
	}
	for i := 0; i < len(page.Body); i++ {
		line := refs.block(page.Body[i])
		if detail, ok := ranked[i]; ok && i+1 < len(page.Body) {
			indent := strings.Repeat(" ", len(line)+1)
			i++
			line += " " + refs.block(page.Body[i])
			if detail && i+1 < len(page.Body) {
				i++
				line += "\n" + indent + refs.block(page.Body[i])
			}
		}
		parts = append(parts, line)
	}
	// Give inline numbers priority if duplicating every link in the
	// reference list would exceed the HTML parser's link budget.
	for i, anchor := range refs.anchors {
		if anchor != "" && refs.count < maxLinks {
			refs.lines[i] = anchor + refs.lines[i] + "</a>"
			refs.count++
		}
	}
	if len(refs.lines) > 0 {
		parts = append(parts, strings.Join(refs.lines, "\n"))
	}
	return sanitize(strings.Join(parts, "\n\n"), true)
}

type references struct {
	lines, anchors []string
	linked         bool
	count          int
}

func (refs *references) escape(value string) string {
	if refs.linked {
		return html.EscapeString(value)
	}
	return value
}

func (refs *references) block(b document.Block) string {
	if len(b.Links) > 0 {
		var out strings.Builder
		start := 0
		for _, link := range b.Links {
			marker := "[" + strconv.Itoa(len(refs.lines)+1) + "]"
			destination := link.Href
			if link.URL != nil {
				destination = link.URL.Redacted()
			}
			reference := marker + " " + refs.escape(Diagnostic(destination))
			if refs.linked {
				anchor := ""
				if link.URL != nil && link.URL.User == nil {
					anchor = `<a href="` + html.EscapeString(link.URL.String()) + `">`
					marker = anchor + marker + "</a>"
					refs.count++
				}
				refs.anchors = append(refs.anchors, anchor)
			}
			refs.lines = append(refs.lines, reference)
			out.WriteString(refs.escape(b.Text[start:link.Offset]))
			out.WriteString(marker + " ")
			start = link.Offset
		}
		out.WriteString(refs.escape(b.Text[start:]))
		b.Text = out.String()
	} else {
		b.Text = refs.escape(b.Text)
	}
	if b.Heading > 0 {
		return strings.Repeat("#", b.Heading) + " " + b.Text
	}
	if len(b.Items) == 0 {
		return b.Text
	}
	var lines []string
	for _, item := range b.Items {
		marker := "- "
		if item.Ordered {
			marker = strconv.Itoa(item.Number) + ". "
		}
		indent := strings.Repeat(" ", len(marker))
		if len(item.Blocks) == 0 {
			lines = append(lines, strings.TrimSpace(marker))
		}
		for i, part := range item.Blocks {
			prefix := indent
			if i == 0 {
				prefix = marker
			} else if len(part.Items) == 0 {
				lines = append(lines, "")
			}
			for _, line := range strings.Split(refs.block(part), "\n") {
				lines = append(lines, strings.TrimRight(prefix+line, " "))
				prefix = indent
			}
		}
	}
	return strings.Join(lines, "\n")
}
