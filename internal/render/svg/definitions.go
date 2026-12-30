package svg

import (
	"bytes"
	"encoding/xml"
	"io"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/syntax"
)

// Definitions are scoped to one image. Collect them before painting because
// exporters commonly put the style sheet after the shapes that use it.
type definitions struct {
	gradients map[string]*gradientDef
	classes   map[string]map[string]classValue
	paths     map[string]attrs
	fragments map[string]fragment
}

// The index counts the elements before the fragment, to find its host styles.
type fragment struct {
	data  []byte
	index int
}

type classValue struct {
	value     string
	important bool
	order     int
}

func (v classValue) overrides(other classValue) bool {
	if v.important != other.important {
		return v.important
	}
	return v.order > other.order
}

func (d *definitions) sheet(text string, order *int, width int, state *parser.SheetState) {
	for _, rule := range parser.ParseSheet(text, width, state) {
		var names []string
		for _, sel := range syntax.SelectorList(rule.Selector) {
			if strings.TrimSpace(sel) == ":root" {
				names = append(names, "") // no class can have an empty name
				continue
			}
			name, ok := strings.CutPrefix(strings.TrimSpace(sel), ".")
			if ok && name != "" && !strings.ContainsAny(name, " .:#[]()>+~\t\n") {
				names = append(names, name)
			}
		}
		for _, decl := range rule.Declarations {
			if !slices.Contains(paintProperties, decl.Name) {
				continue
			}
			*order++
			next := classValue{decl.Value, decl.Important, *order}
			for _, name := range names {
				if d.classes[name] == nil {
					d.classes[name] = map[string]classValue{}
				}
				if next.overrides(d.classes[name][decl.Name]) {
					d.classes[name][decl.Name] = next
				}
			}
		}
	}
}

// paintProperties are those that a class or a style attribute can set.
var paintProperties = []string{"color", "opacity", "fill", "fill-rule", "fill-opacity", "stroke", "stroke-width", "stroke-dasharray", "stroke-dashoffset", "stroke-linecap", "stroke-linejoin", "stroke-miterlimit", "stroke-opacity"}

func (d definitions) apply(a attrs) {
	d.applyPaint(a, false)
}

func (d definitions) applyPaint(a attrs, root bool) {
	set := map[string]classValue{}
	if root {
		for name, v := range d.classes[""] {
			set[name] = v
		}
	}
	for class := range strings.FieldsSeq(a["class"]) {
		for name, next := range d.classes[class] {
			if next.overrides(set[name]) {
				set[name] = next
			}
		}
	}
	for _, decl := range parser.Declarations(a["style"]) {
		switch decl.Name {
		case "transform":
			// One that isn't valid leaves the attribute.
			if c := style.TransformAttributes(decl.Value, ""); c.Transform != nil || decl.Value == "none" {
				a[decl.Name] = decl.Value
			}
		case "transform-origin":
			if style.TransformAttributes("", decl.Value).Origin != nil {
				a[decl.Name] = decl.Value
			}
		case "transform-box":
			a[decl.Name] = decl.Value
		}
		if slices.Contains(paintProperties, decl.Name) && (!set[decl.Name].important || decl.Important) {
			set[decl.Name] = classValue{value: decl.Value, important: decl.Important}
		}
	}
	for name, v := range set {
		if v.value != "" {
			a[name] = v.value
		}
	}
}

// readDefinitions takes the styles of the page around an inline drawing, if any,
// which has the variables that its gradients use.
func readDefinitions(data []byte, inline *style.Inherited, dark bool) (definitions, bool) {
	var gradient *gradientDef
	type element struct {
		start int64
		index int
		key   string
	}
	var stack []element
	index := 0
	d := definitions{fragments: map[string]fragment{}, gradients: map[string]*gradientDef{}, classes: map[string]map[string]classValue{}, paths: make(map[string]attrs)}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	order := 0
	width := 0
	var state *parser.SheetState
	var cssText strings.Builder
	inStyle := false
	for i := 0; i < 10000; i++ {
		offset := decoder.InputOffset()
		tok, err := decoder.Token()
		if err == io.EOF {
			return d, true
		}
		if err != nil {
			return d, false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if len(stack) >= 32 {
				return d, false
			}
			if index == 0 && inline == nil {
				root := attributes(t)
				width = int(length(root["width"], 300))
				if width <= 0 {
					width = 300
				}
				state = &parser.SheetState{Height: int(length(root["height"], 150)), Dark: dark}
				if state.Height <= 0 {
					state.Height = 150
				}
			}
			part := element{start: offset, index: index}
			index++
			switch t.Name.Local {
			case "g", "path", "symbol", "svg", "rect", "circle", "ellipse", "line", "polygon", "polyline", "pattern":
				if key := attributes(t)["id"]; key != "" {
					part.key = "#" + key
				}
			}
			stack = append(stack, part)
			switch t.Name.Local {
			case "linearGradient", "radialGradient":
				a := attributes(t)
				gradient = &gradientDef{attrs: a, radial: t.Name.Local == "radialGradient"}
				if id := a["id"]; id != "" {
					d.gradients["#"+id] = gradient
				}
			case "stop":
				if gradient != nil && !gradient.add(attributes(t), inline) {
					return d, false
				}
			}
			if t.Name.Local == "path" {
				a := attributes(t)
				if id := a["id"]; id != "" {
					d.paths["#"+id] = a
				}
			}
			if t.Name.Local == "style" {
				inStyle = true
			}
		case xml.CharData:
			if inStyle {
				cssText.Write(t)
			}
		case xml.EndElement:
			part := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if part.key != "" {
				d.fragments[part.key] = fragment{data[part.start:decoder.InputOffset()], part.index}
			}
			if t.Name.Local == "linearGradient" || t.Name.Local == "radialGradient" {
				gradient = nil
			}
			if t.Name.Local == "style" {
				d.sheet(cssText.String(), &order, width, state)
				cssText.Reset()
				inStyle = false
			}
		}
	}
	return d, false
}

func attributes(t xml.StartElement) attrs {
	a := attrs{}
	for _, attr := range t.Attr {
		a[attr.Name.Local] = attr.Value
	}
	return a
}
