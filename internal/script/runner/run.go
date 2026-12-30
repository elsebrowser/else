package runner

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"

	"github.com/elsebrowser/else/internal/script/protocol"
	"github.com/elsebrowser/else/internal/script/wire"

	"golang.org/x/net/html"
)

type reply struct{ buf bytes.Buffer }

func (r *reply) Write(p []byte) (int, error) {
	if r.buf.Len()+len(p) > 1<<20 {
		return 0, errors.New("worker reply exceeds 1 MiB")
	}
	return r.buf.Write(p)
}

// Run applies the worker snapshot only after validating the complete reply.
func Run(ctx context.Context, root *html.Node, scripts []string, cmd *exec.Cmd) error {
	return execute(ctx, root, protocol.Inline(scripts), cmd, protocol.Window{}, nil, nil)
}

// Execute runs named scripts in a worker for a caller that loads the page's
// resources itself, and applies the worker's document to root.
func Execute(ctx context.Context, root *html.Node, scripts []protocol.Script, cmd *exec.Cmd, window protocol.Window, report func(error), fetch protocol.Fetch) error {
	return execute(ctx, root, scripts, cmd, window, report, fetch)
}

func execute(ctx context.Context, root *html.Node, scripts []protocol.Script, cmd *exec.Cmd, window protocol.Window, report func(error), fetch protocol.Fetch) error {
	req := protocol.Request{Window: window, Scripts: scripts, Tree: protocol.Snapshot(root)}
	input, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer output.Close()
	var diagnostic reply
	cmd.Stderr = &diagnostic
	if err := cmd.Start(); err != nil {
		return err
	}
	tree, wireErr := wire.Exchange(input, output, req, fetch)
	input.Close()
	if wireErr != nil {
		cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if wireErr != nil && errors.Is(wireErr, bufio.ErrTooLong) {
		return fmt.Errorf("worker snapshot exceeds %d MiB", protocol.MaxReply>>20)
	}
	if waitErr != nil {
		// A worker can die before writing either a reply or a diagnostic.
		// Keep the process status as well as the protocol failure.
		if diagnostic.buf.Len() > 0 {
			waitErr = fmt.Errorf("worker: %w: %.250s", waitErr, diagnostic.buf.String())
		}
		if wireErr != nil {
			return fmt.Errorf("%w: %w", wireErr, waitErr)
		}
		return waitErr
	}
	if wireErr != nil {
		return wireErr
	}
	if err := tree.Apply(root); err != nil {
		return err
	}
	if report != nil && diagnostic.buf.Len() > 0 {
		report(fmt.Errorf("JavaScript warning: %.600s", diagnostic.buf.String()))
	}
	return nil
}

// Worker keeps one process that runs the scripts of many documents, one
// after another and each in a VM of its own. Only test runners use it, as
// starting a process and compiling the engine's own scripts costs more than
// most test pages do. A page in the browser has a worker to itself.
type Worker struct {
	cmd        *exec.Cmd
	input      io.WriteCloser
	output     *bufio.Reader
	diagnostic *reply
}

// Execute is Execute for a worker from start, which is called when there
// is none running. A worker that fails or runs out of time is ended.
func (w *Worker) Execute(ctx context.Context, start func() (*exec.Cmd, error), root *html.Node, scripts []protocol.Script, window protocol.Window, report func(error), fetch protocol.Fetch) error {
	if w.cmd == nil {
		cmd, err := start()
		if err != nil {
			return err
		}
		input, err := cmd.StdinPipe()
		if err != nil {
			return err
		}
		output, err := cmd.StdoutPipe()
		if err != nil {
			input.Close()
			return err
		}
		diagnostic := &reply{}
		cmd.Stderr = diagnostic
		if err := cmd.Start(); err != nil {
			input.Close()
			return err
		}
		*w = Worker{cmd, input, bufio.NewReader(output), diagnostic}
	}
	// Scripts cannot be stopped, so a document out of time ends the worker.
	stop := context.AfterFunc(ctx, func() { w.cmd.Process.Kill() })
	defer stop()
	req := protocol.Request{Window: window, Scripts: scripts, Tree: protocol.Snapshot(root)}
	tree, err := w.exchange(req, report, fetch)
	if err == nil {
		err = tree.Apply(root)
	}
	if err == nil {
		return nil
	}
	diagnostic := w.diagnostic
	waitErr := w.Close()
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if errors.Is(err, bufio.ErrTooLong) {
		return fmt.Errorf("worker snapshot exceeds %d MiB", protocol.MaxReply>>20)
	}
	if waitErr != nil {
		return fmt.Errorf("%w: worker: %w: %.250s", err, waitErr, diagnostic.buf.String())
	}
	return err
}

func (w *Worker) exchange(req protocol.Request, report func(error), fetch protocol.Fetch) (protocol.Tree, error) {
	if err := wire.WriteRequest(w.input, req); err != nil {
		return nil, err
	}
	c := wire.New(w.input, w.output, req.Window.FetchLimit, req.Window.ImportLimit)
	c.Note = func(n protocol.Note) {
		if report != nil {
			report(errors.New("JavaScript warning: " + n.Text))
		}
	}
	raw, err := c.Reply(fetch)
	if err != nil {
		return nil, err
	}
	return protocol.ExpandReply(raw, req.Tree)
}

// Close ends the worker, if one is running.
func (w *Worker) Close() error {
	if w.cmd == nil {
		return nil
	}
	// An idle worker ends when its input does. One still in a script doesn't.
	w.input.Close()
	kill := time.AfterFunc(time.Second, func() { w.cmd.Process.Kill() })
	err := w.cmd.Wait()
	kill.Stop()
	*w = Worker{}
	return err
}
