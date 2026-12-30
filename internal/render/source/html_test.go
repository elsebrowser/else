package source

import (
	"strings"
	"testing"
	"unicode/utf16"
)

func TestSourceFormatting(t *testing.T) {
	const inline = `<P id='a > b'>🌊 <b>one</b> <i>two</i> &amp; three</P>`
	const pre = "<pre>  one\r\n  <b>two</b>\t </pre>"
	const script = `<script>if (a < b) show("<p>");</script>`
	const style = "<style>\n  a { color: red }\n</style>"
	const textarea = "<textarea>  a\n b </textarea>"
	const src = "<!doctype html>\r\n<div><hr>" + inline + pre + script + style + textarea + "<!--end--></div>"
	const pretty = "<!doctype html>\n<div>\n  <hr>\n  " + inline + "\n  " + pre + "\n  " + script + "\n  " + style + "\n  " + textarea + "\n  <!--end-->\n</div>"
	for _, formatted := range []bool{false, true} {
		view := HTML([]byte(src), formatted)
		want := src
		if formatted {
			want = pretty
		}
		if view.Text != want {
			t.Fatalf("formatted=%v\n got %q\nwant %q", formatted, view.Text, want)
		}
		units := utf16.Encode([]rune(view.Text))
		kinds := map[string]string{}
		for _, span := range view.Spans {
			token := string(utf16.Decode(units[span.Start : span.Start+span.Length]))
			kinds[token] = span.Kind
		}
		if kinds["id"] != "attribute" || kinds["'a > b'"] != "value" || kinds["<i>"] != "tag" || kinds["<!--end-->"] != "comment" || kinds["<p>"] != "" {
			t.Fatalf("wrong syntax spans: %v", kinds)
		}
	}
}

func TestSourceIncompleteTag(t *testing.T) {
	const src = "<div><p>Café</p><img title=\"unfinished"
	if original := HTML([]byte(src), false); original.Text != src {
		t.Fatal(original.Text)
	}
	if pretty := HTML([]byte(src), true); !strings.HasSuffix(pretty.Text, `<img title="unfinished`) {
		t.Fatal(pretty.Text)
	}
}

func TestEmbeddedSource(t *testing.T) {
	const css = ".card:hover { /* theme */ color: #123abc; width: calc(50% - 2px); content: '🌊;{}'; }"
	const js = "const msg = \"https://example.com/\"; // let x\r\nif (n < 3) show(`hello ${msg}`);"
	const src = "<STYLE type='text/css'>" + css + "</STYLE><script defer TYPE='module'>" + js + "</script>" +
		"<script type='application/ld+json'>{\"switch\": false}</script><p>return</p>"
	for _, formatted := range []bool{false, true} {
		view := HTML([]byte(src), formatted)
		if !strings.Contains(view.Text, css) || !strings.Contains(view.Text, js) || !formatted && view.Text != src {
			t.Fatalf("changed source: %q", view.Text)
		}
		units := utf16.Encode([]rune(view.Text))
		kinds := map[string]string{}
		end := 0
		for _, span := range view.Spans {
			if span.Start < end || span.Start+span.Length > len(units) {
				t.Fatalf("invalid span: %+v", span)
			}
			end = span.Start + span.Length
			kinds[string(utf16.Decode(units[span.Start:end]))] = span.Kind
		}
		for token, want := range map[string]string{
			".card": "selector", "/* theme */": "comment", "color": "property", "#123abc": "literal",
			"calc": "function", "50%": "literal", "2px": "literal", "'🌊;{}'": "value",
			"const": "keyword", "if": "keyword", "3": "literal", "show": "function",
			`"https://example.com/"`: "value", "// let x": "comment", "`hello ${msg}`": "value",
			"false": "", "return": "", "</script>": "tag",
		} {
			if got := kinds[token]; got != want {
				t.Errorf("formatted=%v: %q has kind %q, want %q", formatted, token, got, want)
			}
		}
	}
}
