//go:build jsfixture

package launch

// Only for local fixtures and benchmarks. There is no runtime opt-out.
const fixture = true

func Verify() error { return nil }
