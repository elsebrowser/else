//go:build !darwin

package main

import "errors"

func restrictWorker() error {
	return errors.New("native address space limit requires macOS")
}
