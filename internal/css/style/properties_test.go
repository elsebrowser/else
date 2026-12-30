package style

import (
	"slices"
	"testing"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/property"
	"github.com/elsebrowser/else/internal/css/style/variable"
	"github.com/elsebrowser/else/internal/dom/html"
)

func TestPropertyAliases(t *testing.T) {
	for alias, name := range parser.OldNames {
		if _, exists := properties[alias]; exists {
			t.Errorf("%s duplicates %s", alias, name)
		}
		for _, value := range []string{"inherit", "bogus", "1px", "calc(2px + 1px)"} {
			want, valid := Specified(name, value)
			if got, ok := Specified(alias, value); ok != valid || got != want {
				t.Errorf("%s: %s gives %q, %t, want %s's %q, %t", alias, value, got, ok, name, want, valid)
			}
		}
	}
}

func TestSVGPropertyDefaults(t *testing.T) {
	var c Computed
	c.SVGLine = map[string]string{"stroke-width": "2"}
	for name, want := range map[string]string{"stroke-width": "2px", "stroke-linejoin": "miter", "fill-opacity": "1", "zoom": "1"} {
		if got := c.Declared(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestComputedPropertyList(t *testing.T) {
	names := ComputedNames()
	for _, name := range []string{"min-width", "border-inline-start-color", "stroke-width", "-webkit-text-fill-color"} {
		if !slices.Contains(names, name) {
			t.Errorf("missing computed property %s", name)
		}
	}
	for i, name := range names {
		if shorthandNames[name] != nil || name == "all" || name == "-moz-tab-size" {
			t.Errorf("unexpected computed property %s", name)
		}
		if i > 0 {
			prev := names[i-1]
			if prev[0] == '-' && name[0] != '-' || (prev[0] == '-') == (name[0] == '-') && prev >= name {
				t.Errorf("%s out of order after %s", name, prev)
			}
		}
	}
}

func TestPropertyInheritance(t *testing.T) {
	for name, p := range properties {
		var c, parent Computed
		if c.copyInherited(name, &parent) && !p.Inherited {
			t.Errorf("%s copies inherited values but is not marked inherited", name)
		}
	}
	parent := Computed{}
	parent.Shadows = []Shadow{{}}
	var c Computed
	if !c.wide("box-shadow", "inherit", &parent, nil) || len(c.Shadows) != 1 {
		t.Error("explicit inherit did not copy shadow")
	}
	if !c.wide("box-shadow", "unset", &parent, nil) || len(c.Shadows) != 0 {
		t.Error("unset kept the parent shadow")
	}
	if got := widely("box-shadow", "unset", &parent); got != "none" {
		t.Errorf("animated unset = %q", got)
	}
}

func TestUserSelectWideKeywords(t *testing.T) {
	var parent Computed
	parent.UserSelect = "none"
	for _, name := range []string{"user-select", "-webkit-user-select"} {
		for keyword, want := range map[string]string{"inherit": "none", "initial": "", "unset": ""} {
			var child Computed
			child.UserSelect = "all"
			if !child.wide(name, keyword, &parent, nil) || child.UserSelect != want {
				t.Errorf("%s: %s got %q, want %q", name, keyword, child.UserSelect, want)
			}
		}
	}
}

func TestPropertyInterpolation(t *testing.T) {
	var a resolver
	for _, tc := range []struct {
		name, from, to string
		part           float64
		want           string
	}{
		{"order", "-2", "-1", .5, "-1"},
		{"column-count", "1", "4", .5, "3"},
		{"flex-grow", "1", "2", -2, "0"},
		{"row-gap", "1px", "2px", -2, "0px"},
		{"counter-set", "a 1", "a 4", .5, "a 4"},
		{"opacity", "0", "1", .5, "0.5"},
	} {
		if got := a.mix(tc.name, tc.from, tc.to, tc.part); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestPropertyTextInk(t *testing.T) {
	var c Computed
	c.declared = &declared{}
	for _, name := range []string{"border-left-color", "text-decoration-color", "column-rule-color", "outline-color"} {
		if !c.TextInk(name) {
			t.Errorf("%s did not default to currentcolor", name)
		}
		c.declared.add(name, "red")
		if c.TextInk(name) {
			t.Errorf("%s ignored explicit red", name)
		}
	}
	if c.TextInk("background-color") {
		t.Error("background defaults to transparent")
	}
	c.declared.add("background-color", "currentColor")
	if !c.TextInk("background-color") {
		t.Error("background lost currentcolor")
	}
	c.declared.add("fill-color", "currentcolor")
	c.declared = &declared{parent: c.declared}
	if !c.TextInk("fill-color") || c.TextInk("background-color") {
		t.Error("incorrect currentcolor inheritance")
	}
}

func TestPropertyComputations(t *testing.T) {
	for name, p := range properties {
		if id := p.Computed; id != property.AsDeclared && (int(id) >= len(computations) || computations[id] == nil) {
			t.Errorf("%s has no computation for %d", name, id)
		}
	}
}

// Names from before a property was standard set it in their place in the rule,
// whatever name the rules before them used.
func TestOldPropertyNames(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
		p {padding: 0 32px; -webkit-padding-start: 24px; -webkit-margin-after: 3px; -webkit-box-sizing: border-box; -webkit-logical-width: 50px; -webkit-border-end: 2px solid red}
		p {-webkit-padding-end: 9px; padding-right: 5px}
	</style><p style="-webkit-margin-before: 4px">x`))
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range Compute(page.DOM) {
		if n.Data != "p" {
			continue
		}
		if c.Padding[3].Value != 24 || c.Padding[1].Value != 5 || c.Margin[0].Value != 4 || c.Margin[2].Value != 3 || !c.BorderBox || c.Width.Value != 50 || c.Borders[1].SpecifiedWidth != 2 {
			t.Errorf("padding %v margin %v box %v width %v borders %v", c.Padding, c.Margin, c.BorderBox, c.Width, c.Borders)
		}
	}
}

// Scripts find the properties of a computed style by asking whether each takes
// inherit.
func TestComputedNamesInherit(t *testing.T) {
	for _, name := range ComputedNames() {
		if !supportsDeclaration(name, "inherit") {
			t.Errorf("%s: inherit is not supported", name)
		}
	}
}

func TestPropertyRecognition(t *testing.T) {
	for name := range shorthandNames {
		if !knownProperty(name) || !supportsDeclaration(name, "inherit") {
			t.Errorf("unrecognized shorthand %s", name)
		}
	}
	for _, tc := range []struct {
		name, value string
		want        bool
	}{
		{"image-resolution", "1dppx", true},
		{"image-resolution", "2px", false},
		{"-webkit-transform", "none", true},
		{"-webkit-box-orient", "vertical", true},
		{"page-break-inside", "avoid", true},
		{"overlay", "bogus", false},
		{"grid-lanes", "row 12px", true},
		{"grid-lanes", "bogus", false},
		{"vertical-align", "middle", true},
		{"vertical-align", "bogus", false},
		{"border-image", "none", true},
		{"border-", "inherit", false},
		{"unknown", "var(--x)", false},
		{"width", "var(bad)", true},
		{"width", "var({})", false},
		{"width", "var(--x)", true},
		{"width", "/*comment*/ 2px", true},
		{"--x", "anything", true},
		{"-moz-tab-size", "2", false},
		{"word-break", "auto-phrase", false},
		{"word-break", "manual", true},
		{"all", "red", false},
	} {
		if got := parser.Supports("(" + tc.name + ": " + tc.value + ")"); got != tc.want {
			t.Errorf("%s: %s supported = %v", tc.name, tc.value, got)
		}
	}
	s := ReadStyle("border-: inherit; unknown: var(--x); -moz-tab-size: 2")
	if len(s) != 1 || s[0].Name != "-moz-tab-size" {
		t.Errorf("stored declarations %v", s)
	}
}

func TestSupportsInSubstitution(t *testing.T) {
	var v variable.Scope
	if got := v.Expand("if(supports(color: red): yes)"); got != "yes" {
		t.Errorf("supports in if() = %q, want yes", got)
	}
}

func TestAtRules(t *testing.T) {
	for src, want := range map[string]string{"FROM, 50.0%": "0%, 50%", "1e1%": "10%", "101%": "", "from 10%": "", "calc(5% * 2)": "10%", "Entry 10%": "entry 10%"} {
		if got, _ := KeyframeSelector(src); got != want {
			t.Errorf("keyframe %q is %q, not %q", src, got, want)
		}
	}
	for _, x := range []struct{ rule, src, want string }{
		{"@font-face", "font-family: A; font-weight: 200 500; color: red", "font-family: A; font-weight: 200 500;"},
		// Scripts can read those that do not apply to a page.
		{"@page", "size: A4; margin: 1cm; display: none; colour: red", "size: a4; margin: 1cm; display: none;"},
		{"@keyframes", "color: red !important; width: 1px; animation-name: a", "width: 1px;"},
		{"", "colour: red; color: red", "color: red;"},
	} {
		if got := ReadRule(x.rule, x.src).String(); got != x.want {
			t.Errorf("%s %q is %q, not %q", x.rule, x.src, got, x.want)
		}
	}
}
