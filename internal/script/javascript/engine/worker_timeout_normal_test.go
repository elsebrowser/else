//go:build !race

package engine

import "time"

const workerPageTimeout = 5 * time.Second
