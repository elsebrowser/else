package main

import (
	"encoding/json"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"strconv"
)

func readResults(file string) ([]result, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var rows []result
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// Page numbers on the command line and in filenames start at one.
// Keep indices into the original results even for a reordered subset.
func loadPages(file string, numbers []string) ([]result, []int, error) {
	rows, err := readResults(file)
	if err != nil {
		return nil, nil, err
	}
	var pages []int
	for _, a := range numbers {
		n, err := strconv.Atoi(a)
		if err != nil || n < 1 || n > len(rows) {
			return nil, nil, fmt.Errorf("no page %q in %s", a, file)
		}
		pages = append(pages, n-1)
	}
	if len(pages) == 0 {
		for i := range rows {
			pages = append(pages, i)
		}
	}

	return rows, pages, nil
}

func (r result) prefix(number int) string {
	return fmt.Sprintf("%02d-%dx%d-", number, r.Width, r.Height)
}

func (r result) archivePath(dir string, i int) string {
	return filepath.Join(dir, r.prefix(i+1)+"responses.zip")
}

func boxPath(dir string, i int) string {
	return filepath.Join(dir, fmt.Sprintf("%02d.json", i+1))
}

// screenDir holds a picture of each screen of a page, named by where it starts.
func screenDir(dir string, i int) string {
	return filepath.Join(dir, fmt.Sprintf("%02d", i+1))
}

// Keep at most four pages in flight, including results waiting for an
// earlier page. A slot is reused only after its result has been reported.
func orderedPages[T any](pages []int, run func(int) T) iter.Seq2[int, T] {
	return func(yield func(int, T) bool) {
		var slots [4]chan T
		start := func(k int, slot chan T) {
			go func() { slot <- run(pages[k]) }()
		}
		for k := range min(len(slots), len(pages)) {
			slots[k] = make(chan T, 1)
			start(k, slots[k])
		}
		for k, i := range pages {
			slot := slots[k%len(slots)]
			if !yield(i, <-slot) {
				return
			}
			if next := k + len(slots); next < len(pages) {
				start(next, slot)
			}
		}
	}
}
