// Command else-supervisor accepts the Swift engine protocol on stdio.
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
	if worker.Connect() != nil {
		os.Exit(1)
	}
	defer media.Install()()
	signal.Ignore(os.Interrupt)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	// Wake an idle reader as well as cancelling an active navigation.
	context.AfterFunc(ctx, func() { os.Stdin.Close(); os.Stdout.Close() })
	if err := service.Serve(ctx, os.Stdin, os.Stdout, nil); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
