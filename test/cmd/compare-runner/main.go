//go:build darwin || linux

// Command compare-runner accepts only offline replay signals from the checkout.
// The signed app and comparison tool are built together before the session.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

const queue = "testdata/reports/runner"
const imports = "testdata/recordings/har"

var jobs = []string{"har", "suite"}

func arguments(job string) ([]string, error) {
	source := "latest"
	switch job {
	case "har":
		// Only use saved captures. Never launch Chrome or revisit the site.
		runs, err := filepath.Glob(imports + "/????????-??????-*/results.json")
		if err != nil || len(runs) == 0 {
			return nil, fmt.Errorf("no saved HAR comparisons in %s", imports)
		}
		source = filepath.Dir(runs[len(runs)-1])
	case "suite":
	default:
		return nil, fmt.Errorf("unknown replay job")
	}
	return []string{"-require-media", "-out", queue + "/" + job, "-replay", source}, nil
}

func serve(ctx context.Context, execute func(string, io.Writer) error) error {
	if err := os.MkdirAll(queue, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(queue)
	if err != nil {
		return err
	}
	defer root.Close()
	lock, err := root.OpenFile("lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("cannot lock comparison queue (another runner active?): %w", err)
	}
	// Discard requests left over from a previous session.
	for _, job := range jobs {
		if err = root.Remove(job + ".request"); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	fmt.Println("Offline comparison runner active. Press Ctrl-C to stop.")
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	first := true
	for {
		for _, job := range jobs {
			if ctx.Err() != nil {
				return nil
			}
			if !first || job != "har" {
				// A fixed filename is the entire protocol. Never read request contents.
				err = root.Remove(job + ".request")
				if os.IsNotExist(err) {
					continue
				}
				if err != nil {
					return err
				}
			}
			if err = status(root, job, "running"); err != nil {
				return err
			}
			log, err := newFile(root, job+".log")
			if err != nil {
				return err
			}
			output := io.MultiWriter(os.Stdout, log)
			state := "complete"
			if err = execute(job, output); err != nil {
				fmt.Fprintln(output, err)
				state = "failed"
			}
			log.Close()
			if ctx.Err() != nil {
				state = "stopped"
			}
			if err = status(root, job, state); err != nil {
				return err
			}
		}
		first = false
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func status(root *os.Root, job, state string) error {
	msg := fmt.Sprintf("%s %s %s\n", time.Now().UTC().Format(time.RFC3339Nano), job, state)
	fmt.Print(msg)
	f, err := newFile(root, job+".status")
	if err != nil {
		return err
	}
	_, err = f.WriteString(msg)
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

func newFile(root *os.Root, name string) (*os.File, error) {
	if err := root.Remove(name); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
}

func run() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	tool := filepath.Join(filepath.Dir(exe), "sitecompare-tool")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serve(ctx, func(job string, output io.Writer) error {
		args, err := arguments(job)
		if err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, tool, args...)
		cmd.Stdout, cmd.Stderr = output, output
		return cmd.Run()
	})
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
