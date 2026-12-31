package style

import (
	"encoding/binary"
	"strings"

	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/lib/memo"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// StylePeers is part of a shared layout. Each element names an earlier
// element with the same computed style, or zero. No DOM or font pointers
// cross documents. The receiving cascade checks every reference locally.
type StylePeers struct {
	Data   []byte
	Reused int
}

type peerKey struct {
	parent int
	tag    atom.Atom
	rules  [8]uint32
	attrs  int
}

type peer struct {
	key  peerKey
	node *html.Node
}

type peerWalk struct {
	snapshot        *StylePeers
	record          memo.Cache[peerKey, int]
	prior           []peer
	input           []byte
	safe            []bool
	parent, current int
}

// Restrict sharing to literal declarations without element-dependent
// functions, variables, generated content, counters or motion.
func simpleRule(r *cascade.Rule) bool {
	if r.Pseudo != "" || r.Measured || r.Query != "" || r.Starting {
		return false
	}
	for _, d := range r.Declarations {
		switch d.Name {
		case "color", "font-family", "font-size", "font-weight", "font-style", "line-height",
			"text-decoration", "text-align", "vertical-align", "white-space", "word-break", "overflow-wrap",
			"cursor", "visibility", "pointer-events", "margin", "margin-top", "margin-bottom", "margin-left",
			"margin-right", "padding", "width", "height", "min-width", "max-width", "overflow":
		default:
			return false
		}
		if strings.Contains(strings.ToLower(d.Value), "cq") || strings.ContainsAny(d.Value, "(\\") {
			return false
		}
	}
	return true
}

func (a *resolver) beginPeers(snapshot *StylePeers, count int) *peerWalk {
	if snapshot == nil || a.whole || a.record || a.scopes != nil || len(a.scopeRules) != 0 ||
		a.registered != nil || a.xmlDocument || a.trace != nil || len(a.sheetState.Frames) != 0 ||
		a.motion != nil && (a.motion.Script != nil || len(a.motion.last) > 0) {
		return nil
	}
	w := &peerWalk{prior: make([]peer, 0, count), snapshot: snapshot, input: snapshot.Data, safe: make([]bool, len(a.rules))}
	if len(w.input) == 0 {
		// The encoder uses the general memo table as a temporary dictionary.
		// A replay follows the stored ordinals without rebuilding the dictionary.
		w.record = make(memo.Cache[peerKey, int])
		snapshot.Data = make([]byte, 0, count)
	}
	for i := range a.rules {
		w.safe[i] = simpleRule(&a.rules[i])
	}
	return w
}

func (w *peerWalk) match(n *html.Node, parent *Computed, key peerKey) *html.Node {
	id := len(w.prior) + 1
	w.current = id
	w.prior = append(w.prior, peer{})
	var ref int
	if w.record == nil {
		v, k := binary.Uvarint(w.input)
		if k <= 0 {
			w.input = nil
			return nil
		}
		w.input = w.input[k:]
		if v >= uint64(id) {
			return nil
		}
		ref = int(v)
	} else {
		w.snapshot.Data = append(w.snapshot.Data, 0)
	}
	if key.tag == 0 || n.Namespace != "" || parent.FirstLine != nil || parent.lineAbove != nil || parent.OnFirstLine != nil || parent.Quotes == "match-parent" {
		return nil
	}
	switch n.DataAtom {
	case atom.Div, atom.Span, atom.A, atom.P, atom.Br, atom.Center, atom.Table, atom.Tbody, atom.Td, atom.Tr, atom.B, atom.I, atom.U, atom.Strong, atom.Em, atom.Code, atom.Pre, atom.Font:
	default:
		return nil
	}
	// Direction can depend on descendant text. Popovers and backgrounds
	// can carry element-specific state.
	for _, attr := range n.Attr {
		if attr.Namespace != "" {
			return nil
		}
		switch attr.Key {
		case "dir", "popover", "background":
			return nil
		}
	}
	key.parent = w.parent
	key.attrs = len(n.Attr)
	if w.record != nil {
		ref = w.record[key]
		if ref == 0 {
			w.record.Put(key, id, 4096)
		}
	}
	if ref == 0 {
		w.prior[id-1] = peer{key, n}
		return nil
	}
	src := w.prior[ref-1]
	if src.node == nil || src.key != key {
		return nil
	}
	// Matching is complete. These HTML defaults use only the presence
	// of href, and do not read class, id, rel or title.
	for i, attr := range n.Attr {
		old := src.node.Attr[i]
		if old.Key != attr.Key || old.Namespace != attr.Namespace {
			return nil
		}
		switch attr.Key {
		case "class", "id", "href", "rel", "title":
		default:
			if old.Val != attr.Val {
				return nil
			}
		}
	}
	w.current = ref
	if w.record != nil {
		data := w.snapshot.Data
		w.snapshot.Data = binary.AppendUvarint(data[:len(data)-1], uint64(ref))
	}
	w.snapshot.Reused++
	return src.node
}
