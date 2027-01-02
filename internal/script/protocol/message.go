package protocol

import (
	"errors"
	"image"
	"iter"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/lib/weburl"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type Window struct {
	ScriptRestrictions      content.ScriptRestrictions `json:"scriptRestrictions,omitzero"`
	TrustedFontsOnly        bool                       `json:",omitempty"`
	Navigation              content.NavigationTiming   `json:",omitzero"`
	ChallengeHosts          weburl.ChallengeHosts      `json:",omitzero"`
	LogResponses            bool                       `json:",omitempty"`
	TraceAPIs               bool                       `json:",omitempty"`
	Cookies                 bool
	Sheets                  map[string]*content.Document
	ImportLimit, FetchLimit int
	URL, Base, UserAgent    string
	Policies                []string // Content-Security-Policy response fields
	Width, Height           int
	// Images holds the sizes of the images that have loaded, by the address
	// their elements give.
	Images        map[string]image.Point
	CanvasSources CanvasSources  `json:",omitempty"`
	ImageDelays   map[string]int // Time before dimensions are available, in milliseconds.
	// Static image files have the same contents across query strings.
	StaticImages bool
	// Shapes holds those that shape-outside names, by whole address.
	Shapes    map[string]*Shape
	SVGAspect map[string]float64 // scalable SVGs, zero if there is no intrinsic ratio
	// Fonts holds the web fonts that have loaded, by address. Scripts measure
	// text in a fallback font without them.
	Fonts map[string]*content.Document
	// Frames is how many animation frames a page may run its scripts for
	// before the snapshot is taken. A page gets one unless this is set.
	Frames int
	// Live means the host will ask for another turn after showing the first snapshot.
	Live bool `json:",omitempty"`
	// ReducedMotion is whether the reader asked for less of it.
	ReducedMotion bool
	// Driver gives scripts a way to act as a user's pointer and keyboard,
	// which a test of interaction needs. A browser's pages never have it.
	Driver bool
	// SkipDistant leaves out what content-visibility: auto hides while it is
	// far from view, as the layout option of the same name does.
	SkipDistant bool
}
type Script struct {
	Name, Code, URL   string
	Module, ImportMap bool
	Integrity         string // of a module to fetch
	Element           int    // position among the document's script elements, from 1
}

func Inline(scripts []string) []Script {
	list := make([]Script, len(scripts))
	for i, s := range scripts {
		list[i].Code = s
	}
	return list
}

// The supervised request includes the original DOM, script sources and CSS.
const MaxRequest = 48 << 20
const MaxReply = resource.MaxSnapshot

type Request struct {
	Window  Window
	Scripts []Script
	Tree    Tree
}

// A flat snapshot keeps the worker protocol independent of pointers and
// prevents a reply from constructing cycles or sharing child nodes.
type Node struct {
	Start, Count int `json:",omitempty"`
	Depth        int
	Type         html.NodeType
	Data         string
	Namespace    string           `json:",omitempty"`
	Attr         []html.Attribute `json:",omitempty"`
	// Same is for text that an earlier entry of a reply has too: the position
	// of that entry, from 1. Shadow trees often share long style sheets.
	Same int `json:",omitempty"`
	// Packed is the original byte length when a text or attribute edit travels as
	// base64-encoded zlib data instead of literal text.
	Packed int `json:",omitempty"`
	// PackedAttr selects a one-based attribute index, or zero for node text.
	PackedAttr int `json:",omitempty"`
	// Was is one more than the place of the same element in the original, if
	// only its attributes differ from that.
	Was int `json:",omitempty"`
}

type Tree []Node

func flatNode(n *html.Node, depth int) Node {
	return Node{Depth: depth, Type: n.Type, Data: n.Data, Namespace: n.Namespace, Attr: n.Attr}
}

// Walk the tree in document order without retaining a depth map for every
// node. The root can itself be attached to a larger tree.
func descendants(root *html.Node) iter.Seq2[*html.Node, int] {
	return func(yield func(*html.Node, int) bool) {
		depth := 1
		for n := root.FirstChild; n != nil; {
			if !yield(n, depth) {
				return
			}
			if n.FirstChild != nil {
				n = n.FirstChild
				depth++
				continue
			}
			for n.NextSibling == nil {
				n = n.Parent
				if n == root {
					return
				}
				depth--
			}
			n = n.NextSibling
		}
	}
}

func Snapshot(root *html.Node) Tree {
	tree := Tree{}
	for n, depth := range descendants(root) {
		tree = append(tree, flatNode(n, depth))
	}
	return tree
}

func (t Tree) Document() (*html.Node, error) {
	root := &html.Node{Type: html.DocumentNode}
	stack := []*html.Node{root}
	for _, item := range t {
		if item.Depth < 1 || item.Depth > len(stack) {
			return nil, errors.New("invalid DOM depth")
		}
		stack = stack[:item.Depth]
		p := stack[len(stack)-1]
		n := &html.Node{Type: item.Type, Data: item.Data, Namespace: item.Namespace, Attr: item.Attr}
		switch item.Type {
		case html.ElementNode:
			if item.Data == "" {
				return nil, errors.New("empty tag")
			}
			n.DataAtom = atom.Lookup([]byte(n.Data))
			stack = append(stack, n)
		case html.TextNode, html.CommentNode, html.DoctypeNode:
		default:
			return nil, errors.New("invalid node type")
		}
		p.AppendChild(n)
	}
	if root.FirstChild == nil {
		return nil, errors.New("empty worker document")
	}
	return root, nil
}
