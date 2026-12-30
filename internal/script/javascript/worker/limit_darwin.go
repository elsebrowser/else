package main

import (
	"runtime"
	"runtime/debug"

	"github.com/elsebrowser/else/internal/lib/processlimit"
	"github.com/elsebrowser/else/internal/script/launch"
)

func restrictWorker() error {
	if err := launch.Verify(); err != nil {
		return err
	}
	// Leave headroom for the VM and thread stacks under the hard address
	// space limit. Page script execution itself is single threaded.
	runtime.GOMAXPROCS(1)
	// Module graphs retain linked programs alongside component trees.
	if modules() {
		debug.SetMemoryLimit(256 << 20)
	} else {
		// With less than this, a page that lays out often spends half its time
		// collecting.
		debug.SetMemoryLimit(128 << 20)
	}
	return processlimit.Apply(512 << 20)
}
