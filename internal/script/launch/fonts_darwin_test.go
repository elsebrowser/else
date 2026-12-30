//go:build !jsfixture

package launch

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const fontRule = "(allow file-read-data file-read-metadata"

// The worker may read the fonts of the renderer and do nothing else to them.
func TestFontsAreOnlyRead(t *testing.T) {
	renderer, err := os.ReadFile("../../supervisor/service/renderer.sb")
	if err != nil {
		t.Fatal(err)
	}
	_, theirs, _ := strings.Cut(string(renderer), fontRule)
	_, ours, ok := strings.Cut(profile, fontRule)
	if !ok || strings.TrimSpace(ours) != strings.TrimSpace(theirs) {
		t.Error("the worker and the renderer do not have the same fonts")
	}
	for _, line := range strings.Split(profile, "\n") {
		if strings.Contains(line, "write") || strings.Contains(line, "subpath") || strings.Contains(line, "regex") || strings.Contains(line, "allow default") {
			t.Errorf("the profile allows too much: %s", line)
		}
	}
}

// A file that anyone may change stands in for a font, as macOS protects its own
// whatever the profile says.
func TestSandboxedFonts(t *testing.T) {
	if os.Getenv("ELSE_SUPERVISED") == "" {
		t.Skip("requires make test-supervised")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	stand := filepath.Join(dir, "stand-in.ttf")
	if err := os.WriteFile(stand, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"-test.run=^TestFontPeer$", "-test.v", "--", "font-peer"}
	control := exec.Command(exe, append(args, "control", stand)...)
	restricted, err := command(t.Context(), exe, false, append(args, "restricted", stand)...)
	if err != nil {
		t.Fatal(err)
	}
	for i, arg := range restricted.Args {
		if arg == profile {
			restricted.Args[i] = strings.Replace(profile, "/System/Library/Fonts/Courier.ttc", stand, 1)
		}
	}
	for _, cmd := range []*exec.Cmd{control, restricted} {
		out, err := cmd.CombinedOutput()
		t.Logf("%s", out)
		if err != nil || !bytes.Contains(out, []byte("--- PASS: TestFontPeer")) {
			t.Fatalf("the probes did not pass: %v", err)
		}
	}
}

func TestFontPeer(t *testing.T) {
	args := os.Args
	if len(args) < 4 || args[len(args)-3] != "font-peer" {
		return
	}
	restricted, stand := args[len(args)-2] == "restricted", args[len(args)-1]
	for _, path := range []string{stand, "/System/Library/Fonts/Helvetica.ttc", "/System/Library/Fonts/AppleSDGothicNeo.ttc"} {
		if _, err := os.ReadFile(path); err != nil {
			t.Error(err)
		}
	}
	check := func(name string, err error) {
		if restricted != errors.Is(err, os.ErrPermission) || !restricted && err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, mode := range map[string]int{"write": os.O_WRONLY, "append": os.O_WRONLY | os.O_APPEND, "read and write": os.O_RDWR} {
		f, err := os.OpenFile(stand, mode, 0)
		if err == nil {
			f.Close()
		}
		check(name, err)
	}
	_, err := os.ReadDir(filepath.Dir(stand))
	check("list the folder", err)
	check("change the mode", os.Chmod(stand, 0600))
	check("rename", os.Rename(stand, stand+"2"))
	if !restricted {
		check("rename back", os.Rename(stand+"2", stand))
	}
}
