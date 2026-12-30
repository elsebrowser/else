package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/render/graphics"
	script "github.com/elsebrowser/else/internal/script/runner"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/unicode"
)

// The engine only resolves HTTPS resources. No request leaves the process.
const origin = "https://web-platform.test"

// unsupported marks tests that this runner cannot judge.
type unsupported string

func (u unsupported) Error() string { return string(u) }

// files serves page resources from the checkout. Media types follow the
// engine's network loader, so formats it refuses there also fail here.
type files struct {
	root        fs.FS
	worker      string            // The else-js binary, or empty to leave scripts unrun.
	workers     *[2]script.Worker // The running workers, the second for pages with modules.
	legacySheet bool              // a stylesheet needs a non-UTF-8 decoder
	scripted    bool              // A frame needs JavaScript.
	ranScripts  bool              // The document ran scripts or event handlers.
	errors      bool              // Print what page scripts throw.
	spent       *time.Duration    // Add the time scripts take to this, when set.
}

func (f *files) report(err error) {
	if f.errors {
		fmt.Fprintln(os.Stderr, "script:", err)
	}
}

var mediaTypes = map[resource.ResourceKind]map[string]string{
	resource.Sheet: {".css": "text/css"},
	resource.Image: {".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp", ".gif": "image/gif", ".svg": "image/svg+xml"},
	resource.Font:  {".woff2": "font/woff2", ".woff": "font/woff", ".ttf": "font/ttf", ".otf": "font/otf"},
	resource.Frame: {".html": "text/html", ".htm": "text/html"},
}

func (f *files) OfflineFrame(u *url.URL) bool { return served(u) }

// within loads files for a frame, which may be on another origin.
type within struct {
	*files
	origin string
}

func (f *files) Within(u *url.URL) graphics.Loader { return within{f, u.Scheme + "://" + u.Host} }

func (w within) Load(ctx context.Context, u *url.URL, kind resource.ResourceKind) *content.Document {
	return w.load(ctx, u, kind, w.origin)
}

func (w within) LoadImage(ctx context.Context, u *url.URL, _ int) *content.Document {
	return w.load(ctx, u, resource.Image, w.origin)
}

func (f *files) Load(ctx context.Context, u *url.URL, kind resource.ResourceKind) *content.Document {
	return f.load(ctx, u, kind, origin)
}

// load reads a file for a page at an origin. An image that takes as long to
// arrive as a test has does not make it into the picture.
func (f *files) load(ctx context.Context, u *url.URL, kind resource.ResourceKind, origin string) *content.Document {
	if ctx.Err() != nil || !served(u) || kind == resource.Font && u.Scheme+"://"+u.Host != origin {
		return nil
	}
	shared := false
	if kind == resource.Image || kind == resource.SharedImage {
		if shared = allowed(u, origin); kind == resource.SharedImage && !shared || imageDelay(u.Query().Get("pipe")) >= 10_000 {
			return nil
		}
		kind = resource.Image
	}
	media := mediaTypes[kind][strings.ToLower(path.Ext(u.Path))]
	if media == "" {
		return nil
	}
	body, err := fs.ReadFile(f.root, strings.TrimPrefix(u.Path, "/"))
	if err != nil {
		return nil
	}
	if kind == resource.Sheet {
		header, _ := f.headers(strings.TrimPrefix(u.Path, "/"))
		if sent, _, err := mime.ParseMediaType(header); err == nil && sent != media {
			return nil
		}
		if !utf8.Valid(body) || !content.UTF8Style(body, header) {
			f.legacySheet = true
			return nil
		}
		body = bytes.TrimPrefix(body, []byte("\uFEFF"))
	}
	if kind == resource.Frame && bytes.Contains(bytes.ToLower(body), []byte("<script")) {
		f.scripted = true
	}
	return &content.Document{URL: u, MediaType: media, Body: body, Shared: shared}
}

var allowPipe = regexp.MustCompile(`(?:^|\|)header\(Access-Control-Allow-Origin,([^)]*)\)`)

// allowed is whether the test server would let a page at an origin read a response.
func allowed(u *url.URL, origin string) bool {
	sent := allowPipe.FindStringSubmatch(u.Query().Get("pipe"))
	return sent != nil && (sent[1] == "*" || sent[1] == origin)
}

func (f *files) headers(name string) (media, language string) {
	// The test server sends the fields in the file beside this one.
	fields, _ := fs.ReadFile(f.root, name+".headers")
	for line := range strings.Lines(string(fields)) {
		name, value, _ := strings.Cut(line, ":")
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "content-type":
			media = strings.TrimSpace(value)
		case "content-language":
			if language != "" {
				language += ","
			}
			language += strings.TrimSpace(value)
		}
	}
	return media, language
}

func (f *files) LoadImage(ctx context.Context, u *url.URL, _ int) *content.Document {
	return f.Load(ctx, u, resource.Image)
}

type reference struct {
	name  string
	match bool
}

type page struct {
	print    bool
	document document.Page
	refs     []reference
	fuzzy    []fuzz
	tested   bool     // The page loads testharness.js.
	harness  *harness // What the harness reported, if it finished.
}

func charset(header string) string {
	_, params, _ := mime.ParseMediaType(header)
	return params["charset"]
}

// The first recognized declaration wins. Unknown labels do not select a
// legacy encoding, and an undeclared page is read as UTF-8.
func legacyHTML(doc *xhtml.Node) bool {
	for n := range doc.Descendants() {
		if n.DataAtom == atom.Body {
			break
		}
		if n.DataAtom != atom.Meta || n.Parent.DataAtom != atom.Head {
			continue
		}
		label, ok := state.Attr(n, "charset")
		if !ok {
			pragma, _ := state.Attr(n, "http-equiv")
			if !strings.EqualFold(pragma, "content-type") {
				continue
			}
			value, _ := state.Attr(n, "content")
			label = charset(value)
		}
		if enc, err := htmlindex.Get(label); err == nil {
			return enc != unicode.UTF8
		}
	}
	return false
}

func (f *files) page(ctx context.Context, name string) (*page, error) {
	if name == "about:blank" {
		doc, err := html.ParseAt(nil, nil)
		return &page{document: doc}, err
	}
	name, query, _ := strings.Cut(name, "?")
	if name == nestedSchemes {
		return nil, unsupported(nestedScripts)
	}
	if name == prerendered {
		return nil, unsupported(prerendering)
	}
	if name == foreignObject || name == foreignFrame {
		return nil, unsupported(foreignScripts)
	}
	if name == webGLFrame {
		return nil, unsupported(needsWebGL)
	}
	if name == manualBalancing {
		return nil, unsupported(manualPaged)
	}
	if name == drawableSpanner {
		return nil, unsupported(needsDrawable)
	}
	if name == customColumns {
		return nil, unsupported(needsCustomLayout)
	}
	if name == quirksAspectRatio {
		return nil, unsupported("requires quirks mode")
	}
	body, err := fs.ReadFile(f.root, name)
	if err != nil {
		return nil, unsupported("missing file")
	}
	if strings.Contains(path.Base(name), ".sub.") && template.Match(body) {
		return nil, unsupported("needs server substitution")
	}
	// The two rowspan checks keep both tables alive. Each added row
	// needs at least a tr and a td. Skip before launching the worker.
	if name == "html/semantics/tabular-data/processing-model-1/span-limits.html" && html.MaxNodes < 2*(65533+65534) {
		return nil, unsupported(fmt.Sprintf("resource limit: rowspan tables exceed %d DOM nodes", html.MaxNodes))
	}
	u, err := url.Parse(origin)
	if err != nil {
		return nil, err
	}
	u.Path, u.RawQuery = "/"+name, query
	if !utf8.Valid(body) {
		return nil, unsupported(otherEncoding)
	}
	// A UTF-8 BOM takes priority over the response header and HTML metadata.
	header, language := f.headers(name)
	checkMeta := false
	if !bytes.HasPrefix(body, []byte("\uFEFF")) {
		enc, err := htmlindex.Get(charset(header))
		if err == nil && enc != unicode.UTF8 {
			return nil, unsupported(otherEncoding)
		}
		if err != nil {
			checkMeta = path.Ext(name) == ".html" || path.Ext(name) == ".htm"
		}
	}
	p := &page{}
	// Scripts run on the parsed tree, before the page is laid out.
	scripts := func(doc *xhtml.Node) (err error) {
		state.SetContentLanguage(doc, language)
		f.installFonts(doc, body)
		if checkMeta && legacyHTML(doc) {
			return unsupported(otherEncoding)
		}
		p.harness, p.tested, err = f.execute(ctx, doc, u)
		if f.legacySheet {
			return unsupported(otherEncoding)
		}
		return err
	}
	switch path.Ext(name) {
	case ".html", ".htm":
		p.document, err = html.ParseWithScripts(body, u, scripts)
	case ".xht", ".xhtml":
		var tree *xhtml.Node
		if tree, err = parseXHTML(body); err != nil {
			return nil, err
		}
		// Keep the XML tree. Reparsing it as HTML would move elements such
		// as a div inside a p.
		p.document, err = html.ParseWithScripts(nil, u, func(doc *xhtml.Node) error {
			for doc.FirstChild != nil {
				doc.RemoveChild(doc.FirstChild)
			}
			// XHTML never has quirks.
			doc.AppendChild(&xhtml.Node{Type: xhtml.DoctypeNode, Data: "html", Attr: []xhtml.Attribute{{Key: state.XMLDocument}}})
			doc.AppendChild(tree)
			return scripts(doc)
		})
	default:
		return nil, unsupported("unsupported page type")
	}
	if err != nil {
		return nil, err
	}
	return p, p.inspect(f.worker != "")
}

// inspect finds references and, when scripts are not run, anything that
// needs them.
func (p *page) inspect(scripts bool) error {
	scripted := false
	var variant string
	for n := range p.document.DOM.Descendants() {
		if n.Type != xhtml.ElementNode {
			continue
		}
		for _, a := range n.Attr {
			if len(a.Key) > 2 && strings.HasPrefix(a.Key, "on") && !scripts {
				scripted = true
			}
		}
		if n.Namespace != "" {
			continue
		}
		switch n.DataAtom {
		case atom.Link:
			rel, _ := state.Attr(n, "rel")
			rels := strings.Fields(strings.ToLower(rel))
			if label, ok := state.Attr(n, "charset"); ok && slices.Contains(rels, "stylesheet") {
				if enc, err := htmlindex.Get(label); err == nil && enc != unicode.UTF8 {
					return unsupported(otherEncoding)
				}
			}
			match := slices.Contains(rels, "match")
			if !match && !slices.Contains(rels, "mismatch") {
				continue
			}
			href, _ := state.Attr(n, "href")
			target, err := p.document.URL.Parse(strings.TrimSpace(href))
			if err != nil {
				return unsupported("invalid reference")
			}
			name := strings.TrimPrefix(target.Path, "/")
			if target.String() == "about:blank" {
				name = "about:blank"
			} else if target.Host != p.document.URL.Host {
				return unsupported("remote reference")
			}
			if target.RawQuery != "" {
				name += "?" + target.RawQuery
			}
			p.refs = append(p.refs, reference{name, match})
		case atom.Meta:
			name, _ := state.Attr(n, "name")
			if strings.EqualFold(name, "variant") && p.document.URL.RawQuery != "" {
				if v, _ := state.Attr(n, "content"); v == "?"+p.document.URL.RawQuery {
					variant = v
				}
			}
			if strings.EqualFold(name, "fuzzy") {
				value, _ := state.Attr(n, "content")
				z, err := parseFuzz(value)
				if err != nil {
					return unsupported("invalid fuzzy annotation")
				}
				p.fuzzy = append(p.fuzzy, z)
			}
		}
	}
	// WPT expands declared variants on both sides of a reftest, even
	// when the reference link appears before the variant metadata.
	if variant != "" {
		for i := range p.refs {
			p.refs[i].name += variant
		}
	}
	if scripted {
		return unsupported("needs JavaScript")
	}
	return nil
}

var namespaces = map[string]string{
	"":                                   "",
	"http://www.w3.org/1999/xhtml":       "",
	"http://www.w3.org/2000/svg":         "svg",
	"http://www.w3.org/1998/Math/MathML": "math",
}

// declaredEncoding finds the encoding that an XML page says it is in.
var declaredEncoding = regexp.MustCompile(`^\s*<\?xml[^>]*encoding\s*=\s*["']([^"']*)["']`)

// parseXHTML builds the tree the HTML parser would give for well-formed
// markup. Else has no XML parser of its own.
func parseXHTML(body []byte) (*xhtml.Node, error) {
	// Else reads UTF-8 only, so a page in another encoding is not for it.
	if m := declaredEncoding.FindSubmatch(body); m != nil && !strings.EqualFold(string(m[1]), "utf-8") {
		return nil, unsupported(otherEncoding)
	}
	d := xml.NewDecoder(bytes.NewReader(body))
	d.Entity = xml.HTMLEntity
	var root, parent *xhtml.Node
	var sheets []*xhtml.Node
	outer := "" // the namespace of the outermost element
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, unsupported("invalid XHTML")
		}
		switch t := token.(type) {
		case xml.StartElement:
			ns, ok := namespaces[t.Name.Space]
			if !ok {
				ns = t.Name.Space
			} else if t.Name.Space == "" && outer != "" {
				ns = "none"
			}
			if outer == "" {
				outer = t.Name.Space
			}
			n := &xhtml.Node{Type: xhtml.ElementNode, Data: t.Name.Local, Namespace: ns}
			if ok && ns != "none" {
				n.DataAtom = atom.Lookup([]byte(t.Name.Local))
			}
			for _, a := range t.Attr {
				if a.Name.Space == "xmlns" || a.Name.Local == "xmlns" {
					continue
				}
				attr := xhtml.Attribute{Namespace: state.NamespaceName(a.Name.Space), Key: a.Name.Local, Val: a.Value}
				n.Attr = append(n.Attr, attr)
			}
			if parent != nil {
				parent.AppendChild(n)
			} else if root == nil && ns == "" {
				root = n
			} else {
				return nil, unsupported("invalid XHTML")
			}
			parent = n
		case xml.EndElement:
			parent = parent.Parent
		case xml.CharData:
			if parent == nil {
				continue
			}
			text := string(t)
			// The HTML parser also drops spaces between head and body.
			if parent.DataAtom == atom.Html && strings.TrimSpace(text) == "" {
				continue
			}
			if last := parent.LastChild; last != nil && last.Type == xhtml.TextNode {
				last.Data += text
			} else {
				parent.AppendChild(&xhtml.Node{Type: xhtml.TextNode, Data: text})
			}
		case xml.ProcInst:
			if t.Target != "xml-stylesheet" {
				continue
			}
			// Model prolog CSS sheets as links owned by the document
			// element, before any inline rules. Parse XML pseudo-attributes
			// with the same quoting and entity rules as real attributes.
			var pi struct {
				Href      string `xml:"href,attr"`
				Type      string `xml:"type,attr"`
				Media     string `xml:"media,attr"`
				Alternate string `xml:"alternate,attr"`
			}
			if root != nil || xml.Unmarshal([]byte("<sheet "+string(t.Inst)+"/>"), &pi) != nil || pi.Href == "" || !strings.EqualFold(pi.Type, "text/css") || pi.Alternate == "yes" {
				return nil, unsupported("XML stylesheet instruction")
			}
			link := &xhtml.Node{Type: xhtml.ElementNode, Data: "link", DataAtom: atom.Link, Attr: []xhtml.Attribute{{Key: "rel", Val: "stylesheet"}, {Key: "href", Val: pi.Href}}}
			if pi.Media != "" {
				link.Attr = append(link.Attr, xhtml.Attribute{Key: "media", Val: pi.Media})
			}
			sheets = append(sheets, link)
		}
	}
	if root == nil {
		return nil, fmt.Errorf("empty document")
	}
	first := root.FirstChild
	for _, sheet := range sheets {
		root.InsertBefore(sheet, first)
	}
	return root, nil
}
