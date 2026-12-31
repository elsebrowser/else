package main

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"os"

	"github.com/elsebrowser/else/internal/lib/worker"
	"github.com/elsebrowser/else/internal/supervisor/service"
)

func unixSocket(file *os.File) *net.UnixConn {
	defer file.Close()
	c, err := net.FileConn(file)
	if err != nil {
		return nil
	}
	s, ok := c.(*net.UnixConn)
	if !ok {
		c.Close()
	}
	return s
}

// Each version-1 record contains command, event, worker and control endpoints.
// Only opens use this socket. A slow tab cannot block control of another.
func serveTabs(ctx context.Context, input *os.File) {
	host := unixSocket(input)
	if host == nil {
		return
	}
	defer host.Close()
	defer context.AfterFunc(ctx, func() { host.Close() })()
	var app service.Application
	defer app.Close()
	for {
		files, err := worker.ReceiveFiles(host, 4)
		if err != nil {
			return
		}
		if _, err := host.Write([]byte{1}); err != nil {
			for _, f := range files {
				f.Close()
			}
			return
		}
		workers := unixSocket(files[2])
		if workers == nil {
			files[0].Close()
			files[1].Close()
			files[3].Close()
			continue
		}
		tab := app.Open(ctx, files[0], files[1], worker.NewLauncher(workers), workers)
		go controlTab(&app, tab, files[3])
	}
}

func controlTab(app *service.Application, tab *service.Tab, control io.ReadCloser) {
	defer tab.Close()
	go func() { <-tab.Done(); control.Close() }()
	for {
		var through int64
		if err := binary.Read(control, binary.BigEndian, &through); err != nil {
			return
		}
		// Positive values cancel through an operation ID. Pressure must
		// reach the pool even if the tab's command pipe is blocked.
		if through == -1 {
			app.Trim()
			continue
		}
		tab.Interrupt(through)
	}
}
