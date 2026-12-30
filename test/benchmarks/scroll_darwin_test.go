package benchmarks

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The same article isolates the cost of each viewport-dependent CSS feature.
func TestNativeScroll(t *testing.T) {
	if os.Getenv("ELSE_RENDER_BENCH") != "1" {
		t.Skip("run make bench-render")
	}
	for _, tc := range renderFixtures {
		t.Run(tc.name, func(t *testing.T) {
			address := tc.serve(t)
			app, engine := os.Getenv("ELSE_BENCH_APP"), os.Getenv("ELSE_BENCH_ENGINE")
			cmd := exec.CommandContext(t.Context(), app, engine, "--bench-scroll", address)
			cmd.Dir = "../.."
			cmd.Env = append(os.Environ(), "PATH=/usr/bin:/bin")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			dir := os.Getenv("ELSE_STICKY_RENDERS")
			captured := map[string]bool{}
			var summary string
			for line := range strings.Lines(string(out)) {
				if strings.HasPrefix(line, "Scroll ") {
					summary = strings.TrimSpace(line)
				}
				if dir == "" || !strings.HasPrefix(line, "Capture ") {
					continue
				}
				fields := strings.Fields(line)
				if len(fields) != 3 || (fields[1] != "816" && fields[1] != "1152") {
					t.Fatal("unexpected capture")
				}
				png, err := base64.StdEncoding.DecodeString(fields[2])
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(dir, "scroll-"+fields[1]+".png"), png, 0600); err != nil {
					t.Fatal(err)
				}
				captured[fields[1]] = true
			}
			if summary == "" || dir != "" && len(captured) != 2 {
				t.Fatalf("missing benchmark result or captures: %s", summary)
			}
			t.Log(summary)
		})
	}
}
