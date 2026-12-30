package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPruneResults(t *testing.T) {
	dir := t.TempDir()
	const a = "css/a.html PASS\n"
	const b = "css/b.html?with spaces FAIL mismatch\n"
	const c = "css/c.html PASS\n"
	// Newest first. The two targeted runs together supersede a+b.
	files := []struct {
		name, body string
		keep       bool
	}{
		{"9999999_bbbbbbb-dirty.txt", "css/c.html FAIL\n", true},
		{"8888888-dirty_bbbbbbb.txt", "css/b.html?with spaces PASS\n", true},
		{"7777777_aaaaaaa.txt", a, true},
		{"6666666_aaaaaaa.txt", a, true},
		{"5555555_aaaaaaa.txt", a, true},
		{"4444444_aaaaaaa.txt", b, false},
		{"3333333_aaaaaaa.txt", a, false},
		{"2222222_aaaaaaa.txt", a + c, true}, // only clean result for c
		{"1111111_aaaaaaa.txt", a + b, false},
		{"1111111_aaaaaaa.times.txt", "timings", false},
		{"2222222_aaaaaaa.times.txt", "timings", true},
		{"baseline/passed.txt", a, true},
		{"checks/1111111_aaaaaaa.txt", a, true},
		{"relaxed-fonts/1111111_aaaaaaa.txt", a, true},
		{"custom_table.txt", a, true},
	}
	now := time.Now()
	for i, f := range files {
		file := filepath.Join(dir, f.name)
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(f.body), 0644); err != nil {
			t.Fatal(err)
		}
		when := now.Add(-time.Duration(i) * time.Minute)
		if err := os.Chtimes(file, when, when); err != nil {
			t.Fatal(err)
		}
	}
	if err := pruneResults(dir, filepath.Join(dir, files[0].name)); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		body, err := os.ReadFile(filepath.Join(dir, f.name))
		if f.keep {
			if err != nil || string(body) != f.body {
				t.Errorf("expected %s to be unchanged, got %q, %v", f.name, body, err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Errorf("expected %s to be pruned, got %v", f.name, err)
		}
	}
}
