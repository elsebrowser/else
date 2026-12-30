package processlimit

import (
	"errors"
	"fmt"
	"syscall"
)

// This bounds virtual address space growth, including runtime mappings.
// Already reserved pages can become resident without growing the map.
func Apply(growth uint64) error {
	var inherited syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_AS, &inherited); err != nil {
		return err
	}

	// XNU rejects limits below the current map size with EINVAL. Locate
	// the smallest accepted limit to within a page, keeping the inherited
	// hard limit until the search is complete.
	low, high := uint64(0), inherited.Cur
	for high-low > uint64(syscall.Getpagesize()) {
		mid := low + (high-low)/2
		switch err := syscall.Setrlimit(syscall.RLIMIT_AS, &syscall.Rlimit{Cur: mid, Max: inherited.Max}); err {
		case nil:
			high = mid
		case syscall.EINVAL:
			low = mid
		default:
			return err
		}
	}
	limit := min(high+growth, inherited.Cur)
	r := syscall.Rlimit{Cur: limit, Max: limit}
	if err := syscall.Setrlimit(syscall.RLIMIT_AS, &r); err != nil {
		return err
	}

	// Fail closed on systems that accept the setting but ignore it.
	b, err := syscall.Mmap(-1, 0, int(growth*2), syscall.PROT_NONE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
	if err == nil {
		syscall.Munmap(b)
		return errors.New("RLIMIT_AS allowed oversized mapping")
	}
	if err != syscall.ENOMEM {
		return fmt.Errorf("mapping probe: %w", err)
	}
	return nil
}
