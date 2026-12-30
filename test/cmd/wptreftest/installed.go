package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"regexp"
	"strings"

	"github.com/elsebrowser/else/internal/css/selector"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// testFont matches the files of WPT's fonts that have a digit for each weight.
var testFont = regexp.MustCompile(`^csstest-weights-(full|\d+)-w(\d)\.ttf$`)

// needsWeights matches a page that shows the fonts of a family by weight.
var needsWeights = regexp.MustCompile(`font-family: CSSTest Weights( Full)?;`)

// installFonts gives a page that needs WPT's fonts for weights installed on the
// system those in the checkout, as rules of its own.
func (f *files) installFonts(doc *xhtml.Node, body []byte) {
	if !bytes.Contains(body, []byte("must be installed for this test")) || !needsWeights.Match(body) {
		return
	}
	heads := selector.QueryAll(doc, "head")
	list, err := fs.ReadDir(f.root, "fonts/CSSTest")
	if len(heads) == 0 || err != nil {
		return
	}
	var rules strings.Builder
	for _, file := range list {
		family, weight := "", "4"
		switch m := testFont.FindStringSubmatch(file.Name()); {
		case file.Name() == "csstest-verify.ttf":
			family = "Verify"
		case file.Name() == "csstest-weights.ttf":
			family = "Weights"
		case m == nil:
			continue
		case m[1] == "full":
			family, weight = "Weights Full", m[2]
		default:
			family, weight = "Weights W"+m[1], m[2]
		}
		fmt.Fprintf(&rules, "@font-face{font-family:'CSSTest %s';font-weight:%s00;src:url(/fonts/CSSTest/%s)}", family, weight, file.Name())
	}
	sheet := &xhtml.Node{Type: xhtml.ElementNode, Data: "style", DataAtom: atom.Style}
	sheet.AppendChild(&xhtml.Node{Type: xhtml.TextNode, Data: rules.String()})
	heads[0].AppendChild(sheet)
}
