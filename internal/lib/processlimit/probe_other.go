//go:build !darwin

package processlimit

import (
	"errors"
	"net"
	"os"
	"time"
)

func probeNetwork() error {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err == nil {
		l.Close()
	}
	if !errors.Is(err, os.ErrPermission) {
		return errors.New("worker listen probe failed")
	}
	c, err := net.DialTimeout("tcp4", "127.0.0.1:1", time.Second)
	if err == nil {
		c.Close()
	}
	if !errors.Is(err, os.ErrPermission) {
		return errors.New("worker connect probe failed")
	}
	return nil
}
