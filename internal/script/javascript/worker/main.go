package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/gob"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"log"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // The sandbox prevents Intl from reading the system time zone database.

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/javascript/engine"
	"github.com/elsebrowser/else/internal/script/protocol"

	"github.com/hajimehoshi/ekuma"
	"golang.org/x/net/html"
)

// Only fixture builds can install the first-scroll CPU profiler.
var profileScroll func() func()

func main() {
	log.SetFlags(0)
	if err := restrictWorker(); err != nil {
		log.Fatal("JavaScript worker restrictions: ", err)
	}

	if len(os.Args) > 1 && os.Args[1] == "--documents" {
		documents()
		return
	}
	toHost := json.NewEncoder(os.Stdout)
	toHost.SetEscapeHTML(false)
	supervised := len(os.Args) > 1 && os.Args[1] == "--supervised"
	if supervised {
		if err := toHost.Encode(protocol.Ready); err != nil {
			log.Fatal(err)
		}
	}
	req, err := readRequest(os.Stdin, supervised)
	if err != nil {
		log.Fatal(err)
	}
	// No more input can arrive until this worker requests a fetch or replies.
	fromHost := json.NewDecoder(os.Stdin)
	doc, err := req.Tree.Document()
	if err != nil {
		log.Fatal(err)
	}
	baseline, nodes := req.Tree.LiveBaseline(doc)
	fetch := func(request protocol.FetchRequest) *content.FetchResponse {
		if b := request.Batch; b != nil {
			if err := toHost.Encode(b); err != nil {
				log.Fatal(err)
			}
			for range b.Reads {
				var result protocol.ReadResult
				if err := fromHost.Decode(&result); err != nil {
					log.Fatal(err)
				}
				b.Results = append(b.Results, result)
			}
			return nil
		}
		if err := toHost.Encode(request); err != nil {
			log.Fatal(err)
		}
		var response *content.FetchResponse
		if err := fromHost.Decode(&response); err != nil {
			log.Fatal(err)
		}
		return response
	}
	report := func(err error) { log.Printf("%.240s", err) }
	// Reclaim the linked programs and transient shadow trees before
	// allocating the flat reply and its encoded copy on module pages.
	collect := func() {
		if modules() {
			runtime.GC()
		}
	}
	reply := func(value any) {
		if err := toHost.Encode(value); err != nil {
			log.Fatal(err)
		}
	}
	if !supervised {
		if err := engine.RunDocument(context.Background(), req.Scripts, doc, req.Window, report, fetch); err != nil {
			log.Fatal(err)
		}
		collect()
		reply(baseline.Changes(doc))
		return
	}
	notes := 0
	note := func(n protocol.Note) {
		if notes++; notes == protocol.MaxNotes {
			n = protocol.Note{Level: "warn", Text: "Later messages are left out."}
		}
		if notes <= protocol.MaxNotes {
			reply(n.String())
		}
	}
	trace := req.Window.TraceAPIs
	report = func(err error) {
		text := err.Error()
		// Ekuma's snapshot does not run page code. Never read properties
		// from a thrown value while the VM is reporting a failure.
		var thrown *ekuma.ScriptError
		if trace && errors.As(err, &thrown) && thrown.Unwrap() == nil {
			header, _, _ := strings.Cut(thrown.Error(), "\n")
			switch header {
			case "Error", "TypeError", "ReferenceError", "RangeError", "SyntaxError", "URIError", "EvalError", "AggregateError":
				text = "[Else] No message in the JavaScript stack.\n" + text
			}
			text = engine.ExceptionDetails(thrown.Value) + "\n" + text
		}
		note(protocol.Note{Level: "error", Text: text})
	}
	page, err := engine.StartParallel(context.Background(), req.Scripts, doc, req.Window, report, note, fetch)
	if err != nil {
		report(err)
		os.Exit(1)
	}
	req = protocol.Request{}
	collect()
	nodes, changes := advance(page, &baseline, nodes)
	reply(changes)
	changes = nil
	debug.FreeOSMemory()
	// The scripts stay for as long as the page is shown. The host ends this
	// process when it isn't, or when an event takes too long.
	for {
		var event protocol.Event
		if err := fromHost.Decode(&event); err == io.EOF {
			return
		} else if err != nil {
			log.Fatal(err)
		}
		var target *html.Node
		if event.Target >= 0 && event.Target < len(nodes) {
			target = page.Node(nodes[event.Target])
		}
		var used []*html.Node
		for _, u := range event.Uses {
			var n *html.Node
			if u.Target >= 0 && u.Target < len(nodes) {
				n = page.Node(nodes[u.Target])
			}
			used = append(used, n)
		}
		var stop func()
		if profileScroll != nil && event.Top != 0 {
			stop = profileScroll()
			profileScroll = nil
		}
		turn, err := page.Turn(context.Background(), event, target, used...)
		if err != nil {
			report(err)
			os.Exit(1)
		}
		if page.FramePending() {
			changes = protocol.Tree{{Count: len(nodes)}}
		} else {
			nodes, changes = advance(page, &baseline, nodes)
		}
		turn.Over = -1
		if over := page.Hovered(); over != nil {
			turn.Over = slices.Index(nodes, over)
		}
		if stop != nil {
			stop()
		}
		reply([]any{turn, changes})
	}
}

// documents runs the scripts of one document after another, each in a VM of
// its own, for a test runner with thousands of small pages. A page in the
// browser has a worker to itself. What a script throws goes ahead of the
// reply as a note, as the host reads a worker's diagnostics only when it ends.
func documents() {
	// A script that never ends would outlast a runner that was stopped.
	parent := os.Getppid()
	go func() {
		for range time.Tick(time.Second) {
			if os.Getppid() != parent {
				os.Exit(1)
			}
		}
	}()
	// Test pages share the scripts of their harness and wait for no timer. What one page leaves
	// behind is small, so collect it less often, within the memory limit.
	engine.ManyPages = true
	debug.SetGCPercent(400)
	in := bufio.NewReader(os.Stdin)
	toHost := json.NewEncoder(os.Stdout)
	toHost.SetEscapeHTML(false)
	reply := func(value any) {
		if err := toHost.Encode(value); err != nil {
			log.Fatal(err)
		}
	}
	for {
		var req protocol.Request
		// The reader has ReadByte, so gob reads no further than the request.
		if err := gob.NewDecoder(in).Decode(&req); err == io.EOF {
			return
		} else if err != nil {
			log.Fatal(err)
		}
		doc, err := req.Tree.Document()
		if err != nil {
			log.Fatal(err)
		}
		baseline := req.Tree.Baseline(doc)
		fetch := func(request protocol.FetchRequest) *content.FetchResponse {
			reply(request)
			line, err := in.ReadBytes('\n')
			if err != nil {
				log.Fatal(err)
			}
			var response *content.FetchResponse
			if err := json.Unmarshal(line, &response); err != nil {
				log.Fatal(err)
			}
			return response
		}
		notes := 0
		report := func(err error) {
			if notes++; notes <= protocol.MaxNotes {
				reply(protocol.Note{Level: "error", Text: err.Error()}.String())
			}
		}
		if err := engine.RunDocument(context.Background(), req.Scripts, doc, req.Window, report, fetch); err != nil {
			log.Fatal(err)
		}
		reply(baseline.Changes(doc))
	}
}

func advance(page *engine.Session, baseline *protocol.Baseline, prior []*html.Node) ([]*html.Node, protocol.Tree) {
	nodes, changes, err := page.Advance(context.Background(), baseline, prior)
	if err != nil {
		log.Fatal(err)
	}
	return nodes, changes
}

func modules() bool { return os.Args[len(os.Args)-1] == "--modules" }

// Keep gob exclusive to the direct host. The supervised renderer sends
// one length-delimited JSON request. Do not read into later network replies.
func readRequest(in io.Reader, supervised bool) (protocol.Request, error) {
	var req protocol.Request
	if !supervised {
		err := gob.NewDecoder(in).Decode(&req)
		return req, err
	}
	var n uint32
	if binary.Read(in, binary.BigEndian, &n) != nil || n == 0 || n > protocol.MaxRequest {
		return req, errors.New("invalid supervised script size")
	}
	frame := &io.LimitedReader{R: in, N: int64(n)}
	if jsonv2.UnmarshalRead(frame, &req, jsonv2.RejectUnknownMembers(true)) != nil || frame.N != 0 ||
		req.Window.Driver || req.Window.Frames != 0 {
		return protocol.Request{}, errors.New("invalid supervised script request")
	}
	return req, nil
}
