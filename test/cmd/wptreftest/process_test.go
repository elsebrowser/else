package main

import (
	"io/fs"
	"os"
	"os/exec"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"
)

type stalledFS struct{ fs.FS }

func (s stalledFS) Open(name string) (fs.File, error) {
	if name == "stuck.html" {
		time.Sleep(time.Minute)
	}
	return s.FS.Open(name)
}

func TestTimeoutWorker(t *testing.T) {
	if os.Getenv("WPT_TEST_CHILD") == "1" {
		page := &fstest.MapFile{Data: []byte("<link rel=match href='about:blank'>")}
		root := fstest.MapFS{"ok.html": page, "stuck.html": page}
		r := runner{root: stalledFS{root}, timeout: 200 * time.Millisecond}
		if os.Getenv("WPT_TEST_PATIENT") == "1" {
			r.timeout = time.Hour
		}
		// Advance the watchdog and the stalled read on the same virtual clock.
		synctest.Test(t, func(t *testing.T) {
			if err := r.serve(); err != nil {
				t.Fatal(err)
			}
		})
		os.Exit(0)
	}
	var commands []*exec.Cmd
	command := func() *exec.Cmd {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestTimeoutWorker$")
		cmd.Env = append(os.Environ(), "WPT_TEST_CHILD=1")
		commands = append(commands, cmd)
		return cmd
	}
	names := []string{"ok.html", "stuck.html", "stuck.html", "ok.html"}
	results := make([]*result, len(names))
	runSome(command, names, []int{0, 1, 2, 3}, results, 1)
	if results[0].Outcome != pass || results[3].Outcome != pass {
		t.Fatal(results)
	}
	for _, res := range results[1:3] {
		if !res.timedOut() {
			t.Fatal(res)
		}
	}
	if len(commands) != 3 {
		t.Fatalf("started %d processes, want 3", len(commands))
	}
	for i, cmd := range commands {
		if cmd.ProcessState == nil || (i < 2 && cmd.ProcessState.ExitCode() != timeoutExit) || (i == 2 && !cmd.ProcessState.Success()) {
			t.Fatalf("process %d: %v", i, cmd.ProcessState)
		}
	}

	// Those that ran out of time pass when they are given longer.
	patient := func() *exec.Cmd {
		cmd := command()
		cmd.Env = append(cmd.Env, "WPT_TEST_PATIENT=1")
		return cmd
	}
	again := runAll(command, patient, names, 1)
	if len(again) != len(names) {
		t.Fatal(again)
	}
	for _, res := range again {
		if res.Outcome != pass {
			t.Error(res)
		}
	}
}
