package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
)

// Compare paths, not totals. A new pass cannot cancel out a lost one.
// Errors mean the runner could not establish a result, even for a new test.
func compareResults(w io.Writer, baseline, current string) error {
	before, err := saved(baseline)
	if err != nil {
		return err
	}
	after, err := saved(current)
	if err != nil {
		return err
	}
	old := make(map[string]outcome, len(before))
	for _, r := range before {
		old[r.Path] = r.Outcome
	}
	var lost, gained, added, failed int
	for _, r := range after {
		prev, found := old[r.Path]
		delete(old, r.Path)
		if !found {
			added++
		}
		switch {
		case prev == pass && r.Outcome != pass:
			lost++
			fmt.Fprintf(w, "- %s PASS -> %s\n", r.Path, r.Outcome)
		case found && prev != pass && r.Outcome == pass:
			gained++
			fmt.Fprintf(w, "+ %s %s -> PASS\n", r.Path, prev)
		}
		if r.Outcome == broken {
			failed++
			fmt.Fprintf(w, "ERROR %s: %s\n", r.Path, r.Detail)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(old)) {
		fmt.Fprintf(w, "MISSING %s (was %s)\n", name, old[name])
	}
	fmt.Fprintf(w, "%d tests: %d regressions, %d improvements, %d added, %d missing, %d errors\n",
		len(after), lost, gained, added, len(old), failed)
	if lost+len(old)+failed > 0 {
		return errors.New("WPT regression check failed")
	}
	return nil
}
