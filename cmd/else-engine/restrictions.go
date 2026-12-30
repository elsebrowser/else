package main

import "github.com/elsebrowser/else/internal/lib/processlimit"

const rendererGrowth = 512 << 20

// Run before the ready frame and before reading any document bytes.
// Refusal, timeout and missing files do not count as permission denial.
func restricted() error {
	if err := processlimit.Apply(rendererGrowth); err != nil {
		return err
	}
	return processlimit.CheckIsolation()
}
