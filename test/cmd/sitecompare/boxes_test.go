package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceDirLeavesOneSet(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "01")
	write := func(name string) func(string) error {
		return func(d string) error { return os.WriteFile(filepath.Join(d, name), nil, 0o644) }
	}
	if err := replaceDir(dir, write("000000.png")); err != nil {
		t.Fatal(err)
	}
	if err := replaceDir(dir, write("000900.png")); err != nil {
		t.Fatal(err)
	}
	failed := errors.New("no Chrome")
	if err := replaceDir(dir, func(d string) error { write("001800.png")(d); return failed }); err != failed {
		t.Fatalf("got %v", err)
	}
	var names []string
	filepath.WalkDir(filepath.Dir(dir), func(p string, _ os.DirEntry, _ error) error {
		names = append(names, filepath.Base(p))
		return nil
	})
	if len(names) != 3 || names[1] != "01" || names[2] != "000900.png" {
		t.Fatalf("left %v, want only the second capture", names)
	}
}
