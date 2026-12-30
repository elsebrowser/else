package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/script/runner"
	dom "golang.org/x/net/html"
)

const fixture = `<!doctype html><h1 id="status">Scripting disabled</h1>`
const source = `document.getElementById("status").textContent = "Ready"`

func fixtureWorker(t *testing.T) string {
	t.Helper()
	path := os.Getenv("ELSE_JS_FIXTURE")
	if path == "" {
		t.Skip("run make -C internal/script/javascript test-native")
	}
	return path
}

func external(ctx context.Context, root *dom.Node, src string, command string, args ...string) error {
	cmd := exec.CommandContext(ctx, command, args...)
	cmd.Dir = "/"
	cmd.Env = []string{}
	return runner.Run(ctx, root, []string{src}, cmd)
}

// Exercise the hard cap with 32 MiB beyond the worker budget.
const overLimitMiB = 512 + 32

func TestNativeLimits(t *testing.T) {
	path := fixtureWorker(t)
	t.Run("classic", func(t *testing.T) { checkLimits(t, path) })
	t.Run("modules", func(t *testing.T) { checkLimits(t, path, "--modules") })
}

func checkLimits(t *testing.T, command string, args ...string) {
	p, err := html.Parse([]byte(fixture))
	if err != nil {
		t.Fatal(err)
	}
	runWorker := func(src string, limit time.Duration) error {
		ctx, cancel := context.WithTimeout(t.Context(), limit)
		defer cancel()
		return external(ctx, p.DOM, src, command, args...)
	}
	start := time.Now()
	if err := runWorker(source+";while(true){}", 300*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	t.Log("timeout after", time.Since(start))
	err = runWorker(fmt.Sprintf(source+";let a=[];for(let i=0;i<%d;i++)a.push(new Uint8Array(1048576))", overLimitMiB), 5*time.Second)
	if err == nil || !strings.Contains(err.Error(), "out of memory") {
		t.Fatalf("expected memory failure, got %v", err)
	}
	t.Logf("%.130s", err)
	for n := range p.DOM.Descendants() {
		if n.Data == "h1" && n.FirstChild.Data != "Scripting disabled" {
			t.Fatal("partial mutation")
		}
	}
	if err := runWorker("let a = new Uint8Array(8*1024*1024); a.fill(1);"+source, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	for n := range p.DOM.Descendants() {
		if n.Data == "h1" && n.FirstChild.Data == "Ready" {
			return
		}
	}
	t.Fatal("fresh worker failed to update heading")
}

func TestNativeCapabilities(t *testing.T) {
	page, err := html.Parse([]byte(fixture))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	const script = `
 for (const key of ["process","require","fetch","WebSocket","XMLHttpRequest","Deno","Bun","readFile","writeFile","installTraversal","domCall","mediaMatches","schedule","queueFetch"]) {
   if (key in globalThis) throw Error(key)
 }
 const expected = ["location","timeline"];
 const actual = Object.keys(document).sort();
 if (actual.join(",") !== expected.join(",")) throw Error("unexpected document API " + actual)
 ` + source
	if err := external(ctx, page.DOM, script, fixtureWorker(t)); err != nil {
		t.Fatal(err)
	}
	for n := range page.DOM.Descendants() {
		if n.Data == "h1" && n.FirstChild.Data == "Ready" {
			return
		}
	}
	t.Fatal("missing mutation")
}
