//go:build jsfixture

package main

import (
	"log"
	"os"
	"runtime/pprof"
)

func init() {
	dir := os.Getenv("ELSE_SCROLL_PROFILE")
	if dir == "" {
		return
	}
	profileScroll = func() func() {
		f, err := os.CreateTemp(dir, "first-*.pprof")
		if err != nil {
			log.Fatal(err)
		}
		if err := pprof.StartCPUProfile(f); err != nil {
			log.Fatal(err)
		}
		return func() {
			pprof.StopCPUProfile()
			if err := f.Close(); err != nil {
				log.Fatal(err)
			}
		}
	}
}
