package protocol

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	limits "github.com/elsebrowser/else/internal/dom/html"
	"golang.org/x/net/html"
)

// Baseline keeps the input order and values across in-place edits. Node
// identity distinguishes equal siblings even when a script removes one.
type Baseline struct {
	tree  Tree
	index map[*html.Node]int
}

func (t Tree) Baseline(root *html.Node) Baseline {
	b, _ := t.baseline(root, nil)
	return b
}

// LiveBaseline retains the initial event targets while indexing the document.
// Unchanged startup scripts can keep both without constructing a second DOM.
func (t Tree) LiveBaseline(root *html.Node) (Baseline, []*html.Node) {
	return t.baseline(root, make([]*html.Node, 0, len(t)))
}

func (t Tree) baseline(root *html.Node, nodes []*html.Node) (Baseline, []*html.Node) {
	b := Baseline{t, make(map[*html.Node]int, len(t))}
	for n := range root.Descendants() {
		b.index[n] = len(b.index)
		n.Attr = slices.Clone(n.Attr)
		if nodes != nil {
			nodes = append(nodes, n)
		}
	}
	return b, nodes
}

// Changes emits ordinary nodes for edits, and forward-only runs for
// unchanged input. A moved node can always be sent literally.
func (b Baseline) Changes(root *html.Node) Tree {
	return b.changes(root, func(n *html.Node) *html.Node { return n })
}

func (b Baseline) changes(root *html.Node, source func(*html.Node) *html.Node) Tree {
	out := Tree{}
	next := 0
	sent := map[string]int{}
	for n, depth := range descendants(root) {
		i, ok := next, next < len(b.tree)
		was := 0
		from := source(n)
		if from != nil {
			i, ok = b.index[from]
		}
		if ok && i >= next {
			old := b.tree[i]
			same := depth == old.Depth && n.Type == old.Type && n.Data == old.Data && n.Namespace == old.Namespace
			if same && from != nil && n.Type == html.ElementNode {
				was = i + 1
			}
			if same && slices.Equal(n.Attr, old.Attr) {
				if i == next && len(out) > 0 && out[len(out)-1].Count > 0 {
					out[len(out)-1].Count++
				} else {
					out = append(out, Node{Start: i, Count: 1})
				}
				next = i + 1
				continue
			}
		}
		flat := flatNode(n, depth)
		if flat.Was = was; was > 0 {
			next = was
		}
		if n.Type == html.TextNode && len(n.Data) >= 64 {
			if first := sent[n.Data]; first > 0 {
				flat.Data, flat.Same = "", first
			} else {
				sent[n.Data] = len(out) + 1
				flat.Data, flat.Packed = packText(n.Data)
			}
		} else if n.Type == html.ElementNode {
			// One large attribute (e.g. a generated inline style) can
			// exceed the reply limit by itself. Keep the live DOM intact.
			for j, attr := range n.Attr {
				if encoded, size := packText(attr.Val); size > 0 {
					flat.Attr = slices.Clone(n.Attr)
					flat.Attr[j].Val = encoded
					flat.Packed, flat.PackedAttr = size, j+1
					break
				}
			}
		}
		out = append(out, flat)
	}
	return out
}

// Advance is Changes for a copy of the document that is taken while its
// scripts are running. It makes the copy the new baseline and returns the node
// that each entry of its tree is from, which is nil for one made for the copy.
func (b *Baseline) Advance(root *html.Node, from map[*html.Node]*html.Node) (Tree, []*html.Node) {
	changes := b.changes(root, func(n *html.Node) *html.Node { return from[n] })
	next := Baseline{Snapshot(root), make(map[*html.Node]int, len(from))}
	nodes := make([]*html.Node, 0, len(next.tree))
	for n := range root.Descendants() {
		if from[n] != nil {
			next.index[from[n]] = len(nodes)
		}
		nodes = append(nodes, from[n])
	}
	*b = next
	return changes, nodes
}

// none is whether changes leave a page as it was.
func (t Tree) none(original Tree) bool { return len(t) == 1 && t[0].Count == len(original) }

// Expand permits each original node at most once. The host still validates
// depths and node types on the entire reconstructed tree before applying it.
func (t Tree) Expand(original Tree) (Tree, error) {
	return t.expand(original, nil)
}

// Keep the wire format independent of the runner's snapshot budget.
const minPackedText = 1 << 20

func packText(text string) (string, int) {
	if len(text) < minPackedText || len(text) > MaxRequest {
		return text, 0
	}
	var buf bytes.Buffer
	w, _ := zlib.NewWriterLevel(&buf, zlib.BestSpeed)
	io.WriteString(w, text)
	w.Close()
	if base64.StdEncoding.EncodedLen(buf.Len()) >= len(text) {
		return text, 0
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), len(text)
}

// unpackText reads through the checksum, allowing one extra byte to
// distinguish an exact fit from a stream longer than its declared size.
func unpackText(data string, size int) (string, error) {
	r, err := zlib.NewReader(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
	if err != nil {
		return "", err
	}
	defer r.Close()
	var out strings.Builder
	if _, err := io.Copy(&out, io.LimitReader(r, int64(size)+1)); err != nil {
		return "", err
	}
	if out.Len() != size || !utf8.ValidString(out.String()) {
		return "", errors.New("invalid packed worker text")
	}
	return out.String(), nil
}

// expand also lists where in the original each node was, or -1. An element that
// was there can have other attributes now.
func (t Tree) expand(original Tree, from *[]int) (Tree, error) {
	var out Tree
	next, repeated := 0, 0
	var unpacked map[int]string
	for i, n := range t {
		if len(out) >= limits.MaxNodes || n.Count > limits.MaxNodes-len(out) {
			return nil, errors.New("worker snapshot exceeds DOM budget")
		}
		if n.Packed != 0 || n.PackedAttr != 0 {
			if n.Packed < minPackedText || n.Packed > MaxRequest-repeated || n.Same != 0 || n.Start != 0 || n.Count != 0 {
				return nil, errors.New("invalid packed worker text")
			}
			data := &n.Data
			if n.PackedAttr != 0 {
				if n.Type != html.ElementNode || n.PackedAttr < 1 || n.PackedAttr > len(n.Attr) {
					return nil, errors.New("invalid packed worker attribute")
				}
				n.Attr = slices.Clone(n.Attr)
				data = &n.Attr[n.PackedAttr-1].Val
			} else if n.Type != html.TextNode {
				return nil, errors.New("invalid packed worker text")
			}
			text, err := unpackText(*data, n.Packed)
			if err != nil {
				return nil, err
			}
			repeated += n.Packed
			*data, n.Packed, n.PackedAttr = text, 0, 0
			if n.Type == html.TextNode {
				if unpacked == nil {
					unpacked = map[int]string{}
				}
				unpacked[i] = text
			}
		}
		if n.Same != 0 {
			if n.Same < 0 || n.Same > i || n.Start != 0 || n.Count != 0 || n.Type != html.TextNode || n.Data != "" || t[n.Same-1].Type != html.TextNode || t[n.Same-1].Same != 0 {
				return nil, errors.New("invalid worker snapshot text")
			}
			n.Data = t[n.Same-1].Data
			if text, ok := unpacked[n.Same-1]; ok {
				n.Data = text
			}
			n.Same = 0
			// A short reply can stand for a very long page.
			if repeated += len(n.Data); repeated > MaxRequest {
				return nil, errors.New("worker snapshot repeats too much text")
			}
		}
		if n.Count == 0 && n.Start == 0 {
			place := n.Was - 1
			if n.Was != 0 {
				if place < next || place >= len(original) || n.Type != html.ElementNode || original[place].Type != n.Type ||
					original[place].Data != n.Data || original[place].Namespace != n.Namespace || original[place].Depth != n.Depth {
					return nil, errors.New("invalid worker snapshot element")
				}
				next, n.Was = n.Was, 0
			}
			out = append(out, n)
			if from != nil {
				*from = append(*from, place)
			}
			continue
		}
		if n.Start < next || n.Start > len(original) || n.Count <= 0 || n.Count > len(original)-n.Start ||
			n.Was != 0 || n.Depth != 0 || n.Type != 0 || n.Data != "" || n.Namespace != "" || len(n.Attr) > 0 {
			return nil, errors.New("invalid worker snapshot range")
		}
		for i := n.Start; from != nil && i < n.Start+n.Count; i++ {
			*from = append(*from, i)
		}
		next = n.Start + n.Count
		out = append(out, original[n.Start:next]...)
	}
	return out, nil
}

// ExpandReply checks the size and the unchanged ranges before rebuilding a tree.
func ExpandReply(raw []byte, original Tree) (Tree, error) {
	changes, err := readChanges(raw)
	if err != nil {
		return nil, err
	}
	return changes.Expand(original)
}

func readChanges(raw []byte) (Tree, error) {
	if len(raw) == 0 || len(raw) > MaxReply || raw[0] != '[' {
		return nil, errors.New("invalid script snapshot")
	}
	d := jsontext.NewDecoder(bytes.NewReader(raw), json.RejectUnknownMembers(true))
	if _, err := d.ReadToken(); err != nil {
		return nil, err
	}
	// A short array entry can expand to a much larger Go struct.
	var changes Tree
	for d.PeekKind() == '{' {
		var n Node
		if len(changes) >= limits.MaxNodes || json.UnmarshalDecode(d, &n) != nil || (n.Count == 0 && n.Depth < 1) {
			return nil, errors.New("invalid script snapshot node")
		}
		changes = append(changes, n)
	}
	if end, err := d.ReadToken(); err != nil || end.Kind() != ']' {
		return nil, errors.New("invalid script snapshot terminator")
	}
	if _, err := d.ReadToken(); err != io.EOF {
		return nil, errors.New("unexpected data after script snapshot")
	}
	return changes, nil
}

// Apply replaces the original document only after validating every node.
func (tree Tree) Apply(root *html.Node) error {
	doc, err := tree.Document()
	if err != nil {
		return err
	}
	if err := limits.CheckTree(doc); err != nil {
		return err
	}
	for root.FirstChild != nil {
		root.RemoveChild(root.FirstChild)
	}
	for doc.FirstChild != nil {
		n := doc.FirstChild
		doc.RemoveChild(n)
		root.AppendChild(n)
	}
	return nil
}

// Matches checks the live document against the saved snapshot in one pass.
// Equal siblings still have distinct identities for subsequent input events.
func (b *Baseline) Matches(root *html.Node, nodes []*html.Node, keep func(*html.Node, string) bool) bool {
	if len(nodes) != len(b.tree) {
		return false
	}
	i := 0
	for n, depth := range descendants(root) {
		if i >= len(nodes) || nodes[i] != n {
			return false
		}
		old := &b.tree[i]
		if old.Depth != depth || old.Type != n.Type || old.Data != n.Data || old.Namespace != n.Namespace {
			return false
		}
		j := 0
		for _, a := range n.Attr {
			if !keep(n, a.Key) {
				continue
			}
			if j >= len(old.Attr) || old.Attr[j] != a {
				return false
			}
			j++
		}
		if j != len(old.Attr) {
			return false
		}
		i++
	}
	return i == len(nodes)
}
