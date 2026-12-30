package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
)

// The test process stands in for a faulty worker, without requiring Ekuma.
func TestWorkerReply(t *testing.T) {
	if mode := os.Getenv("ELSE_TEST_REPLY"); mode != "" {
		switch mode {
		case "bad-depth":
			fmt.Println(`[{"Type":3,"Depth":1,"Data":"p"},{"Type":1,"Depth":3,"Data":"bad"}]`)
		case "malformed":
			fmt.Println(`[{"Type":1,"Depth":1,"Data":"partial"}`)
		case "oversized":
			fmt.Printf(`[{"Type":1,"Depth":1,"Data":"%s"}]`, strings.Repeat("x", protocol.MaxReply))
		case "silent":
			os.Exit(3)
		case "crash":
			fmt.Println(`[{"Type":1,"Depth":1,"Data":"partial"}]`)
			os.Exit(2)
		case "endless":
			time.Sleep(time.Minute)
		case "valid":
			fmt.Println(`[{"Type":3,"Depth":1,"Data":"p"},{"Type":1,"Depth":2,"Data":"<b>literal</b>"}]`)
		}
		os.Exit(0)
	}
	root := &html.Node{Type: html.DocumentNode}
	p := &html.Node{Type: html.ElementNode, Data: "p", Attr: []html.Attribute{{Key: "id", Val: "a"}}}
	root.AppendChild(p)
	p.AppendChild(&html.Node{Type: html.TextNode, Data: "original"})
	for _, mode := range []string{"bad-depth", "malformed", "oversized", "silent", "crash", "endless", "valid"} {
		t.Run(mode, func(t *testing.T) {
			limit := 5 * time.Second
			if mode == "endless" {
				limit = 100 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(t.Context(), limit)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWorkerReply$")
			cmd.Env = []string{"ELSE_TEST_REPLY=" + mode}
			err := Run(ctx, root, nil, cmd)
			if mode == "silent" && (err == nil || !strings.Contains(err.Error(), "incomplete worker reply") || !strings.Contains(err.Error(), "exit status 3")) {
				t.Fatalf("silent worker exit: %v", err)
			}
			if mode == "endless" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("endless worker: %v", err)
			}
			p := root.FirstChild
			want := "original"
			if mode == "valid" {
				want = "<b>literal</b>"
			}
			if (err == nil) != (mode == "valid") || p.FirstChild.Type != html.TextNode || p.FirstChild.Data != want {
				t.Fatalf("err=%v, text=%q", err, p.FirstChild.Data)
			}
		})
	}
}
