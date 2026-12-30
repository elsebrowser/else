package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func nativeFixture(t *testing.T, flag, address string) []byte {
	t.Helper()
	signed := os.Getenv("ELSE_SUPERVISED")
	if signed == "" {
		t.Fatal("requires make test-supervised")
	}
	app := filepath.Join(filepath.Dir(signed), "Smoke.app/Contents/MacOS/Else")
	cmd := exec.CommandContext(t.Context(), app, "--supervised", flag, address)
	cmd.Dir = "../.."
	cmd.Env = append(os.Environ(), "PATH=/usr/bin:/bin")
	out, err := cmd.CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("PASS supervised XPC "+flag)) {
		t.Fatalf("%s %s: %v: %s", app, flag, err, out)
	}
	t.Logf("%s passed using %s", flag, app)
	return out
}
