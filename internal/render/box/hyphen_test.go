package box_test

import (
	"strings"
	"testing"
)

func TestHyphenateCharacter(t *testing.T) {
	for css, want := range map[string]string{
		"":                                "aaaa\u2010",
		"hyphenate-character:auto":        "aaaa\u2010",
		`hyphenate-character:"="`:         "aaaa=",
		`hyphenate-character:"\2022"`:     "aaaa\u2022",
		`hyphenate-character:""`:          "aaaa",
		`hyphenate-character:"="none`:     "aaaa\u2010",
		`-webkit-hyphenate-character:"~"`: "aaaa~",
	} {
		list, _ := lay(t, `<body style="margin:0"><p style='width:60px;`+css+`'>aaaa&shy;aaaa`, 200)
		var text []string
		for _, c := range list.Paint(nil).Commands {
			if c.Text != "" {
				text = append(text, c.Text)
			}
		}
		if got := strings.Join(text, "|"); got != want+"|aaaa" {
			t.Errorf("%s: %q, want %q", css, got, want)
		}
	}
}

func TestAutomaticHyphens(t *testing.T) {
	for _, c := range []struct{ lang, css, text, want string }{
		{"en", "hyphens:auto", "implementation", "imple\u2010|menta\u2010|tion"},
		{"en", "hyphens:auto", "(implementation).", "(imple\u2010|menta\u2010|tion)."},
		{"en", "hyphens:auto", "imple&shy;mentation", "imple\u2010|mentation"},
		{"en", "hyphens:auto", "imple<b></b><i>men</i>tation", "imple\u2010|men|ta\u2010|tion"},
		{"en", "hyphens:auto", "implemen<b>tation</b>", "imple\u2010|men|ta\u2010|tion"},
		{"en", "hyphens:auto;white-space:pre-line", "a\nimplementation", "a|imple\u2010|menta\u2010|tion"},
		{"en", "hyphens:auto;width:3ch;overflow-wrap:anywhere", "implementation", "im\u2010|ple|men|ta\u2010|tio|n"},
		// The last word is only divided at the start of a line, unlike the others.
		{"en", "hyphens:auto", "a window a", "a|win\u2010|dow|a"},
		{"en", "hyphens:auto", "a window", "a|window"},
		{"en", "hyphens:auto", "a window<br>", "a|window"},
		{"en", "hyphens:auto", "a win<b>dow</b>", "a|win|dow"},
		{"en", "hyphens:auto", "a windows,", "a|win\u2010|dows,"},
		{"en", "hyphens:auto;white-space:nowrap", "implementation", "implementation"},
		{"en", "", "implementation", "implementation"},
		{"", "hyphens:auto", "implementation", "implementation"},
	} {
		list, _ := lay(t, `<html lang="`+c.lang+`"><body style="margin:0"><p style='font:20px monospace;width:7ch;`+c.css+`'>`+c.text, 200)
		var text []string
		for _, cmd := range list.Paint(nil).Commands {
			if cmd.Text != "" {
				text = append(text, cmd.Text)
			}
		}
		if got := strings.Join(text, "|"); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.css, c.text, got, c.want)
		}
	}
}

func TestHyphenStyleAcrossSpan(t *testing.T) {
	for _, c := range drawn(t, standards+`<div style="width:4ch;font:16px monospace">abc<span style='hyphenate-character:"=";color:red'>&shy;</span>def</div>`, 200) {
		if c.Text == "=" && c.Colour.R == 255 && c.Colour.G == 0 {
			return
		}
	}
	t.Fatal("missing red hyphen from the inline span")
}
