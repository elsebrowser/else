// Command wptreftest measures reftests and testharness.js tests from a
// separate checkout of web-platform-tests. Page scripts run in the else-js
// worker, as in the browser. It reads local files only and never uses the
// network.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/render/typography"
)

type outcome string

const (
	pass    outcome = "PASS"
	fail    outcome = "FAIL"
	broken  outcome = "ERROR" // Engine errors, panics and timeouts.
	skipped outcome = "SKIP"
)

type result struct {
	Path    string
	Outcome outcome
	Detail  string
	// Time is how long the test took, and Script how much of that was
	// spent running page scripts in the worker.
	Time, Script time.Duration
}

func runAll(command, second func() *exec.Cmd, names []string, workers int) []result {
	results := make([]*result, len(names))
	var all, late []int
	for i := range names {
		all = append(all, i)
	}
	runSome(command, names, all, results, workers)
	for i, res := range results {
		if res.timedOut() {
			late = append(late, i)
		}
	}
	runSome(second, names, late, results, max(1, workers/4))
	var out []result
	for _, res := range results {
		if res != nil {
			out = append(out, *res)
		}
	}
	return out
}

// runSome runs the tests at some places of names, and puts their results in
// the same places.
func runSome(command func() *exec.Cmd, names []string, places []int, results []*result, workers int) {
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(workers, len(places)) {
		wg.Go(func() {
			var w process
			defer w.close()
			for i := range jobs {
				start := time.Now()
				if results[i] = w.run(command, names[i]); results[i] != nil {
					results[i].Time = time.Since(start)
				}
			}
		})
	}
	for _, i := range places {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
}

func revision(dir string) string {
	out, err := exec.Command("git", "-C", dir, "describe", "--always", "--dirty", "--exclude=*").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

func run() error {
	args := os.Args[1:]
	child := len(args) > 0 && args[0] == "--wpt-worker"
	if child {
		args = args[1:]
	}
	dir := flag.String("wpt", os.Getenv("WPT"), "web-platform-tests checkout (default $WPT)")
	directory := "testdata/wpt"
	if typography.RelaxedWPTFonts {
		directory += "/relaxed-fonts"
		if !child {
			fmt.Println("Relaxed WPT fonts enabled. These results do not represent the browser defaults.")
		}
	}
	out := flag.String("out", directory, "results directory")
	workers := flag.Int("workers", runtime.GOMAXPROCS(0), "tests to run at once")
	timeout := flag.Duration("timeout", 10*time.Second, "time limit for each test")
	flag.IntVar(&patience, "patience", 1, "how many times longer than usual to give each test")
	images := flag.Bool("images", false, "save test and reference PNGs for each failure")
	worker := flag.String("js", "", "else-js worker that runs page scripts (default beside this command)")
	flag.BoolVar(&subtests, "subtests", false, "print every failing subtest in full")
	scriptErrors := flag.Bool("script-errors", false, "print what page scripts throw")
	flag.BoolVar(&failures, "failures", false, "list each test of a feature every browser has that did not pass")
	compare := flag.Bool("compare", false, "compare BASELINE CURRENT result files without running tests")
	sheet := flag.String("scoresheet", "", "write a Markdown (.md) or HTML (.html) scoresheet")
	score := flag.String("score", "", "print the table for a file of earlier results, running nothing")
	full := flag.Bool("full", false, "run every test, including those that passed in earlier results")
	faint := flag.Int("faint", 80, "largest colour difference, of 255, that still matches a reference; 0 for none")
	faintPixels := flag.Int("faint-pixels", 500, "most pixels that may differ that faintly")
	edge := flag.Int("edge", 140, "largest colour difference, of 255, that still matches a reference when it is only at the edges of text and shapes; 0 for none")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "Usage: wptreftest -wpt DIR [options] css/FOLDER...")
		fmt.Fprintln(flag.CommandLine.Output(), "       wptreftest -compare BASELINE CURRENT")
		flag.PrintDefaults()
	}
	if err := flag.CommandLine.Parse(args); err != nil {
		return err
	}
	if *compare {
		if flag.NArg() != 2 || flag.Arg(0) == "" || flag.Arg(1) == "" {
			return errors.New("-compare requires BASELINE and CURRENT result files")
		}
		return compareResults(os.Stdout, flag.Arg(0), flag.Arg(1))
	}
	printReport := func(results []result, reused int) error {
		place := newFeatures(*dir).standing
		report(os.Stdout, results, place)
		if *sheet == "" {
			return nil
		}
		return writeScoresheet(*sheet, scoresheet(results, place, reused))
	}
	if *dir != "" && *score != "" {
		results, err := saved(*score)
		if err != nil {
			return err
		}
		return printReport(results, 0)
	}
	if *dir == "" || flag.NArg() == 0 || *workers < 1 || patience < 1 {
		flag.Usage()
		return errors.New("a WPT checkout and at least one folder are required")
	}
	root, err := os.OpenRoot(*dir)
	if err != nil {
		return err
	}
	defer root.Close()
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if *worker == "" {
		*worker = filepath.Join(filepath.Dir(self), "else-js")
	}
	if _, err := os.Stat(*worker); err != nil {
		return fmt.Errorf("no JavaScript worker at %s: build it with make wpt-reftests", *worker)
	}
	r := &runner{root: generated{root.FS()}, timeout: *timeout * time.Duration(patience), worker: *worker, errors: *scriptErrors, faint: fuzz{difference: *faint, pixels: *faintPixels}, edge: *edge}
	if *images {
		r.images = filepath.Join(*out, "images")
	}
	if child {
		content.NativeImages = gifImages{}
		return r.serve()
	}
	names, err := discover(root.FS(), flag.Args())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return err
	}
	workerArgs := append([]string{"--wpt-worker"}, args...)
	command := func() *exec.Cmd { return exec.Command(self, workerArgs...) }
	second := func() *exec.Cmd {
		cmd := command()
		cmd.Args = slices.Insert(cmd.Args, 2, fmt.Sprintf("-patience=%d", secondPatience))
		return cmd
	}
	elseRev, wptRev := revision("."), revision(*dir)
	var kept []result
	if !*full {
		passed, err := passes(*out, *dir, wptRev, names)
		if err != nil {
			return err
		}
		names, kept = keep(names, passed)
	}
	start := time.Now()
	ran := runAll(command, second, names, *workers)
	results := slices.SortedFunc(slices.Values(append(kept, ran...)), func(a, b result) int { return strings.Compare(a.Path, b.Path) })
	if len(results) == 0 {
		return errors.New("no tests found")
	}

	fmt.Printf("Else %s, WPT %s, %d tests in %s\n", elseRev, wptRev, len(results), time.Since(start).Round(time.Second))
	if len(kept) > 0 {
		fmt.Printf("%d of them passed in earlier results and were not run again. Use -full to run every test.\n", len(kept))
	}
	fmt.Println()
	if err := printReport(results, len(kept)); err != nil {
		return err
	}
	slowest(os.Stdout, ran)

	name := elseRev + "_" + wptRev
	file := filepath.Join(*out, name+".txt")
	if err := os.WriteFile(file, []byte(lines(results)), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(*out, name+timesSuffix), []byte(times(ran)), 0o644); err != nil {
		return err
	}
	fmt.Println("\nResults:", file)
	if *out == directory {
		if err := pruneResults(directory, file); err != nil {
			fmt.Fprintln(os.Stderr, "Could not prune WPT results:", err)
		}
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "wptreftest:", err)
		os.Exit(1)
	}
}
