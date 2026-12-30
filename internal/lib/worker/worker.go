// Package worker is the supervisor's channel to the fixed macOS worker launcher.
package worker

import (
	"errors"
	"io"
	"sync"
)

type Kind byte

const (
	Renderer          Kind = 1
	Images            Kind = 2
	Movie             Kind = 3
	JavaScript        Kind = 4
	JavaScriptModules Kind = 5
)

// Open is installed once at startup in the sandboxed supervisor only.
var Open func(Kind) (*Pipes, error)

type Pipes struct {
	In          io.WriteCloser
	Out         io.ReadCloser
	Diagnostics io.ReadCloser // Renderer only. The supervisor drains it through EOF.
	lease       io.Closer
	once        sync.Once
}

// NewPipes ties the private streams to the lifetime of one worker.
func NewPipes(in io.WriteCloser, out io.ReadCloser, lease io.Closer) *Pipes {
	return &Pipes{In: in, Out: out, lease: lease}
}

func (p *Pipes) Close() {
	p.once.Do(func() {
		p.lease.Close()
		p.In.Close()
		p.Out.Close()
	})
}

var errChannel = errors.New("worker launch channel unavailable")
