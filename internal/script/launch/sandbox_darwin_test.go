//go:build !jsfixture

package launch

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCommand(t *testing.T) {
	dir := t.TempDir()
	helper := filepath.Join(dir, "test worker")
	if err := os.WriteFile(helper, nil, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "else-js")
	if err := os.Symlink(helper, link); err != nil {
		t.Fatal(err)
	}
	path, err := filepath.EvalSymlinks(helper)
	if err != nil {
		t.Fatal(err)
	}
	for _, modules := range []bool{false, true} {
		cmd, err := Command(t.Context(), link, modules)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"/usr/bin/sandbox-exec", "-D", "HELPER=" + path, "-p", profile, path}
		if modules {
			want = append(want, "--modules")
		}
		if cmd.Path != want[0] || !slices.Equal(cmd.Args, want) || cmd.Env == nil || len(cmd.Env) != 0 || cmd.Dir != "/" || len(cmd.ExtraFiles) != 0 {
			t.Fatalf("unexpected worker launch: %+v", cmd)
		}
	}
	if cmd, err := Command(t.Context(), filepath.Join(dir, "missing"), false); err == nil || cmd != nil {
		t.Fatal("missing helper must fail before launch")
	}
}
