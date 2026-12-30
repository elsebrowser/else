//go:build !darwin

package processlimit

import "errors"

func Apply(uint64) error { return errors.New("address space enforcement unavailable") }
