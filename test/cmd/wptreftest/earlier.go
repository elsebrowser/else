package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const timesSuffix = ".times.txt"

// lines gives one sorted line per test, so two runs can be compared with diff.
func lines(results []result) string {
	var b strings.Builder
	for _, res := range results {
		// A script's message may span lines.
		fmt.Fprintln(&b, strings.TrimSpace(fmt.Sprintf("%s %s %s", res.Path, res.Outcome, strings.Join(strings.Fields(res.Detail), " "))))
	}
	return b.String()
}

// Query variants can contain spaces. The first verdict separates the
// complete path from the optional diagnostic, which may itself name tests.
func readResult(line string) (result, bool) {
	line = strings.TrimRight(line, "\r\n")
	for i := range len(line) {
		if line[i] != ' ' || i == 0 {
			continue
		}
		word, detail, _ := strings.Cut(line[i+1:], " ")
		switch outcome(word) {
		case pass, fail, broken, skipped:
			return result{Path: line[:i], Outcome: outcome(word), Detail: detail}, true
		}
	}
	return result{}, false
}

// saved reads a complete table. A truncated or ambiguous baseline must not
// silently remove tests from a comparison.
func saved(file string) ([]result, error) {
	body, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var results []result
	for line := range strings.Lines(string(body)) {
		r, ok := readResult(line)
		if !ok || seen[r.Path] {
			return nil, fmt.Errorf("%s:%d: invalid or duplicate result", file, len(results)+1)
		}
		seen[r.Path] = true
		results = append(results, r)
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("%s: empty results", file)
	}
	return results, nil
}

// checkout finds what depends on the changed files of a WPT checkout.
type checkout struct {
	dir   string
	users map[string][]string // the files that load each one looked up so far
}

func (c *checkout) git(args ...string) ([]string, error) {
	out, err := exec.Command("git", append([]string{"-C", c.dir}, args...)...).Output()
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 }), err
}

// touched lists the files that have changed since a revision, committed or
// not, and those that load one of them, as a page does its reference, a sheet
// its font, and so on. It is false if the revision can't be compared with.
func (c *checkout) touched(since string) (map[string]bool, bool) {
	if strings.HasSuffix(since, "-dirty") {
		return nil, false // there is no knowing what it held
	}
	next, err := c.git("diff", "-z", "--name-only", "--no-renames", since, "--")
	if err != nil {
		return nil, false
	}
	files := map[string]bool{}
	for len(next) > 0 {
		var added []string
		for _, name := range next {
			// The headers of a file are part of it.
			name = strings.TrimSuffix(name, ".headers")
			if !files[name] {
				files[name] = true
				added = append(added, name)
			}
		}
		if c.find(added) != nil {
			return nil, false
		}
		next = nil
		for _, name := range added {
			next = append(next, c.users[name]...)
		}
	}
	return files, true
}

// find looks up the files that load each of those named.
func (c *checkout) find(names []string) error {
	wanted := map[string][]string{}
	grep := []string{"grep", "-z", "-l", "-I", "-F"}
	for _, name := range names {
		if _, ok := c.users[name]; ok {
			continue
		}
		c.users[name] = nil
		base := path.Base(name)
		if wanted[base] == nil {
			grep = append(grep, "-e", base)
		}
		wanted[base] = append(wanted[base], name)
	}
	if len(wanted) == 0 {
		return nil
	}
	// Notes and lists of features name tests without loading them.
	found, err := c.git(append(grep, "--", ":!*.md", ":!*.yml", ":!*.htaccess")...)
	// It fails when it finds nothing.
	if exit := (*exec.ExitError)(nil); err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return err
	}
	for _, file := range found {
		body, err := os.ReadFile(filepath.Join(c.dir, file))
		if err != nil {
			return err
		}
		for base, targets := range wanted {
			for _, target := range targets {
				if file != target && c.loads(file, string(body), base, target) {
					c.users[target] = append(c.users[target], file)
				}
			}
		}
	}
	return nil
}

// loads reports whether a file names the target, and not another file that
// has the same base name. An address that leads nowhere may be put together by
// a script, so it counts.
func (c *checkout) loads(file, body, base, target string) bool {
	const ends = " \t\r\n\"'`()<>=,;?#"
	for at := 0; ; {
		i := strings.Index(body[at:], base)
		if i < 0 {
			return false
		}
		i += at
		at = i + len(base)
		if at < len(body) && !strings.ContainsRune(ends+"\\&|", rune(body[at])) {
			continue // the start of a longer name
		}
		address := body[strings.LastIndexAny(body[:i], ends)+1 : at]
		if path.Base(address) != base {
			continue // the end of a longer name
		}
		if _, rest, ok := strings.Cut(address, "//"); ok {
			_, address, _ = strings.Cut(rest, "/")
			address = "/" + address
		}
		if !strings.HasPrefix(address, "/") {
			address = path.Join("/", path.Dir(file), address)
		}
		address = path.Clean(address)[1:]
		if address == target {
			return true
		}
		if _, err := os.Stat(filepath.Join(c.dir, address)); err != nil {
			return true
		}
	}
}

// stale reports whether the files that a test is made from are among those
// touched.
func stale(name string, files map[string]bool) bool {
	name, _, _ = strings.Cut(name, "?")
	return files[name] || files[sourceOf(name)]
}

// Read in the same order for cache reuse and pruning, newest first.
func resultFiles(dir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*_*.txt"))
	if err != nil {
		return nil, err
	}
	files = slices.DeleteFunc(files, func(file string) bool { return strings.HasSuffix(file, timesSuffix) })
	changed := map[string]time.Time{}
	for _, file := range files {
		info, err := os.Stat(file)
		if err != nil {
			return nil, err
		}
		changed[file] = info.ModTime()
	}
	slices.SortStableFunc(files, func(a, b string) int { return changed[b].Compare(changed[a]) })
	return files, nil
}

// passes reads the results in dir and returns the tests whose latest result
// is a pass. Results for another revision of WPT, which is checked out in wpt,
// stand for the tests that are the same in this one. A test that has since
// failed in a newer file is left out, so it runs again.
func passes(dir, wpt, wptRev string, names []string) (map[string]result, error) {
	files, err := resultFiles(dir)
	if err != nil {
		return nil, err
	}
	type difference struct {
		files map[string]bool
		known bool
	}
	since := map[string]difference{wptRev: {known: true}}
	tree := &checkout{dir: wpt, users: map[string][]string{}}
	passed := map[string]result{}
	// Look up the latest result first. Avoid a dependency scan of the
	// entire WPT checkout for revisions containing only unrelated pages.
	pending := make(map[string]bool, len(names))
	for _, name := range names {
		pending[name] = true
	}
	for _, file := range files {
		if len(pending) == 0 {
			break
		}
		rev := strings.TrimSuffix(file[strings.LastIndex(file, "_")+1:], ".txt")
		body, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		for line := range strings.Lines(string(body)) {
			r, ok := readResult(line)
			name := r.Path
			if !ok || !pending[name] {
				continue
			}
			diff, ok := since[rev]
			if !ok {
				diff.files, diff.known = tree.touched(rev)
				since[rev] = diff
			}
			if !diff.known {
				continue
			}
			delete(pending, name)
			if r.Outcome != pass || stale(name, diff.files) {
				continue
			}
			passed[name] = r
		}
	}
	return passed, nil
}

// keep splits names into those still to run and the earlier passes that
// stand for the rest.
func keep(names []string, passed map[string]result) (run []string, kept []result) {
	for _, name := range names {
		if res, ok := passed[name]; ok {
			kept = append(kept, res)
		} else {
			run = append(run, name)
		}
	}
	return run, kept
}

func slowestFirst(results []result) []result {
	return slices.SortedFunc(slices.Values(results), func(a, b result) int {
		return cmp.Or(cmp.Compare(b.Time, a.Time), strings.Compare(a.Path, b.Path))
	})
}

// times lists every test that ran, slowest first, with the time it took
// and how much of that was page scripts, both in milliseconds.
func times(results []result) string {
	var b strings.Builder
	for _, res := range slowestFirst(results) {
		fmt.Fprintf(&b, "%6d %6d %s\n", res.Time.Milliseconds(), res.Script.Milliseconds(), res.Path)
	}
	return b.String()
}

// slowest prints where the time of a run went.
func slowest(w io.Writer, results []result) {
	if len(results) == 0 {
		return
	}
	var all, scripts time.Duration
	for _, res := range results {
		all += res.Time
		scripts += res.Script
	}
	fmt.Fprintf(w, "\nThe %d tests that ran took %s between them, %s of it in page scripts. Slowest:\n", len(results), all.Round(time.Second), scripts.Round(time.Second))
	fmt.Fprintf(w, "%8s %8s\n", "Time", "Scripts")
	for _, res := range slowestFirst(results)[:min(10, len(results))] {
		fmt.Fprintf(w, "%6dms %6dms %s\n", res.Time.Milliseconds(), res.Script.Milliseconds(), res.Path)
	}
}
