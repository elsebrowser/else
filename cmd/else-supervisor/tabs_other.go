//go:build !darwin

package main

import (
	"context"
	"os"
)

func serveTabs(context.Context, *os.File) { os.Exit(1) }
