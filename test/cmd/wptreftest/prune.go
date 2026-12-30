package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var runTable = regexp.MustCompile(`^[0-9a-f]{4,64}(-dirty)?_[0-9a-f]{4,64}(-dirty)?\.txt$`)

// A targeted run can cover only part of an older table. Drop that table
// only once all of its tests have newer results, including failures.
func pruneResults(dir, current string) error {
	files, err := resultFiles(dir)
	if err != nil {
		return err
	}
	const recent = 5
	if len(files) <= recent {
		return nil
	}
	seen := make(map[string]bool) // true if a clean WPT result exists
	count := 0
	for _, file := range files {
		if !runTable.MatchString(filepath.Base(file)) {
			continue
		}
		info, err := os.Lstat(file)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		rows, err := saved(file)
		if err != nil {
			return err
		}
		count++
		keep := count <= recent || file == current
		// A dirty WPT checkout cannot supply cached passes to a clean one.
		dirty := strings.HasSuffix(file, "-dirty.txt")
		for _, row := range rows {
			if clean, found := seen[row.Path]; !found || (!dirty && !clean) {
				keep = true
				seen[row.Path] = !dirty
			}
		}
		if keep {
			continue
		}
		if err := os.Remove(file); err != nil {
			return err
		}
		if err := os.Remove(strings.TrimSuffix(file, ".txt") + timesSuffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
