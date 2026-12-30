package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Exercise cancellation and EOF in a real child so the parent never registers
// signal handlers or shares a browser session with the helper.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("ELSE_ENGINE_TEST") == "child" {
		if err := serveFixture(os.Stdin, os.Stdout); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHelperProcess$")
	child.Env = append(os.Environ(), "ELSE_ENGINE_TEST=child")
	in, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = child.Start(); err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	send := json.NewEncoder(in)
	r := request{Type: "load", URL: srv.URL, Width: 480, Scale: 1}
	if err = send.Encode(r); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err = child.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(out)
	read := func() event {
		t.Helper()
		line, err := reader.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var f event
		if err = json.Unmarshal(line, &f); err != nil {
			t.Fatal(err)
		}
		return f
	}
	if f := read(); f.Type != "error" || f.Text == "" {
		t.Fatal("expected cancellation")
	}
	r.Generation++
	r.URL = "about:welcome"
	if err = send.Encode(r); err != nil {
		t.Fatal(err)
	}
	if err = in.Close(); err != nil {
		t.Fatal(err)
	}
	f := read()
	if f.Type != "rgba" || f.Back {
		t.Fatal("helper did not recover cleanly")
	}
	if _, err = io.CopyN(io.Discard, reader, int64(f.Bytes)); err != nil {
		t.Fatal(err)
	}
	if err = child.Wait(); err != nil {
		t.Fatal(err)
	}
}
