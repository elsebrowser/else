package parser

import (
	"cmp"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

// layerNode is a cascade layer. Its number is its place in SheetState.layers
// counting from one, as zero is for what is outside every layer.
type layerNode struct {
	parent, depth int
}

type layerKey struct {
	parent int
	name   string
}

// layer finds or adds the layer that a name with dots gives inside another.
// Without a name it is always a new one. Those nested too deeply are left out.
func (s *SheetState) layer(parent int, name string) int {
	if s == nil {
		return 0
	}
	add := func() int {
		depth := 1
		if parent > 0 {
			depth += s.layers[parent-1].depth
		}
		if depth > syntax.MaxDepth {
			return parent
		}
		s.layers = append(s.layers, layerNode{parent, depth})
		return len(s.layers)
	}
	if name == "" {
		return add()
	}
	for part := range strings.SplitSeq(name, ".") {
		key := layerKey{parent, strings.TrimSpace(part)}
		id := s.named[key]
		if id == 0 {
			if id = add(); id == parent {
				break
			}
			if s.named == nil {
				s.named = map[layerKey]int{}
			}
			s.named[key] = id
		}
		parent = id
	}
	return parent
}

// OpenLayers orders the layers that a sheet names before its imports, which
// are read before the rest of it.
func (s *SheetState) OpenLayers(src string) {
	scanner := syntax.Scanner{Rest: strings.TrimPrefix(src, byteOrderMark)}
	for scanner.Rest != "" {
		statement, sep := scanner.Take("{;")
		statement = uncommented(statement)
		if sep != ';' || len(statement) < 8 || !strings.EqualFold(statement[:7], "@layer ") {
			return
		}
		for _, name := range syntax.SelectorList(statement[7:]) {
			s.layer(0, name)
		}
	}
}

// path lists the layers around one and itself, outermost first.
func (s *SheetState) path(id int) []int {
	var path []int
	for ; id > 0; id = s.layers[id-1].parent {
		path = append(path, id)
	}
	slices.Reverse(path)
	return path
}

// CompareLayers orders two layers by which wins for a normal rule. A later
// layer wins, and what is in a layer directly wins over the layers inside it.
func (s *SheetState) CompareLayers(a, b int) int {
	if a == b {
		return 0
	}
	x, y := s.path(a), s.path(b)
	for i := range min(len(x), len(y)) {
		if x[i] != y[i] {
			return cmp.Compare(x[i], y[i])
		}
	}
	return cmp.Compare(len(y), len(x))
}

// LayerRanks gives each layer its place from one for the weakest, and zero for
// what is outside every layer. It is nil when there are none.
func (s *SheetState) LayerRanks() []int {
	if len(s.layers) == 0 {
		return nil
	}
	// A layer always has a higher number than the one it is in.
	sizes, next, ranks := make([]int, len(s.layers)+1), make([]int, len(s.layers)+1), make([]int, len(s.layers)+1)
	for id := len(s.layers); id > 0; id-- {
		sizes[id]++
		sizes[s.layers[id-1].parent] += sizes[id]
	}
	for id := 1; id < len(ranks); id++ {
		parent := s.layers[id-1].parent
		next[id] = next[parent]
		next[parent] += sizes[id]
		ranks[id] = next[parent]
	}
	return ranks
}
