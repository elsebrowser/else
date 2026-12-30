//go:build !darwin

package worker

func Connect() error { return errChannel }
