package parser

import (
	"fmt"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/syntax"
)

func TestRecovery(t *testing.T) {
	r := Parse(`/* comment */ @import 'x'; @media screen { b{color:red} } p{ content:";}";x:url(a;b); broken; color: /*c*/ Blue ! important; z:a\;b;} h1 { color: red`)
	if len(r) != 2 || r[0].Selector != "p" || len(r[0].Declarations) != 4 || r[0].Declarations[2] != (Declaration{"color", "Blue", true}) || r[1].Selector != "h1" {
		t.Fatalf("%+v", r)
	}
	if len(Parse("a{"+strings.Repeat("(", 40)+"color:red}")) != 0 {
		t.Fatal("excess nesting")
	}
}

func TestSupportsFallback(t *testing.T) {
	const condition = "(((content-visibility: auto) and (text-size-adjust: auto)) or (margin-trim: none))"
	rules := ParseWidth("@supports "+condition+"{a{color:red}} @supports not "+condition+"{*,::before,::after{--align:initial}} @supports (display:flex) and (gap:8px){@media (min-width:600px){p{color:green}}} @supports not (broken){x{color:green}} @supports (color:green) or(color:blue){y{color:red}} @supports not unknown(x) and (color:green){y{color:red}}", 800)
	// An unknown group is unsupported, while a malformed condition never applies.
	if len(rules) != 3 || rules[0].Selector != "*,::before,::after" || rules[1].Selector != "p" || rules[2].Selector != "x" {
		t.Fatal(rules)
	}
}

func TestStraySemicolon(t *testing.T) {
	rules := Parse("a{x:1};b{x:1}c{x:1}@charset 'x';d{x:1}test;@media print{e{x:1}}f{x:1}")
	var got string
	for _, r := range rules {
		got += r.Selector
	}
	if got != "acdf" {
		t.Fatal(got)
	}
}

// A block after a name with two dashes is a rule that matches nothing, and
// takes nothing after it along.
func TestDashedPrelude(t *testing.T) {
	for source, want := range map[string]string{
		"--x{--x:0 a b}@media{:root,.t{c:1;d:2}.e{f:1}}.g{h:1}": "--x :root,.t .e .g ",
		"--x:hover{a:1}.b{c:1}":                                 ".b ",
		".a{--x{b:1}c:1}.d{e:1}":                                ".a --x .a .d ",
	} {
		var got string
		for _, r := range ParseWidth(source, 800) {
			got += r.Selector + " "
		}
		if got != want {
			t.Errorf("%q: %q, want %q", source, got, want)
		}
	}
}

// A string cut short by a line break is invalid, but one the input leaves
// open is closed, even when only white space follows.
func TestUnterminatedValues(t *testing.T) {
	for source, want := range map[string]int{
		"a{color:green;color:var(--a, \"\n":       1,
		"a{color:green;color:var(--a, url(\"\n":   1,
		"a{color:green;color:var(--a, \"":         2,
		"a{color:green;color:var(--a, \"x\")}\n":  2,
		"a{color:green;color:{ [ var(--a) ] }}\n": 2,
	} {
		rules := Parse(source)
		if len(rules) != 1 || len(rules[0].Declarations) != want {
			t.Errorf("%q gave %v, want %d declarations", source, rules, want)
		}
	}
}

func TestNesting(t *testing.T) {
	for source, want := range map[string]string{
		".a{x:1;&:hover{y:2}z:3}":       ".a x;.a:hover y;.a z;",
		".a{.b &{x:1}> .c{y:1}.d{z:1}}": ".b :is(.a) x;.a > .c y;.a .d z;",
		".a,.b{& + &{x:1}.c,&.d{y:1}}":  ":is(.a,.b) + :is(.a,.b) x;:is(.a,.b) .c,:is(.a,.b).d y;",
		".a{.b{.c{x:1}}}":               ".a .b .c x;",
		".a{@media (min-width:1px){x:1;b{y:1}}@media (min-width:999px){z:1}}": ".a x;.a b y;",
		`.a{[t="&"]{x:1}--v:{y:1};w:1;@font-face{z:1}}`:                       `.a [t="&"] x;.a --v w;`,
		"@media (min-width:1px){.a{b{x:1}}}c{y:1}":                            ".a b x;c y;",
		".a{x:1;; {y:1}}d{z:1}":                                               ".a x;d z;",
	} {
		var got string
		for _, r := range ParseWidth(source, 500) {
			got += r.Selector
			for _, d := range r.Declarations {
				got += " " + d.Name
			}
			got += ";"
		}
		if got != want {
			t.Errorf("%s\n got %s\nwant %s", source, got, want)
		}
	}
	deep := strings.Repeat("&,& &{", 30) + "x:1" + strings.Repeat("}", 30)
	for _, r := range Parse(".a{" + deep + "}") {
		if len(r.Selector) > maxNested {
			t.Fatal(len(r.Selector))
		}
	}
}

func TestByteOrderMark(t *testing.T) {
	src := "\ufeff@import 'x';@namespace 'y';a{x:1}"
	if rules := Parse(src); len(rules) != 1 || rules[0].Selector != "a" || len(Imports(src, anySelector)) != 1 || Namespaces(src)[""] != "y" {
		t.Fatal(rules, Imports(src, anySelector), Namespaces(src))
	}
	rules := Parse("\ufeffa{x:1}@foo } ) ; b{x:1}}c{x:1}d{x:1}")
	if len(rules) != 4 || rules[1].Selector != "b" || rules[2].Selector != "}c" || rules[3].Selector != "d" {
		t.Fatal(rules)
	}
}

func TestDeclarationsWithInvalidText(t *testing.T) {
	got := Declarations("color: \x95\x95\x95vAr(--x)")
	if len(got) != 1 || got[0].Value != "\x95\x95\x95var(--x)" {
		t.Fatalf("got %+v", got)
	}
}

func TestSheetCache(t *testing.T) {
	var cache SheetCache
	const src = `@keyframes x {from{--x:0}} @media (min-width:500px) and (min-height:400px){p{color:red}}`
	for _, size := range [][2]int{{600, 500}, {600, 300}, {300, 500}, {600, 500}} {
		state := SheetState{Height: size[1]}
		ParseSheet("@keyframes x {from{--x:1}}", size[0], &state)
		rules := cache.Parse(NewSource(src), size[0], &state)
		if (len(rules) > 0) != (size[0] >= 500 && size[1] >= 400) || len(state.Frames["x"]) != 1 || state.Frames["x"][0].Declarations[0].Value != "0" {
			t.Fatalf("wrong media or keyframes for %v", size)
		}
		ParseSheet("@keyframes x {from{--x:1}}", size[0], &state)
	}
	if len(cache.entries) != 3 {
		t.Fatalf("cached %d viewport variants", len(cache.entries))
	}
	for range 2 {
		var state SheetState
		cache.Parse(NewSource("@layer a,b;"), 400, &state)
		if state.layer(0, "b") != 2 {
			t.Fatal("lost layer order")
		}
	}
}

func TestSheetCacheMotion(t *testing.T) {
	defer media.ReduceMotion(media.ReducedMotion())
	var cache SheetCache
	const src = "@media (prefers-reduced-motion:reduce){p{color:red}}"
	for _, reduce := range []bool{false, true, false} {
		media.ReduceMotion(reduce)
		if rules := cache.Parse(NewSource(src), 800, &SheetState{}); (len(rules) > 0) != reduce {
			t.Fatalf("reduced motion = %t, got %d rules", reduce, len(rules))
		}
	}
}

func TestSheetCacheScheme(t *testing.T) {
	var cache SheetCache
	const src = "@media (prefers-color-scheme:dark){p{color:red}}"
	for _, dark := range []bool{false, true, false} {
		if rules := cache.Parse(NewSource(src), 800, &SheetState{Dark: dark}); (len(rules) > 0) != dark {
			t.Fatalf("dark = %t, got %d rules", dark, len(rules))
		}
	}
}

// A page whose scripts don't run matches scripting: none.
func TestSheetCacheScripting(t *testing.T) {
	defer media.SetScripting(false)
	var cache SheetCache
	const src = "@media (scripting:none){p{color:red}}"
	for _, on := range []bool{false, true, false} {
		media.SetScripting(on)
		if rules := cache.Parse(NewSource(src), 800, &SheetState{}); (len(rules) > 0) == on {
			t.Fatalf("scripting = %t, got %d rules", on, len(rules))
		}
	}
}

func TestEscapedNames(t *testing.T) {
	for src, want := range map[string]string{
		`\63 olor: gr\65 en`:           "color: green",
		`back\47round: U\Rl(a\ b.png)`: `background: URl(a\ b.png)`,
		`content: "\65" \6fpen-quote`:  `content: "\65" open-quote`,
		`width: 10px\9`:                `width: 10px\9`,
		`color: rgb(0, 128, 0`:         `color: rgb(0, 128, 0)`,
		`content: '\'a\''`:             `content: '\'a\''`,
	} {
		decl := Declarations(src)
		if len(decl) != 1 || decl[0].Name+": "+decl[0].Value != want {
			t.Errorf("%s: %v, want %s", src, decl, want)
		}
	}
}

func anySelector(string) bool { return true }

func TestImports(t *testing.T) {
	for src, want := range map[string]string{
		`@charset "utf-8"; <!-- @import "a.css"; --> @import url( b\).css );`: `"a.css"|url( b\).css )`,
		`@unknown x; @unknown { y } @import "a.css"; p {} @import "b.css";`:   `"a.css"`,
		`@import "a.css" layer(x) print;`:                                     `"a.css" layer(x) print`,
		`@media; @page; @charset; @import "a.css";`:                           `"a.css"`,
		`# {} @import "a.css";`:                                               `"a.css"`,
		`@import "a.css`:                                                      `"a.css"`,
		`@import url(a.css`:                                                   `url(a.css)`,
		`@media print {} @import "a.css";`:                                    ``,
		`@namespace "x"; @import "a.css";`:                                    ``,
		`@ import "a.css"; @import "b.css";`:                                  ``,
	} {
		if got := strings.Join(Imports(src, func(s string) bool { return s != "#" }), "|"); got != want {
			t.Errorf("%s: %q, want %q", src, got, want)
		}
	}
	// What starts with an at sign alone spoils the rule after it.
	if rules := Parse(`@ import "a"; p {color: red} p {color: green}`); len(rules) != 1 || rules[0].Declarations[0].Value != "green" {
		t.Errorf("rules after a stray at sign: %v", rules)
	}
}

// Brackets, quotes and comments mean nothing in an address without quotes.
func TestBareAddresses(t *testing.T) {
	for _, value := range []string{`url(a/*b)`, `url(a"b)`, `url(a[{b)`, `URL( a'(b )`, `url(a\)b)`} {
		rules := Parse("a{background:" + value + "} b{color:red}")
		if len(rules) != 2 || rules[1].Selector != "b" {
			t.Errorf("%s: %v", value, rules)
		}
	}
	for value, want := range map[string]string{`url(a/*b*/c.png)`: "a/*b*/c.png", `url( a\)b )`: "a)b", `url("a)b")`: "a)b"} {
		if got, ok := syntax.Address(value); !ok || got != want {
			t.Errorf("%s: %q %v", value, got, ok)
		}
	}
}

// A long selector with thousands of rules nested in it is copied into each,
// so the sheet's nested selectors are held to a multiple of its size.
func TestNestingGrowth(t *testing.T) {
	var classes strings.Builder
	for i := range 6000 {
		fmt.Fprintf(&classes, ".abcd%04d,", i)
	}
	src := strings.TrimSuffix(classes.String(), ",") + "{" + strings.Repeat("b{c:d}", 12000) + "}"
	size := 0
	for _, r := range Parse(src) {
		size += len(r.Selector)
	}
	if size == 0 || size > maxNested+nestedGrowth*len(src) {
		t.Fatalf("%d bytes of selectors from a sheet of %d", size, len(src))
	}
	if rules := Parse(".a,.b{c{d:e} f{g:h}}"); len(rules) != 2 {
		t.Fatal(rules)
	}
}

func TestExclusionsPreserveSheetState(t *testing.T) {
	const src = `@layer outer { .absent {color:red} @media (min-width:100px) {p{width:12px}} }
 @font-face{font-family:x;src:url(x)}
 @keyframes x{from{opacity:0}}
 .also-absent{width:1px}
 @layer second {p{color:blue}}`
	var state SheetState
	filtered := NewSource(src).ParseExcluding(800, &state, []byte{0b101})
	if len(filtered) != 5 || filtered[0].Selector != "" || filtered[1].Selector != "p" || filtered[2].Selector != "@font-face" || filtered[3].Selector != "" || filtered[4].Layer <= filtered[1].Layer || len(state.Frames["x"]) != 1 {
		t.Fatal(filtered)
	}
	if all := ParseSheet(src, 800, &state); len(all) != 5 || all[0].Selector != ".absent" || all[3].Selector != ".also-absent" {
		t.Fatal("exclusions leaked into later parse", all)
	}
}

func TestKeyframeMath(t *testing.T) {
	frames := readFrames("min(25%, 50%){opacity:0}clamp(0%, 75%, 100%){opacity:1}max(5px, 4px){opacity:0}")
	if len(frames) != 2 || frames[0].At != .25 || frames[1].At != .75 {
		t.Fatalf("unexpected keyframes: %+v", frames)
	}
}
