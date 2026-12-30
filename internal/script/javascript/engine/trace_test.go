package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

// A trace lists what a page asks for and hears, without what is private in it.
func TestTraceActivity(t *testing.T) {
	const source = `
 const frame = document.createElement("iframe");
 frame.src = "https://challenges.cloudflare.com/frame?private";
 onmessage = () => frame.contentWindow.postMessage("private", "*");
 const other = document.createElement("iframe");
 other.src = "https://example.com/private";
 document.body.append(frame, other);
 fetch("/data?private", {method: "POST", body: "private"});
 fetch("/lost").catch(() => {});
 const worker = new Worker(URL.createObjectURL(new Blob(["onmessage = () => postMessage('private')"])));
 worker.onmessage = () => worker.terminate();
 worker.postMessage("private");`
	for _, on := range []bool{true, false} {
		doc, err := html.Parse(strings.NewReader("<body>"))
		if err != nil {
			t.Fatal(err)
		}
		var lines []string
		s, err := Start(t.Context(), protocol.Inline([]string{source}), doc,
			protocol.Window{URL: "https://example.org/dir/", Base: "https://example.org/dir/", FetchLimit: 8, TraceAPIs: on, LogResponses: on},
			func(err error) { t.Error(err) }, func(n protocol.Note) {
				if n.Level == "debug" {
					lines = append(lines, n.Text)
				}
			},
			func(q protocol.FetchRequest) *content.FetchResponse {
				switch {
				case strings.Contains(q.URL, "lost"):
					return nil
				case strings.Contains(q.URL, "frame"):
					return &content.FetchResponse{URL: q.URL, Status: 200, Body: []byte(`<script>onmessage = () => fetch("/child"); parent.postMessage("private", "*")</script>`)}
				}
				return &content.FetchResponse{URL: q.URL, Status: 201, Body: []byte("ok")}
			})
		if err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
			turn, err := s.Turn(t.Context(), protocol.Event{Tick: true}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if turn.Wake == 0 {
				break
			}
			time.Sleep(time.Duration(turn.Wake * float64(time.Second)))
		}
		log := strings.Join(lines, "\n")
		if !on {
			if log != "" {
				t.Error("traced without being asked:", log)
			}
			continue
		}
		for _, want := range []string{
			"[Else] request POST https://example.org/data with 7 bytes returned 201 and 2 bytes after ",
			"[Else] request GET https://example.org/lost with 0 bytes failed after ",
			"[Else] frame request GET https://challenges.cloudflare.com/frame with 0 bytes returned 200 and ",
			"[Else] request from a frame GET https://challenges.cloudflare.com/child with 0 bytes returned 201",
			"[Else] frame opened at https://challenges.cloudflare.com/frame",
			"[Else] frame not opened",
			"[Else] startup scripts at https://challenges.cloudflare.com/frame completed=1 errors=0",
			"[Else] frame postMessage dispatched to parent",
			"[Else] message from a frame to the page",
			"[Else] message from the page to a frame",
			"[Else] worker started",
			"[Else] message from the page to a worker",
			"[Else] message from a worker to the page",
			"[Else] worker ended",
		} {
			if strings.Count(log, want) != 1 {
				t.Errorf("expected one %q in\n%s", want, log)
			}
		}
		if strings.Contains(log, "private") {
			t.Error(log)
		}
	}
}

func TestTraceLimit(t *testing.T) {
	var lines []string
	d := &dom{window: protocol.Window{TraceAPIs: true}, console: func(n protocol.Note) { lines = append(lines, n.Text) }}
	for range maxTraced + 50 {
		d.trace("line")
	}
	if len(lines) != maxTraced+1 || !strings.Contains(lines[maxTraced], "limit") {
		t.Error(len(lines), lines[len(lines)-1])
	}
}
