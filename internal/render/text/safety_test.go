package text_test

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/text"
)

func checkSafe(t *testing.T, output string) {
	t.Helper()
	if !utf8.ValidString(output) {
		t.Fatal("invalid UTF-8 in terminal output")
	}
	for _, r := range output {
		if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
			t.Fatalf("unsafe terminal character %U", r)
		}
	}
}

func TestTerminalControls(t *testing.T) {
	for name, input := range map[string]string{
		"cursor":    "\x1b[2J\x1b[H",
		"title":     "\x1b]0;test\a",
		"clipboard": "\x1b]52;c;dGVzdA==\x1b\\",
		"hyperlink": "\x1b]8;;https://example.invalid\x1b\\label\x1b]8;;\x1b\\",
		"C1":        "\u009b31m\u009dtext\u009c",
		"overwrite": "\b\r\x00\x7f",
		"invalid":   "\xff\xfe\x1b",
	} {
		t.Run(name, func(t *testing.T) {
			checkSafe(t, text.Plain([]byte(input)))
			checkSafe(t, text.Render(document.Page{Title: input, Body: []document.Block{{Text: input}}}))
		})
	}
}

func TestMalformedHTML(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"<title>safe&#x202e;txt</title><p>ok&#27;[31m<b>bold", "safe<U+202E>txt\n\nok[31mbold"},
		{"<p>one<p>two<br>three<!-- unfinished", "one\n\ntwo\nthree"},
		{"<h2>bad\xff\xfe</h2><script>unfinished", "## bad�"},
		{"<ul><li>a<li>b&#x2066;", "- a\n- b<U+2066>"},
	} {
		page, err := html.Parse([]byte(tc.input))
		if err != nil {
			t.Fatal(err)
		}
		got := text.Render(page)
		checkSafe(t, got)
		if got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

func TestDiagnosticSafety(t *testing.T) {
	got := text.Diagnostic("bad\r\nline\u2028text\x1b\u202e")
	if got != "bad<U+000D><U+000A>line<U+2028>text<U+001B><U+202E>" {
		t.Errorf("diagnostic = %q", got)
	}
}

func TestPlainSafety(t *testing.T) {
	got := text.Plain([]byte("a\tb\r\nשלום 👩‍💻\rfile\u202Etxt\u202C"))
	if got != "a    b\nשלום 👩‍💻\nfile<U+202E>txt<U+202C>" {
		t.Errorf("got %q", got)
	}
}

func FuzzTerminalOutput(f *testing.F) {
	for _, seed := range []string{"<p>\x1b[31m", "<title>&#x2069;", "\xff\x00\r\n", strings.Repeat("<div>", 600)} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		checkSafe(t, text.Plain(data))
		checkSafe(t, text.Diagnostic(string(data)))
		if page, err := html.Parse(data); err == nil {
			checkSafe(t, text.Render(page))
		}
	})
}
