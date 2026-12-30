package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"

	"github.com/elsebrowser/else/internal/lib/processlimit"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
	"github.com/elsebrowser/else/internal/supervisor/service"
)

// Exercise the production address-space ceiling in a disposable process.
// Apply verifies a larger anonymous mapping fails without touching its pages.
func TestBudgetPeer(t *testing.T) {
	if os.Args[len(os.Args)-1] != "budget-peer" {
		return
	}
	if err := processlimit.Apply(rendererGrowth); err != nil {
		os.Exit(2)
	}
	if err := renderDocument(rendererpipe.Pipe{In: os.Stdin, Out: os.Stdout}); err != nil {
		os.Exit(3)
	}
	os.Exit(0)
}

func TestRendererBudget(t *testing.T) {
	const input = `{"type":"layout","generation":1,"url":"about:welcome","requestID":1,"width":800,"scale":1,"geometry":"binary-v2"}
{"type":"tile","layoutID":1,"requestID":2,"tileSize":512,"row":0,"column":0,"scale":1}
`
	var child *exec.Cmd
	var out bytes.Buffer
	err := service.Serve(t.Context(), strings.NewReader(input), &out, func() (*exec.Cmd, error) {
		if child != nil {
			return nil, io.ErrUnexpectedEOF
		}
		if os.Getenv("ELSE_SUPERVISED") != "" {
			var err error
			child, err = fixturePeer()
			return child, err
		}
		child = exec.Command(os.Args[0], "-test.run=^TestBudgetPeer$", "--", "budget-peer")
		return child, nil
	})
	if err != nil || child == nil || child.ProcessState == nil || !bytes.Contains(out.Bytes(), []byte(`"type":"tile"`)) {
		t.Fatalf("budgeted renderer failed: %v %.200s", err, out.Bytes())
	}
	usage := child.ProcessState.SysUsage().(*syscall.Rusage)
	t.Logf("renderer peak RSS (layout + tile) %.2f MiB", float64(usage.Maxrss)/(1<<20))
}
