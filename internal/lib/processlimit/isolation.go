package processlimit

import (
	"errors"
	"os"
)

// CheckIsolation requires permission errors for file reads, writes and
// socket operations. Missing files and refused connections do not qualify.
func CheckIsolation() error {
	f, err := os.Open("/private/etc/hosts")
	if err == nil {
		f.Close()
	}
	if !errors.Is(err, os.ErrPermission) {
		return errors.New("worker file read probe failed")
	}
	f, err = os.CreateTemp("/private/tmp", "else-probe-")
	if err == nil {
		f.Close()
		os.Remove(f.Name())
	}
	if !errors.Is(err, os.ErrPermission) {
		return errors.New("worker file write probe failed")
	}
	return probeNetwork()
}
