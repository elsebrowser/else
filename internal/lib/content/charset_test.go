package content

import "testing"

func TestStyleText(t *testing.T) {
	for _, tt := range []struct{ body, header, want string }{
		{"é", "text/css", "é"},
		{"\xef\xbb\xbfé", "text/css; charset=iso-8859-1", "é"},
		{"\xfe\xff\x00a\x00\xe9", "text/css", "aé"},
		{"\xe9", "text/css; charset=windows-1252", "é"},
		{"@charset \"windows-1252\"; \xe9", "text/css", "@charset \"windows-1252\"; é"},
		{"@charset \"windows-1251\"; \xe9", "text/css; charset=windows-1252", "@charset \"windows-1251\"; é"},
		{"@charset \"utf-16\"; é", "text/css; charset=nonsense", "@charset \"utf-16\"; é"},
		{"@charset 'windows-1252'; é", "text/css", "@charset 'windows-1252'; é"},
	} {
		if got := string(StyleText([]byte(tt.body), tt.header)); got != tt.want {
			t.Errorf("%q as %q: %q, want %q", tt.body, tt.header, got, tt.want)
		}
	}
}
