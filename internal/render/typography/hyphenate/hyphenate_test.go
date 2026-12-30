package hyphenate

import (
	"slices"
	"testing"
)

func TestPoints(t *testing.T) {
	for _, c := range []struct{ language, word, want string }{
		{"en", "hyphenation", "hy-phen-ation"},
		{"en-US", "implementation", "im-ple-men-ta-tion"},
		{"EN-gb", "regulation", "reg-u-la-tion"},
		{"en", "engines", "en-gines"},
		{"en", "project", "project"}, // from the list of exceptions
		{"en", "associate", "as-so-ciate"},
		{"en", "cafés", "cafés"},
		{"en", "door", "door"},
		{"en", "Implementation", "Implementation"},
		{"en", "\"Redeem\"", "\"Re-deem\""},
		{"en", "iTerm2", "iTer-m2"},
		{"en", "slowly,", "slow-ly,"},
		{"en", "node.js", "node.js"},
		{"en", "only", "only"},
		{"de", "Hunderttausende", "Hun-dert-tau-sen-de"},
		{"de-DE", "Feiertagen", "Fei-er-ta-gen"},
		{"de", "wollen", "wol-len"},
		{"de", "Zeitpunkt", "Zeit-punkt"},
		{"de", "größer", "grö-ßer"},
		{"", "implementation", "implementation"},
		{"fr", "implementation", "implementation"},
		{"eng", "implementation", "implementation"},
	} {
		got, from := "", 0
		for _, at := range Points(c.language, c.word) {
			got, from = got+c.word[from:at]+"-", at
		}
		if got += c.word[from:]; got != c.want {
			t.Errorf("%q %s: %s, want %s", c.language, c.word, got, c.want)
		}
	}
}

func TestHyphenLimits(t *testing.T) {
	for _, tc := range []struct {
		limits [3]int
		want   []int
	}{
		{[3]int{8}, nil},
		{[3]int{0, 2, 2}, []int{2, 4}},
		{[3]int{0, 3, 2}, []int{4}},
		{[3]int{0, 2, 4}, []int{2}},
		{[3]int{0, 3, 4}, nil},
	} {
		if got := WithLimits("en-US", "example", tc.limits); !slices.Equal(got, tc.want) {
			t.Errorf("limits %v: got %v want %v", tc.limits, got, tc.want)
		}
	}
}
