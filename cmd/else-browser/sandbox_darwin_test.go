package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestJavaScriptGuard covers failure paths independently of the positive
// script execution tests. It can also run inside a nested macOS sandbox.
func TestJavaScriptGuard(t *testing.T) {
	cli := os.Getenv("ELSE_TEST_CLI")
	if cli == "" {
		t.Skip("requires the production CLI and JavaScript helper")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	worker := filepath.Join(filepath.Dir(cli), "else-js")
	for _, args := range [][]string{nil, {"--modules"}} {
		cmd := exec.CommandContext(ctx, worker, args...)
		cmd.Env = []string{}
		cmd.Dir = "/"
		output, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(output), "JavaScript worker restrictions: worker file read probe failed") {
			t.Fatalf("direct worker %v must refuse startup before reading stdin: %v %s", args, err, output)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<p>original</p><noscript>fallback</noscript><script>document.querySelector("p").textContent="executed"</script>`)
	}))
	defer server.Close()
	run := func(binary string, args ...string) (string, string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, binary, append(args, server.URL)...)
		var diag strings.Builder
		cmd.Stderr = &diag
		text, err := cmd.Output()
		if err != nil {
			t.Fatal(err, diag.String())
		}
		return string(text), diag.String()
	}
	original, _ := run(cli)
	if !strings.Contains(original, "original") || !strings.Contains(original, "fallback") {
		t.Fatal(original)
	}
	// A CLI without a sibling helper must return the original HTML.
	alone := filepath.Join(t.TempDir(), "else-browser")
	data, err := os.ReadFile(cli)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(alone, data, 0700); err != nil {
		t.Fatal(err)
	}
	if text, diag := run(alone, "-js"); text != original || !strings.Contains(diag, "JavaScript skipped: JavaScript helper:") {
		t.Fatal(text, diag)
	}
	text, diag := run(cli, "-js")
	if strings.Contains(diag, "sandbox_apply: Operation not permitted") {
		if text != original || !strings.Contains(diag, "JavaScript skipped:") {
			t.Fatal(text, diag)
		}
		t.Log("sandbox_apply denied by host: verified static fallback only")
	} else if diag != "" || strings.TrimSpace(text) != "executed" {
		t.Fatal(text, diag)
	}
}
