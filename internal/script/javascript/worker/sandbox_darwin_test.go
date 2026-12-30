//go:build seatbelt && !jsfixture

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/raster"
	"github.com/elsebrowser/else/internal/script/launch"
)

// Probe real OS access in a Go child, independently of Ekuma's JS API.
func TestProbe(t *testing.T) {
	if len(os.Args) != 6 || os.Args[2] != "--" {
		return
	}
	path, addr := os.Args[3], os.Args[4]
	check := func(name string, err error) {
		fmt.Println(name, err)
		if os.Args[5] == "control" {
			if err != nil {
				t.Fatal(err)
			}
		} else if !errors.Is(err, os.ErrPermission) {
			t.Fatalf("%s: expected permission error, got %v", name, err)
		}
	}
	_, err := os.ReadFile(path)
	check("read", err)
	err = os.WriteFile(path, []byte("control"), 0600)
	check("write", err)
	c, err := net.DialTimeout("tcp4", addr, time.Second)
	if c != nil {
		c.Close()
	}
	check("connect", err)
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if l != nil {
		l.Close()
	}
	check("listen", err)
}

func TestSandbox(t *testing.T) {
	path := filepath.Join(t.TempDir(), "canary")
	if err := os.WriteFile(path, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"control", "restricted"} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		args := []string{"-test.run=^TestProbe$", "--", path, l.Addr().String(), mode}
		cmd := exec.CommandContext(ctx, exe, args...)
		if mode == "restricted" {
			cmd, err = launch.Command(ctx, exe, false)
			if err != nil {
				t.Fatal(err)
			}
			cmd.Args = append(cmd.Args, args...)
		}
		cmd.Env = []string{}
		cmd.Dir = "/"
		out, err := cmd.CombinedOutput()
		t.Logf("%s: %s", mode, out)
		if err != nil || !bytes.Contains(out, []byte("listen ")) {
			t.Fatalf("probe failed: %v", err)
		}
	}
}

func TestSandboxWorker(t *testing.T) {
	path := os.Getenv("ELSE_SANDBOX_WORKER")
	if path == "" {
		t.Fatal("missing ELSE_SANDBOX_WORKER")
	}
	for _, modules := range []bool{false, true} {
		cmd, err := launch.Command(t.Context(), path, modules)
		if err != nil {
			t.Fatal(err)
		}
		if cmd.Path != "/usr/bin/sandbox-exec" {
			t.Fatal("expected the restricted launcher")
		}
		checkLimits(t, cmd.Path, cmd.Args[1:]...)
	}
}

func TestSandboxRendering(t *testing.T) {
	render := func(command string, args ...string) *image.RGBA {
		t.Helper()
		page, err := html.Parse([]byte(fixture))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		if err := external(ctx, page.DOM, source, command, args...); err != nil {
			t.Fatal(err)
		}
		list, err := layout.Page(&page, 560)
		if err != nil {
			t.Fatal(err)
		}
		canvas, err := raster.Paint(list, list.Bounds, 1)
		if err != nil {
			t.Fatal(err)
		}
		return canvas.Image
	}
	cmd, err := launch.Command(t.Context(), os.Getenv("ELSE_SANDBOX_WORKER"), false)
	if err != nil {
		t.Fatal(err)
	}
	want := render(fixtureWorker(t))
	got := render(cmd.Path, cmd.Args[1:]...)
	if got.Rect != want.Rect || !bytes.Equal(got.Pix, want.Pix) {
		t.Fatal("sandbox changed the rendered document")
	}
}
