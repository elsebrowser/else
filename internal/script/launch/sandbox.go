// Package launch starts the optional JavaScript worker for a single document.
package launch

import (
	"context"
	_ "embed"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
)

//go:embed worker.sb
var profile string

// Command never retries a failed sandbox launch with a direct child.
// Resolve symlinks once so the policy and exec refer to the same file.
func Command(ctx context.Context, helper string, modules bool) (*exec.Cmd, error) {
	return command(ctx, helper, modules)
}

// Documents starts a worker that runs the scripts of many documents, one
// after another. Only test runners use it.
func Documents(helper string, modules bool) (*exec.Cmd, error) {
	return command(context.Background(), helper, modules, "--documents")
}

func command(ctx context.Context, helper string, modules bool, mode ...string) (*exec.Cmd, error) {
	path, err := filepath.Abs(helper)
	if err != nil {
		return nil, err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return nil, fmt.Errorf("JavaScript helper: %w", err)
	}
	var cmd *exec.Cmd
	if fixture {
		cmd = exec.CommandContext(ctx, path)
	} else {
		if runtime.GOOS != "darwin" {
			return nil, fmt.Errorf("JavaScript sandbox unavailable on %s", runtime.GOOS)
		}
		cmd = exec.CommandContext(ctx, "/usr/bin/sandbox-exec", "-D", "HELPER="+path, "-p", profile, path)
	}
	cmd.Args = append(cmd.Args, mode...)
	if modules {
		cmd.Args = append(cmd.Args, "--modules")
	}
	cmd.Dir = "/"
	cmd.Env = []string{}
	return cmd, nil
}
