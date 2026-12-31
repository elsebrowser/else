package document

import (
	"net/url"
	"strings"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/policy"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/lib/weburl"

	"golang.org/x/net/html"
)

// Page retains the original DOM alongside a snapshot of the readable content.
type Page struct {
	Feed                 *content.Feed
	Certificate          *content.Certificate `json:"-"`
	Search               *content.Search
	Upgrade              weburl.Upgrade
	Alternates           map[string]string // Advertised URLs keyed by toolbar format.
	UserCSS              []string          // Browser styles, kept outside the script-visible DOM.
	ScriptSheets         map[string]*content.Document
	ScriptRequests       int
	ScriptBytes          int64
	FormActions          policy.FormActions
	MetaPolicies         []string // Original head policies, before script edits.
	ResponsePolicies     []string // Retain CSP across native view changes.
	Scripted             bool     // Scripts are on for the page, whether or not it has any.
	FromForm             bool     // Keep results out of persistent history, including on reload.
	Source               []byte   // Original UTF-8 response body before parsing.
	FetchTime, ParseTime time.Duration
	MediaType            string
	BodyBytes            int // Decoded response size before parsing.
	DOM                  *html.Node
	URL                  *url.URL // Final URL after redirects.
	BaseURL              *url.URL // Effective base for relative references.
	Refresh              *url.URL // Where a meta refresh with no delay sends the reader.
	Title                string
	Body                 []Block
	ResourceLinks        []*html.Node // Link elements collected in the image discovery pass.
	Images               []Image
	Tables               []*Table
}

// A Block represents a unit of readable content in document order.
// Explicit line breaks are retained in Text.
type Block struct {
	Text           string
	Heading        int
	QuoteDepth     int
	Preformatted   bool
	HorizontalRule bool
	Items          []Item
	Links          []Link
	Spans          []Span
}

// Link marks the start of an anchor in a block's text.
type Link struct {
	Offset int      // UTF-8 byte offset in Block.Text
	Href   string   // Original href attribute.
	URL    *url.URL // Resolved destination, nil if unsupported or invalid.
}

type Item struct {
	Number  int
	Ordered bool
	Blocks  []Block
}

// Image describes an img element or video poster without loading its source.
type Image struct {
	Node   *html.Node
	Src    string
	URL    *url.URL
	Alt    string
	HasAlt bool
}

// Span identifies a formatted run by half-open byte offsets in Block.Text.
type Span struct {
	Start, End int
	Format
}

type Format struct {
	Strong, Emphasis bool
	Code             bool
	Quoted           bool
	Bold, Italic     bool
}

// Table groups cell content without removing it from the page's reading order.
type Table struct {
	// Half-open range of top-level body blocks occupied by the cells.
	// Empty for tables nested in lists or other tables.
	BodyStart, BodyEnd int
	Node               *html.Node
	Rows               []Row
}

type Row struct {
	BodyStart int // First block in Page.Body, or -1 inside a list.
	Node      *html.Node
	Cells     []Cell
}

type Cell struct {
	Node   *html.Node
	Header bool
	Blocks []Block
}

// PlainText decodes literal text and normalises line endings.
func PlainText(body []byte) string {
	s := strings.ToValidUTF8(string(body), "\uFFFD")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// SetResponsePolicies combines response headers with the original head.
// Image candidates may have been parsed before the headers were available.
func (p *Page) SetResponsePolicies(fields []string) {
	old := p.Upgrade
	p.ResponsePolicies = fields
	p.Upgrade = csp.Parse(fields).Upgrade() || csp.Parse(p.MetaPolicies).Upgrade()
	if p.Upgrade == old {
		return
	}
	for i := range p.Images {
		img := &p.Images[i]
		if strings.TrimSpace(img.Src) != "" {
			img.URL = p.Upgrade.Resolve(p.BaseURL, img.Src)
		}
	}
}
