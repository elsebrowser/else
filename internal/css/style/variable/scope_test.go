package variable

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/parser"

	nethtml "golang.org/x/net/html"
)

func TestAttributeNameCase(t *testing.T) {
	v := Scope{Element: &nethtml.Node{Type: nethtml.ElementNode, Data: "p", Attr: []nethtml.Attribute{{Key: "title", Val: "lower"}, {Key: "Title", Val: "mixed"}}}}
	if got := v.Expand("attr(Title)"); got != `"lower"` {
		t.Fatalf("HTML attr: %s", got)
	}
	v.XMLDocument = true
	if got := v.Expand("attr(Title)"); got != `"mixed"` {
		t.Fatalf("XHTML attr: %s", got)
	}
}

func TestSubstitution(t *testing.T) {
	registered := Register(0, 0, map[string]parser.Registration{
		"--size":   {Syntax: "<length>", Initial: "3px"},
		"--broken": {Syntax: "<length>", Initial: "red"},
	})
	if registered["--broken"] != nil {
		t.Error("an initial value that does not match its syntax was accepted")
	}
	element := &nethtml.Node{Type: nethtml.ElementNode, Data: "p", Attr: []nethtml.Attribute{
		{Namespace: "urn:other", Key: "size", Val: "99"}, {Namespace: "urn:other", Key: "missing", Val: "99"},
		{Key: "indirect", Val: "var(--raw)"},
		{Key: "size", Val: "10"}, {Key: "name", Val: `a"b`}, {Key: "loop", Val: "var(--loop)"}, {Key: "link", Val: "url(https://example.com/a)"},
	}}
	parent := &Scope{Values: map[string]string{"--x": "1", "--size": "9px"}, Registered: registered}
	v := &Scope{Parent: parent, Element: element, Registered: registered, Width: 800, Height: 600, Values: map[string]string{
		"--x": "2", "--next": "inherit(--x)", "--loop": "attr(loop type(*))", "--raw": "attr(indirect)",
	}}
	for input, want := range map[string]string{
		"attr(indirect type(*))":         `"var(--raw)"`,
		"attr(size px)":                  "10px",
		"attr(size type(<number>))":      "10",
		"attr(size type(<length>), 4px)": "4px",
		"attr(name)":                     `"a\"b"`,
		"attr(missing)":                  `""`,
		"attr(missing, {a, b})":          "a, b",
		"inherit(--x)":                   "1",
		"inherit(--missing, 5)":          "5",
		"var(--next)":                    "1",
		"var(--size)":                    "3px", // is not inherited
		"var(--loop, 1)":                 "1",
		`ident("a" size)`:                "asize",
		"if(style(--gone: var(--gone)): yes; else: no)": "no",
		"if(style(--x: 2): yes; else: no)":              "yes",
		"if(style(--x > inherit(--x)): yes; else: no)":  "yes",
		"if(not style(--x: 2): yes; else: no)":          "no",
		"if(media(width > 900px): wide; else: slim)":    "slim",
		// An attribute may not choose what is fetched.
		"attr(link type(*))":                      "",
		"if(style(--x: 2): url(a) attr(size px))": "",
	} {
		if got := v.Expand(input); got != want {
			t.Errorf("%s is %q, want %q", input, got, want)
		}
	}
}

func BenchmarkVariableExpansion(b *testing.B) {
	v := &Scope{Values: map[string]string{"--gap": "12px", "--space": "var(--gap)"}}
	for _, value := range []string{"var(--gap)", "calc(2 * var(--space))", "var(--missing, var(--gap))"} {
		b.Run(value, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				v.Expand(value)
			}
		})
	}
}

func TestLiteralVariableLimit(t *testing.T) {
	v := &Scope{Values: map[string]string{"--long": strings.Repeat("x", maxSubstituted+1)}}
	if got := v.Expand("var(--long, short)"); got != "short" {
		t.Fatalf("oversized literal gave %d bytes", len(got))
	}
}

func TestVariableFallbacks(t *testing.T) {
	v := &Scope{Values: map[string]string{"--empty": "", "--unknown": "initial", "--alias": "var(--missing)", "--self": "var(--self)"}}
	for input, want := range map[string]string{
		"var(--empty,red) blue": " blue", "var(--missing,)green": "green", "var(--alias, red)": "red", "var(--unknown, green)": "green", "var(--self,var(--other, blue))": "blue",
	} {
		if got := v.Expand(input); got != want {
			t.Errorf("%s is %q, want %q", input, got, want)
		}
	}
}

func TestVariableKeywordsAndBoundaries(t *testing.T) {
	parent := &Scope{Values: map[string]string{"--colour": "green", "--dash": "-", "--ten": "10"}}
	child := &Scope{Parent: parent, Values: map[string]string{"--colour": "var(--missing, unset)", "--gone": "var(--missing, initial)"}}
	for input, want := range map[string]string{
		// A fallback keyword applies to the custom property itself.
		"var(--colour)": "green", "var(--gone, blue)": "blue",
		// Substituted tokens do not join their neighbours.
		"var(--dash)-": "- -", "var(--dash)a": "- a", "var(--ten)px": "10 px", "calc(var(--ten)*2)": "calc(10*2)",
	} {
		if got := child.Expand(input); got != want {
			t.Errorf("%s is %q, want %q", input, got, want)
		}
	}
}

func TestVariableReferencesAndCycles(t *testing.T) {
	v := &Scope{Values: map[string]string{
		"--name": "--n", "--n": "20", "--bad": "10px",
		"--a": "var(--b, wrong)", "--b": "var(--c) var(--a)", "--c": "var(--b)",
		"--ok": "var(--n, var(--ok))",
	}}
	for input, want := range map[string]string{
		"var({var(--name)})": "20", "var(var(--bad), {a,b})": "a,b",
		"var(--n)%": "20 %", "var(--a, good)": "good", "var(--ok)": "20",
	} {
		if got := v.Expand(input); got != want {
			t.Errorf("%s = %q, want %q", input, got, want)
		}
	}
}

func TestRandomCacheNames(t *testing.T) {
	v := Scope{Element: &nethtml.Node{Type: nethtml.ElementNode}}
	got := v.ExpandFrom("random(1px, 10px, 1px)", "padding", false, nil, nil)
	if !strings.HasSuffix(got, "px") || got != v.Expand("random(element-scoped ua-padding-1, 1px, 10px, 1px)") {
		t.Fatalf("padding draw %q", got)
	}
	if _, ok := v.Resolve("random(1px, 2s)"); ok {
		t.Fatal("accepted incompatible units")
	}
	if got := v.Expand("random(3px, 3px)"); got != "3px" {
		t.Fatalf("equal bounds: %q", got)
	}
}
