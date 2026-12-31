// Command else-supervisor hosts independent browser tabs or a standalone stdio session.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/elsebrowser/else/internal/lib/worker"
	"github.com/elsebrowser/else/internal/render/media"
	"github.com/elsebrowser/else/internal/supervisor/service"
)

func main() {
	signal.Ignore(os.Interrupt)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	if len(os.Args) == 2 && os.Args[1] == "--tabs" {
		serveTabs(ctx, os.Stdin)
		return
	}
	if worker.Connect() != nil {
		os.Exit(1)
	}
	defer media.Install()()
	// Wake an idle reader as well as cancelling an active navigation.
	context.AfterFunc(ctx, func() { os.Stdin.Close(); os.Stdout.Close() })
	if err := service.Serve(ctx, os.Stdin, os.Stdout, nil); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
