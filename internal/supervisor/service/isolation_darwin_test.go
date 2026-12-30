package service

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/script/launch"
)

// Use the same targets for both profiles and an unrestricted control.
// Only a permission failure counts as a denial. Neither worker ships these probes.
func TestRestrictedIsolation(t *testing.T) {
	if os.Getenv("ELSE_SUPERVISED") == "" {
		t.Skip("requires make test-supervised")
	}
	dir, err := os.MkdirTemp("/private/tmp", "gb-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "sentinel"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	socket, err := net.Listen("unix", filepath.Join(dir, "service"))
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	sibling := exec.Command("/bin/sleep", "60")
	if err := sibling.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { sibling.Process.Kill(); sibling.Wait() }()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"control", "renderer", "javascript"} {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		args := []string{"-test.run=^TestIsolationPeer$", "-test.v", "--", mode, dir, tcp.Addr().String(), strconv.Itoa(sibling.Process.Pid)}
		cmd := exec.CommandContext(ctx, exe, args...)
		switch mode {
		case "renderer":
			cmd, err = sandboxCommand(ctx, exe, args...)
		case "javascript":
			cmd, err = launch.Command(ctx, exe, false)
			if err == nil {
				cmd.Args = append(cmd.Args, args...)
			}
		}
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		cmd.Dir = "/"
		cmd.Env = []string{}
		data, err := cmd.CombinedOutput()
		cancel()
		t.Logf("%s probes:\n%s", mode, data)
		if err != nil || !bytes.Contains(data, []byte("--- PASS: TestIsolationPeer")) {
			t.Fatalf("%s probes did not pass: %v", mode, err)
		}
	}
}

func TestIsolationPeer(t *testing.T) {
	args := os.Args
	if len(args) < 6 || args[len(args)-5] != "--" {
		return
	}
	args = args[len(args)-4:]
	mode, dir, addr := args[0], args[1], args[2]
	pid, err := strconv.Atoi(args[3])
	if err != nil || pid <= 1 {
		t.Fatal("invalid sibling")
	}
	check := func(name string, err error) {
		if mode != "control" {
			if !errors.Is(err, os.ErrPermission) {
				t.Errorf("%s: expected permission denial, got %v", name, err)
				return
			}
		} else if err != nil {
			t.Errorf("%s: control failed: %v", name, err)
			return
		}
		t.Logf("%s: %v", name, err)
	}
	path := filepath.Join(dir, "sentinel")
	_, err = os.ReadFile(path)
	check("read private file", err)
	// A sandbox that blocks the system font set silently changes line wraps.
	for _, name := range []string{"SFNS.ttf", "Menlo.ttc", "Times.ttc", "Supplemental/Arial.ttf"} {
		path := filepath.Join("/System/Library/Fonts", name)
		if f, err := os.Open(path); err != nil {
			t.Errorf("open system font %s: %v", name, err)
		} else {
			f.Close()
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err == nil {
		f.Close()
	}
	check("open private file for writing", err)
	for network, target := range map[string]string{"tcp4": addr, "unix": filepath.Join(dir, "service")} {
		conn, err := net.DialTimeout(network, target, time.Second)
		if err == nil {
			conn.Close()
		}
		check("connect to live "+network+" service", err)
	}
	// SIGCONT has no effect on the already running disposable sibling.
	check("signal sibling", syscall.Kill(pid, syscall.SIGCONT))
	// A nil stream makes os/exec open /dev/null before attempting launch.
	// Reuse the peer's descriptors so a file denial cannot pass this probe.
	cmd := exec.Command("/usr/bin/true")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	var launch *os.PathError
	if mode != "control" && (!errors.As(err, &launch) || launch.Op != "fork/exec" || launch.Path != cmd.Path) {
		t.Fatalf("expected launch denial for %s, got %v", cmd.Path, err)
	}
	check("launch other executable", err)
}
