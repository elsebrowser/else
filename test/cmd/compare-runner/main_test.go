//go:build darwin || linux

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func put(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("ignored"), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestOfflineOnly(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := arguments("har"); err == nil {
		t.Fatal("missing capture accepted")
	}
	for _, bad := range []string{"live", "-app", "../suite", "https://example.com"} {
		if _, err := arguments(bad); err == nil {
			t.Fatal(bad)
		}
	}
	latest := imports + "/20261224-163926-1234"
	put(t, latest+"/results.json")
	put(t, imports+"/20261224-153926-1234/results.json")
	for job, source := range map[string]string{"har": latest, "suite": "latest"} {
		args, err := arguments(job)
		if err != nil || !slices.Equal(args, []string{"-require-media", "-out", queue + "/" + job, "-replay", source}) {
			t.Fatal(args, err)
		}
	}
}

func TestSession(t *testing.T) {
	t.Chdir(t.TempDir())
	synctest.Test(t, testSession)
}

func testSession(t *testing.T) {
	put(t, queue+"/suite.request")
	put(t, queue+"/custom.request")
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	var ran []string
	err := serve(ctx, func(job string, _ io.Writer) error {
		ran = append(ran, job)
		switch len(ran) {
		case 1:
			if err := serve(ctx, func(string, io.Writer) error { t.Fatal("duplicate runner"); return nil }); err == nil {
				t.Fatal("second runner accepted")
			}
			if _, err := os.Stat(queue + "/suite.request"); !os.IsNotExist(err) {
				t.Fatal("stale request")
			}
			put(t, queue+"/suite.request")
			return errors.New("probe failed")
		case 2:
			if b, err := os.ReadFile(queue + "/har.log"); err != nil || string(b) != "probe failed\n" {
				t.Fatal(string(b), err)
			}
			put(t, queue+"/har.request")
		case 3:
			stop()
		}
		return nil
	})
	if err != nil || !slices.Equal(ran, []string{"har", "suite", "har"}) {
		t.Fatal(ran, err)
	}
	for job, state := range map[string]string{"har": "stopped", "suite": "complete"} {
		b, err := os.ReadFile(queue + "/" + job + ".status")
		if err != nil || !strings.HasSuffix(string(b), job+" "+state+"\n") {
			t.Fatal(string(b), err)
		}
	}
	if _, err := os.Stat(queue + "/custom.request"); err != nil {
		t.Fatal(err)
	}
}
