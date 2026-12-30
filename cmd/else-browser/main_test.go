package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/render/text"
)

// Run the real CLI in a child process so tests can check os.Exit and both streams.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "--else-browser" {
		os.Args = os.Args[1:]
		main()
		return
	}
	os.Exit(m.Run())
}

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], append([]string{"--else-browser"}, args...)...)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			t.Fatal(err)
		}
	}
	return cmd.ProcessState.ExitCode(), stdout.String(), stderr.String()
}

func TestUsage(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want int
	}{
		{nil, 2},
		{[]string{"-help"}, 0},
		{[]string{"-unknown"}, 2},
		{[]string{"one", "two"}, 2},
	} {
		got, _, output := runCLI(t, tc.args...)
		if got != tc.want || !strings.Contains(output, "Usage: else-browser") {
			t.Errorf("else-browser %q returned %d, want %d with usage, output %q", tc.args, got, tc.want, output)
		}
	}
}

func TestPageOutput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/forbidden":
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, "<p>Verify your browser</p>")
		case "/html":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<head><title>café \xff\xfe!</title></head><body>Hello <b>world</b>!</body>")
		case "/plain":
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, "<b>literal</b>\r\n  a\tb\x1b\xff\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	for _, tc := range []struct {
		path     string
		code     int
		out, err string
	}{
		{"/html", 0, "café �!\n\nHello world!\n", ""},
		{"/plain", 0, "<b>literal</b>\n  a    b�\n", ""},
		{"/forbidden", 0, "Verify your browser\n", ""},
		{"/missing", 1, "", "HTTP 404 Not Found\n"},
	} {
		code, stdout, stderr := runCLI(t, server.URL+tc.path)
		if code != tc.code || stdout != tc.out || stderr != tc.err {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", tc.path, code, stdout, stderr)
		}
	}
}

func TestVerbose(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/page?token=secret", http.StatusFound)
			return
		}
		io.WriteString(w, "Hello")
	}))
	defer server.Close()
	for _, flag := range []string{"-v", "--verbose"} {
		code, stdout, stderr := runCLI(t, flag, server.URL)
		if code != 0 || stdout != "Hello\n" || strings.Contains(stderr, "secret") {
			t.Fatalf("%s: exit %d, stdout %q, stderr %q", flag, code, stdout, stderr)
		}
		for _, want := range []string{"HTTP/1.1 302 Found", "HTTP/1.1 200 OK", "TLS: none", "text/plain  5 bytes", "Fetch time:"} {
			if !strings.Contains(stderr, want) {
				t.Errorf("%s: missing %q in %q", flag, want, stderr)
			}
		}
	}
}

func TestUnsafeDiagnostics(t *testing.T) {
	for _, arg := range []string{"-bad\x1b[31m\nforged", "-bad\u202e", "http://localhost:bad\u202e"} {
		code, stdout, stderr := runCLI(t, arg)
		if code == 0 || len(stdout) != 0 || len(stderr) == 0 || strings.ContainsAny(stderr, "\x1b\u202e\r") || strings.Contains(stderr, "\nforged") {
			t.Errorf("exit %d, stderr %q", code, stderr)
		}
	}
}

func TestLinksAfterRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, "/docs/guide?q=1", http.StatusFound)
		case "/docs/guide":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<a href="next">Next</a> <a href="#end">End</a>`)
		default:
			t.Errorf("unexpected request to %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	code, out, stderr := runCLI(t, server.URL+"/start")
	want := "[1] Next [2] End\n\n[1] " + server.URL + "/docs/next\n[2] " + server.URL + "/docs/guide?q=1#end\n"
	if code != 0 || out != want || stderr != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, stderr)
	}
}

func TestRenderedOutputLimit(t *testing.T) {
	old := text.MaxOutputBytes
	defer func() { text.MaxOutputBytes = old }()
	text.MaxOutputBytes = 6
	for _, tc := range []struct {
		exact, over string
		heading     int
	}{
		{"\ta\n", "\tab", 0},
		{"café", "café!", 0},
		{"abc", "abcd", 1},
	} {
		var out strings.Builder
		page := document.Page{Body: []document.Block{{Text: tc.exact, Heading: tc.heading}}}
		if err := render(&out, &page); err != nil || out.Len() != 6 {
			t.Fatalf("exact limit %q: %q, %v", tc.exact, out.String(), err)
		}
		out.Reset()
		page.Body[0].Text = tc.over
		if err := render(&out, &page); err == nil || !strings.Contains(err.Error(), "exceeds 6 bytes") || out.Len() != 0 {
			t.Fatalf("over limit %q: %q, %v", tc.over, out.String(), err)
		}
	}
}
