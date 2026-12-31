// Command jsreplay checks JavaScript startup against saved Else responses.
// It uses the CLI session, which waits for startup work before returning.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/network/snapshot"
)

func main() {
	if len(os.Args) < 4 {
		fmt.Fprintln(os.Stderr, "usage: jsreplay URL WIDTHxHEIGHT ARCHIVE.zip ...")
		os.Exit(2)
	}
	w, h, _ := strings.Cut(os.Args[2], "x")
	width, errW := strconv.Atoi(w)
	height, errH := strconv.Atoi(h)
	if errW != nil || errH != nil || width <= 0 || height <= 0 {
		fmt.Fprintln(os.Stderr, "expected a positive viewport such as 1280x900")
		os.Exit(2)
	}
	status := 0
	for i, path := range os.Args[3:] {
		start := time.Now()
		r := replay(path, os.Args[1], width, height)
		// Identify inputs by order. Paths and page diagnostics may be private.
		fmt.Printf("%d %s %s warnings=%d\n", i+1, r.outcome(), time.Since(start).Round(time.Millisecond), r.warnings)
		if r.failure != "" || r.missing {
			status = 1
		}
	}
	os.Exit(status)
}

type result struct {
	failure  string
	missing  bool
	warnings int
}

func (r *result) diagnostic(err error) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		r.failure = "timeout"
	case strings.HasPrefix(err.Error(), "JavaScript skipped:"):
		r.failure = "fallback"
	default:
		r.warnings++
	}
}

func (r result) outcome() string {
	if r.failure != "" {
		if r.missing {
			return r.failure + " incomplete"
		}
		return r.failure
	}
	if r.missing {
		return "incomplete"
	}
	return "loaded"
}

func replay(path, address string, width, height int) result {
	data, err := os.ReadFile(path)
	if err != nil {
		return result{failure: "unreadable"}
	}
	archive, err := snapshot.Replay(data)
	if err != nil {
		return result{failure: "invalid"}
	}
	c := client.New()
	c.WrapTransport = archive.Wrap
	s := session.New(c)
	s.SetViewport(width, height)
	var r result
	s.EnableJavaScript(r.diagnostic)
	if err := s.Open(context.Background(), address); err != nil {
		r.failure = "navigation-failed"
		if errors.Is(err, context.DeadlineExceeded) {
			r.failure = "timeout"
		}
	}
	_, err = archive.Finish()
	r.missing = err != nil
	return r
}
