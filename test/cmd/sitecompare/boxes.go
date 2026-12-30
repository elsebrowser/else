package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"time"

	"github.com/elsebrowser/else/internal/network/snapshot"
)

//go:embed boxes.js
var boxesJS string

// saveChrome replays recorded pages into Chrome offline and writes the box of
// every element, or with full a picture of every screen, for comparison with
// ours. It takes the results file of a replay run, the recordings it used, an
// output directory and the pages wanted, or none for all.
func saveChrome(exe string, args []string, full bool, timeout time.Duration) error {
	if len(args) < 3 {
		return fmt.Errorf("-boxes and -full take RESULTS.json RECORDINGS-DIR OUT-DIR [PAGE-NUMBER ...]")
	}
	rows, pages, err := loadPages(args[0], args[3:])
	if err != nil {
		return err
	}
	if len(pages) == 0 {
		return fmt.Errorf("no pages in %s", args[0])
	}
	if err := os.MkdirAll(args[2], 0o755); err != nil {
		return err
	}
	if exe == "" {
		exe = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
	}
	// The first page runs alone, so a Chrome that cannot start is reported
	// once. The rest run four at a time, each in its own browser.
	type measurement struct {
		height int
		err    error
	}
	measure := func(i int) measurement {
		r := rows[i]
		out := boxPath(args[2], i)
		if full {
			out = screenDir(args[2], i)
		}
		height, err := measureChrome(exe, r.archivePath(args[1], i), out, r, full, timeout)
		return measurement{height, err}
	}
	saved := 0
	var first error
	report := func(i int, m measurement) {
		r := rows[i]
		if m.err != nil {
			fmt.Printf("%2d %s %dx%d: %v\n", i+1, r.URL, r.Width, r.Height, m.err)
			if first == nil {
				first = m.err
			}
			return
		}
		saved++
		fmt.Printf("%2d %s %dx%d: height %d, recorded %d\n", i+1, r.URL, r.Width, r.Height, m.height, r.Chrome.Height)
	}
	report(pages[0], measure(pages[0]))
	if first != nil {
		return first
	}
	for i, m := range orderedPages(pages[1:], measure) {
		report(i, m)
	}
	fmt.Printf("saved %d of %d pages in %s\n", saved, len(pages), args[2])
	return first
}

func measureChrome(exe, archive, out string, r result, full bool, timeout time.Duration) (int, error) {
	data, err := os.ReadFile(archive)
	if err != nil {
		return 0, err
	}
	s, err := snapshot.Replay(data)
	if err != nil {
		return 0, err
	}
	if full {
		// A tall page has many screens to picture, each at least twice.
		timeout += time.Duration(r.Else.Height/r.Height) * 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if full {
		info := capture{har: &harPage{replay: s}}
		err := replaceDir(out, func(dir string) error {
			info.screens = dir
			_, err := chrome(ctx, exe, r.URL, image.Pt(r.Width, r.Height), 1, &info)
			return err
		})
		if err != nil {
			return 0, err
		}
		return info.Height, nil
	}
	var boxes json.RawMessage
	info := capture{har: &harPage{replay: s}, boxes: &boxes}
	if _, err := chrome(ctx, exe, r.URL, image.Pt(r.Width, r.Height), 1, &info); err != nil {
		return 0, err
	}
	return info.Height, os.WriteFile(out, boxes, 0o644)
}

func (p *pipe) boxes() (json.RawMessage, error) {
	var data struct {
		Result           struct{ Value json.RawMessage }
		ExceptionDetails json.RawMessage
	}
	if err := p.call("Runtime.evaluate", params{"expression": boxesJS, "returnByValue": true}, &data); err != nil {
		return nil, err
	}
	if data.ExceptionDetails != nil {
		return nil, fmt.Errorf("Chrome box measurement failed: %s", data.ExceptionDetails)
	}
	return data.Result.Value, nil
}

// saveScreens scrolls through the page and writes a picture of each screen. One
// picture of the whole page would be too tall for Chrome on long pages, and
// would show pinned boxes only once.
func (p *pipe) saveScreens(dir string, height int) error {
	for top, last := 0, -1; ; top += height {
		var at struct {
			Result           struct{ Value float64 }
			ExceptionDetails json.RawMessage
		}
		scroll := fmt.Sprintf("scrollTo({top: %d, behavior: 'instant'}); scrollY", top)
		if err := p.call("Runtime.evaluate", params{"expression": scroll}, &at); err != nil {
			return err
		}
		if at.ExceptionDetails != nil {
			return fmt.Errorf("Chrome could not scroll: %s", at.ExceptionDetails)
		}
		// The last screen starts where the page can't scroll any further.
		y := int(at.Result.Value)
		if y <= last {
			return nil
		}
		last = y
		shot, err := p.settled()
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%06d.png", y)), shot, 0o644); err != nil {
			return err
		}
	}
}

// settled takes pictures of the screen until two in a row are the same. Chrome
// can answer before it has painted all of a screen that it has just scrolled
// to, which leaves white patches. Something that keeps moving ends the wait.
func (p *pipe) settled() ([]byte, error) {
	var last []byte
	for range 20 {
		var shot struct{ Data []byte }
		if err := p.call("Page.captureScreenshot", params{"format": "png"}, &shot); err != nil {
			return nil, err
		}
		if last != nil && bytes.Equal(shot.Data, last) {
			break
		}
		last = shot.Data
		time.Sleep(100 * time.Millisecond)
	}
	return last, nil
}

// replaceDir fills a new directory and puts it in place of dir, so a retake
// leaves one set of screens and never a mix of two captures. A failed fill
// leaves what was there.
func replaceDir(dir string, fill func(string) error) error {
	fresh := dir + ".new"
	if err := os.RemoveAll(fresh); err != nil {
		return err
	}
	if err := os.Mkdir(fresh, 0o755); err != nil {
		return err
	}
	if err := fill(fresh); err != nil {
		os.RemoveAll(fresh)
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.Rename(fresh, dir)
}
