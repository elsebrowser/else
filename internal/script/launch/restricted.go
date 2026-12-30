//go:build !jsfixture

package launch

import "github.com/elsebrowser/else/internal/lib/processlimit"

const fixture = false

// Verify runs in the worker before reading the first byte from the host.
func Verify() error { return processlimit.CheckIsolation() }
