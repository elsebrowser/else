package processlimit

import (
	"errors"
	"os"
	"syscall"
)

// Use numeric socket addresses so the worker does not link a DNS resolver
// just to verify the sandbox. The parent bounds worker startup.
func probeNetwork() error {
	for _, port := range []int{0, 1} {
		fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
		if err == nil {
			addr := &syscall.SockaddrInet4{Port: port, Addr: [4]byte{127, 0, 0, 1}}
			if port == 0 {
				err = syscall.Bind(fd, addr)
				if err == nil {
					err = syscall.Listen(fd, 1)
				}
			} else {
				err = syscall.Connect(fd, addr)
			}
			syscall.Close(fd)
		}
		if !errors.Is(err, os.ErrPermission) {
			return errors.New("worker socket probe failed")
		}
	}
	return nil
}
