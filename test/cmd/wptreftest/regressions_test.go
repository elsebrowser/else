package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareResults(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		t.Helper()
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	const before = "a.html?q=one two PASS 3 subtests\nb.html FAIL mismatch\n"
	base := write("base", before)
	for _, tc := range []struct {
		name, text, want string
		fails            bool
	}{
		{"same", "b.html FAIL different detail\na.html?q=one two PASS\n", "0 regressions", false},
		{"gain", before + "c.html PASS\n", "1 added", false},
		{"improved", "a.html?q=one two PASS\nb.html PASS\n", "+ b.html FAIL -> PASS", false},
		{"offsetting changes", "a.html?q=one two FAIL\nb.html PASS\n", "1 regressions, 1 improvements", true},
		{"skipped", "a.html?q=one two SKIP\nb.html FAIL\n", "a.html?q=one two PASS -> SKIP", true},
		{"error", "a.html?q=one two ERROR worker died\nb.html FAIL\n", "PASS -> ERROR", true},
		{"new error", before + "c.html ERROR timeout\n", "ERROR c.html: timeout", true},
		{"missing", "a.html?q=one two PASS\n", "MISSING b.html", true},
		{"duplicate", before + "b.html PASS\n", "duplicate", true},
		{"timings", "   30  10 a.html\n", "invalid", true},
		{"empty", "", "empty", true},
		{"unknown", "a.html UNKNOWN\n", "invalid", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			err := compareResults(&out, base, write("current", tc.text))
			if err != nil {
				out.WriteString(err.Error())
			}
			if (err != nil) != tc.fails || !strings.Contains(out.String(), tc.want) {
				t.Fatalf("got %q, error %v", out.String(), err)
			}
		})
	}
}

func TestResultWithSpaces(t *testing.T) {
	r := result{Path: "css/t.html?foo= one  two", Outcome: fail, Detail: "expected PASS in frame"}
	if got, ok := readResult(lines([]result{r})); !ok || got != r {
		t.Fatalf("round trip: %+v, %v", got, ok)
	}
}
