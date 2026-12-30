package worker

import (
	"io"
	"net"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func TestWorkerChannel(t *testing.T) {
	// Exercise the same descriptor mapping as EngineService in a subprocess.
	if os.Getenv("ELSE_CHANNEL_PEER") == "1" {
		if Connect() != nil {
			os.Exit(2)
		}
		for _, kind := range []Kind{Renderer, Images, Movie, JavaScript, JavaScriptModules} {
			p, err := Open(kind)
			if err != nil {
				os.Exit(3)
			}
			if (p.Diagnostics != nil) != (kind == Renderer) {
				os.Exit(7)
			}
			if kind == Renderer {
				data, err := io.ReadAll(p.Diagnostics)
				p.Diagnostics.Close()
				if err != nil || string(data) != "renderer stderr" {
					os.Exit(8)
				}
			}
			if _, err = p.In.Write([]byte{byte(kind)}); err != nil {
				os.Exit(4)
			}
			p.In.Close()
			data, err := io.ReadAll(p.Out)
			if err != nil || string(data) != "ok" {
				os.Exit(5)
			}
			p.Close()
		}
		if _, err := Open(Images); err == nil {
			os.Exit(6)
		}
		return
	}
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	f := os.NewFile(uintptr(pair[0]), "launcher")
	c, err := net.FileConn(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	client := os.NewFile(uintptr(pair[1]), "channel")
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestWorkerChannel$")
	cmd.Env = append(os.Environ(), "ELSE_CHANNEL_PEER=1")
	cmd.Stderr = client
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	client.Close()
	defer cmd.Process.Kill()
	for i, want := range []Kind{Renderer, Images, Movie, JavaScript, JavaScriptModules, Images} {
		var b [1]byte
		if _, err = io.ReadFull(c, b[:]); err != nil || Kind(b[0]) != want {
			t.Fatalf("request %v: %v", b, err)
		}
		if i == 5 {
			c.Write([]byte{1})
			break
		}
		read, write, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		reply, response, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		done, lease, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		fds := []int{int(write.Fd()), int(reply.Fd()), int(lease.Fd())}
		if want == Renderer {
			diagnostics, stderr, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer diagnostics.Close()
			if _, err = stderr.WriteString("renderer stderr"); err != nil {
				t.Fatal(err)
			}
			stderr.Close()
			fds = append(fds, int(diagnostics.Fd()))
		}
		rights := syscall.UnixRights(fds...)
		_, _, err = c.(*net.UnixConn).WriteMsgUnix([]byte{1}, rights, nil)
		write.Close()
		reply.Close()
		lease.Close()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(read)
		read.Close()
		if err != nil || string(data) != string(b[:]) {
			t.Fatalf("worker input %q: %v", data, err)
		}
		if _, err = response.WriteString("ok"); err != nil {
			t.Fatal(err)
		}
		response.Close()
		if n, err := done.Read(b[:]); n != 0 || err != io.EOF {
			t.Fatalf("lease: %d %v", n, err)
		}
		done.Close()
	}
	if err = cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}

// A renderer must receive stderr, and no other worker may receive that right.
func TestDiagnosticDescriptorIsolation(t *testing.T) {
	for _, tc := range []struct {
		kind  Kind
		count int
	}{{Renderer, 3}, {JavaScript, 4}, {Images, 4}} {
		pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer syscall.Close(pair[0])
		f := os.NewFile(uintptr(pair[1]), "worker")
		c, err := net.FileConn(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		fds := []int{int(os.Stdin.Fd()), int(os.Stdout.Fd()), int(os.Stderr.Fd()), int(os.Stderr.Fd())}
		rights := syscall.UnixRights(fds[:tc.count]...)
		if err := syscall.Sendmsg(pair[0], []byte{1}, rights, nil, 0); err != nil {
			t.Fatal(err)
		}
		if _, err := launch(c.(*net.UnixConn), tc.kind); err != errChannel {
			t.Fatalf("kind %d received %d descriptors: %v", tc.kind, tc.count, err)
		}
	}
}
