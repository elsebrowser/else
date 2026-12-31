package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/lib/memo"
	"github.com/elsebrowser/else/internal/lib/worker"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/media"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
	"github.com/elsebrowser/else/internal/supervisor/tilequeue"
)

// The presence of an image or a CSS URL alone must not start ImageIO.
func TestRendererLaunchDoesNotProbeImages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		open, images := worker.Open, content.NativeImages
		defer func() { worker.Open, content.NativeImages = open, images }()
		var probed bool
		worker.Open = func(kind worker.Kind) (*worker.Pipes, error) {
			if kind == worker.Images {
				probed = true
			}
			return nil, io.ErrClosedPipe
		}
		defer media.Install()()
		u, _ := url.Parse("https://example.invalid/")
		tab := &tab{request: ipc.Request{DisableDomainBlocking: true}}
		_, err := tab.prepare(t.Context(), content.Document{
			URL: u, MediaType: "text/html", Body: []byte(`<style>p{background:url(a.svg)}</style><img src=b.svg>`),
		})
		synctest.Wait()
		if err != io.ErrClosedPipe || probed {
			t.Fatalf("launch error %v, probed %v", err, probed)
		}
	})
}

// This test must fail if macOS refuses to apply the policy. A renderer sends
// its ready message only after the four access probes and memory check.
func TestRestrictedBundle(t *testing.T) {
	path := os.Getenv("ELSE_SUPERVISED")
	if path == "" {
		t.Skip("requires make test-supervised")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(path, "Contents/MacOS/Else"), "--sitecompare")
	cmd.Env = append(os.Environ(), "ELSE_TEST_STARTUP=1")
	cmd.Stdin = strings.NewReader(`{"url":"else:welcome","width":500,"height":320,"scale":1,"blockAds":true}` + "\n")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		t.Fatalf("signed welcome capture timed out after receiving %d bytes", len(out))
	}
	header, pixels, _ := bytes.Cut(out, []byte("\n"))
	t.Logf("Signed XPC capture %.900s", header)
	var h struct {
		MediaReady bool
		Tiles      [][]int
	}
	if err != nil || json.Unmarshal(header, &h) != nil || !h.MediaReady || len(h.Tiles) == 0 || len(pixels) == 0 {
		t.Fatalf("signed app failed to render with native media: %v", err)
	}
}

func TestPeer(t *testing.T) {
	args := os.Args
	if len(args) < 3 || args[len(args)-2] != "--" {
		return
	}
	mode := args[len(args)-1]
	p := rendererpipe.Pipe{In: os.Stdin, Out: os.Stdout}
	if mode == "unready" {
		os.Exit(1)
	}
	if err := p.Send(rendererpipe.Message{Type: rendererpipe.Version}, nil); err != nil {
		os.Exit(2)
	}
	m, _, err := p.Receive(1<<20, 1<<20)
	if err != nil || m.Request == nil {
		os.Exit(3)
	}
	r := m.Request
	if r.Cookies || r.Submission != nil || r.StoredCookies != nil || r.RemoveCookie != nil || r.URL != "" || len(os.Environ()) != 0 {
		os.Exit(4)
	}
	h := ipc.Event{Type: "rgba", Width: 1, Height: 1, Bytes: 4, Scale: 1}
	switch mode {
	case "closedInput":
		// A trim after this reply must see a broken renderer pipe.
		os.Stdin.Close()
	case "hang":
		time.Sleep(30 * time.Second)
	case "forgedStartup":
		h.RendererStartup = &ipc.RendererStartup{Failure: "forged"}
	case "cookie":
		h.CookieChanges = []ipc.StoredCookie{{Value: "forged"}}
	case "stale":
		m.Serial++
	case "invalid":
		h.Width = 1 << 40
	case "wrong":
		h.RequestID++
	case "truncated":
		os.Stdout.Write([]byte{0, 0})
		os.Exit(1)
	}
	p.Send(rendererpipe.Message{Type: "reply", Serial: m.Serial, Event: &h}, []byte{1, 2, 3, 4})
	os.Exit(0)
}

func TestRendererBoundary(t *testing.T) {
	for _, mode := range []string{"clean", "unready", "hang", "cookie", "forgedStartup", "stale", "invalid", "wrong", "truncated"} {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestPeer$", "--", mode)
			u, _ := url.Parse("https://example.invalid/")
			c, err := new(tab).start(t.Context(), cmd, u)
			if mode == "unready" {
				if err == nil || cmd.ProcessState == nil {
					t.Fatal("unverified child accepted or leaked")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
			defer cancel()
			req := ipc.Request{Type: "load", Scale: 1, Width: 1, Zoom: 1, Cookies: true, StoredCookies: []ipc.StoredCookie{{Value: "private"}}, Submission: &ipc.Submission{}, RemoveCookie: &ipc.CookieInfo{}, URL: "secret"}
			_, _, err = c.call(ctx, req, &content.Document{URL: u}, nil)
			c.close()
			if (err == nil) != (mode == "clean") || cmd.ProcessState == nil {
				t.Fatalf("unexpected child result: %v", err)
			}
			if mode == "hang" && ctx.Err() == nil {
				t.Fatal("watchdog was not exercised")
			}
		})
	}
}

func TestRendererBoundaryGeometry(t *testing.T) {
	r := ipc.Request{Type: "layout", RequestID: 4, Width: 513, Viewport: 100,
		Scale: 1, Zoom: 0.63, FixedLayers: true, StickyLayers: true}
	fixed := ipc.Event{Layer: "fixed", DocumentWidth: 513, DocumentHeight: 100,
		Width: 323, Height: 63, Grid: &ipc.TileGrid{TileSize: 512, Columns: 1, Rows: 1}}
	h := ipc.Event{Type: "layout", RequestID: 4, LayoutID: 3, DocumentWidth: 513, DocumentHeight: 700,
		Width: 323, Height: 441, Scale: 1, Zoom: r.Zoom, Background: &[4]uint8{}, FixedLayers: true,
		Grid: &ipc.TileGrid{TileSize: 512, Columns: 1, Rows: 2}, FixedLayer: &fixed}
	if !valid(r, h, 0) {
		t.Fatal("rejected a snapped edge or fixed layer")
	}
	h.Backdrop = true
	if valid(r, h, 0) {
		t.Fatal("accepted unsolicited backdrop")
	}
	r.BackdropLayers = true
	if !valid(r, h, 0) {
		t.Fatal("rejected negotiated backdrop with foreground")
	}
	h.Grid.Columns++
	if valid(r, h, 0) {
		t.Fatal("accepted extra column")
	}
	h.Grid.Columns--
	fixed.Grid.Rows++
	if valid(r, h, 0) {
		t.Fatal("accepted extra foreground row")
	}
	fixed.Grid.Rows--
	fixed.Bands = []ipc.StickyBand{{Start: 0, Top: 0, Height: 30}, {Start: 130, Top: 30, Height: 40}}
	if valid(r, h, 0) {
		t.Fatal("accepted unrequested bands")
	}
	r.StickyBands = true
	if !valid(r, h, 0) {
		t.Fatal("rejected separated bands")
	}
	fixed.Bands[1].Top = 29
	if valid(r, h, 0) {
		t.Fatal("accepted overlapping bands")
	}
	fixed.Bands = nil
	fixed.Sticky = &ipc.StickyRange{Start: 40, End: 701}
	if valid(r, h, 0) {
		t.Fatal("accepted sticky range past document")
	}
}

func TestRendererBoundaryTile(t *testing.T) {
	for _, mode := range []string{"clean", "css", "pixels", "oversized", "layer", "scale"} {
		t.Run(mode, func(t *testing.T) {
			var wire bytes.Buffer
			c := child{layout: 1, canvas: image.Rect(0, 0, 513, 1), scale: 1, factor: 1,
				pipe: rendererpipe.Pipe{In: &wire, Out: io.Discard}}
			r := ipc.Request{Type: "tile", RequestID: 2, Scale: 1, TileSize: 512, Column: 1}
			last := image.Rect(512, 0, 513, 1)
			tile := ipc.TileInfo{Column: 1, TileSize: 512, CSS: last, Pixels: last}
			h := ipc.Event{Type: "tile", RequestID: 2, LayoutID: 1, Scale: 1, Width: 1, Height: 1, Bytes: 4, Tile: &tile}
			switch mode {
			case "css":
				tile.CSS = image.Rect(0, 0, 1, 1)
			case "pixels":
				tile.Pixels = image.Rect(0, 0, 1, 1)
			case "oversized":
				h.Width, h.Bytes, tile.Pixels.Max.X = 2, 8, 514
			case "layer":
				r.Layer, h.Layer = "fixed", "fixed"
			case "scale":
				r.Scale, h.Scale = 2, 2
			}
			peer := rendererpipe.Pipe{Out: &wire}
			if err := peer.Send(rendererpipe.Message{Type: "reply", Serial: 1, Event: &h}, make([]byte, h.Bytes)); err != nil {
				t.Fatal(err)
			}
			_, _, err := c.call(t.Context(), r, nil, nil)
			if (err == nil) != (mode == "clean") {
				t.Fatalf("unexpected tile result: %v", err)
			}
			if mode == "oversized" && wire.Len() < h.Bytes {
				t.Fatal("read oversized tile body")
			}

			wire.Reset()
			if err := peer.Send(rendererpipe.Message{Type: "reply", Serial: 1, Event: &h}, make([]byte, h.Bytes)); err != nil {
				t.Fatal(err)
			}
			m, n, err := c.pipe.ReceiveHeader(64<<10, 4<<20)
			if err != nil {
				t.Fatal(err)
			}
			r.LayoutID = c.layout
			job := &tilequeue.Job{Request: r, Serial: 1}
			reply := paintReply{message: m, size: n}
			if mode == "clean" {
				wire.Truncate(n - 1)
				if f, err := c.validateTile(job, reply); err == nil || f.data != nil || f.h.Type != "" {
					t.Fatal("returned partial tile")
				}
				wire.Reset()
				wire.Write(make([]byte, n))
			}
			_, err = c.validateTile(job, reply)
			if (err == nil) != (mode == "clean") || err != nil && wire.Len() != h.Bytes {
				t.Fatalf("concurrent tile: %v, %d bytes unread", err, wire.Len())
			}
		})
	}
}

func TestRendererBoundaryFrame(t *testing.T) {
	area := []image.Rectangle{image.Rect(0, 0, 20, 10)}
	for _, tt := range []struct {
		name string
		h    ipc.Event
		ok   bool
	}{
		{"clean", ipc.Event{LayoutID: 2, Motion: &ipc.Motion{Changed: area}}, true},
		{"nothing", ipc.Event{LayoutID: 2}, false},
		{"told", ipc.Event{LayoutID: 2, Motion: &ipc.Motion{Told: strings.Repeat("a", ipc.MaxTold)}}, true},
		{"told too much", ipc.Event{LayoutID: 2, Motion: &ipc.Motion{Told: strings.Repeat("a", ipc.MaxTold+1)}}, false},
		{"no layout", ipc.Event{Motion: &ipc.Motion{}}, false},
		{"outside", ipc.Event{LayoutID: 2, Motion: &ipc.Motion{Changed: []image.Rectangle{image.Rect(0, 0, 21, 10)}}}, false},
		{"no layer", ipc.Event{LayoutID: 2, Motion: &ipc.Motion{Fixed: area}}, false},
		{"too many", ipc.Event{LayoutID: 2, Motion: &ipc.Motion{Changed: slices.Repeat(area, ipc.MaxChanged+1)}}, false},
	} {
		var wire bytes.Buffer
		c := child{layout: 1, canvas: image.Rect(0, 0, 20, 10), scale: 1, factor: 1, pipe: rendererpipe.Pipe{In: &wire, Out: io.Discard}}
		tt.h.Type, tt.h.RequestID, tt.h.Title = "frame", 2, "forged"
		peer := rendererpipe.Pipe{Out: &wire}
		if err := peer.Send(rendererpipe.Message{Type: "reply", Serial: 1, Event: &tt.h}, nil); err != nil {
			t.Fatal(err)
		}
		f, _, err := c.call(t.Context(), ipc.Request{Type: "frame", RequestID: 2}, nil, nil)
		if (err == nil) != tt.ok || err == nil && f.h.Title != "" {
			t.Errorf("%s: %+v, %v", tt.name, f.h, err)
		}
	}
}

func TestFailedLaunchDoesNotRender(t *testing.T) {
	var out bytes.Buffer
	in := strings.NewReader("{\"type\":\"layout\",\"generation\":1,\"url\":\"else:welcome\",\"width\":480,\"scale\":1,\"requestID\":5}\n")
	err := Serve(t.Context(), in, &out, func() (*exec.Cmd, error) { return nil, io.ErrClosedPipe })
	var h ipc.Event
	if err != nil || json.Unmarshal(out.Bytes(), &h) != nil || h.Type != "error" || h.RequestID != 5 || h.Bytes != 0 {
		t.Fatal(err, out.String())
	}
	if h.RendererStartup == nil || h.RendererStartup.Failure != "launchFailed" || h.RendererStartup.RendererProtocol != "" {
		t.Fatalf("unexpected startup report: %+v", h.RendererStartup)
	}
}

func TestDocumentLock(t *testing.T) {
	base, _ := url.Parse("https://example.invalid/page?q=1")
	for _, address := range []string{"https://example.invalid/page?q=1#heading", "https://example.invalid/page?q=2", "https://example.invalid:444/page?q=1", "https://sub.example.invalid/page?q=1", "http://example.invalid/page?q=1", "else:welcome"} {
		u, _ := url.Parse(address)
		if sameDocument(base, u) != (u.Fragment == "heading") {
			t.Errorf("unexpected document match for %s", u)
		}
	}
}

type assetTransport func(*http.Request) (*http.Response, error)

func (f assetTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Keep public HTTPS URLs intact but replace all network I/O with fixtures.
func TestSupervisedAssetPolicy(t *testing.T) {
	origin, _ := url.Parse("https://site.example/page?private")
	const cdn = "https://cdn.example"
	cl := client.New()
	before := cl.SyncCookies([]client.StoredCookie{{
		Origin: cdn, Name: "id", Value: "private", Secure: true, Path: "/",
		Expires: time.Now().Add(time.Hour).UnixMilli(),
	}})
	cl.WrapTransport = func(kind string, _ http.RoundTripper) http.RoundTripper {
		return assetTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Host != "cdn.example" || req.Header.Get("Cookie") != "" || req.Referer() != "" {
				t.Errorf("unexpected request to %s or credentials disclosed", req.URL.Host)
			}
			h := http.Header{"Set-Cookie": {"foreign=bad; Secure; Max-Age=300; Path=/"}}
			status, body := 200, "body{color:red}"
			h.Set("Content-Type", "text/css")
			switch req.URL.Path {
			case "/style":
			case "/private":
				h.Set("Cross-Origin-Resource-Policy", "same-origin")
			case "/local":
				status = 302
				h.Set("Location", "https://127.0.0.1/style")
			case "/image":
				h.Set("Content-Type", "image/svg+xml")
				body = "<svg/>"
			case "/font", "/denied":
				if req.Header.Get("Origin") != "https://site.example" {
					t.Error("wrong font origin")
				}
				if req.URL.Path == "/font" {
					h.Set("Access-Control-Allow-Origin", "https://site.example")
				}
				body = "wOF2"
			default:
				t.Errorf("unexpected %s request to %s", kind, req.URL)
			}
			return &http.Response{Request: req, StatusCode: status, Header: h,
				Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}, nil
		})
	}
	c := child{origin: origin, resources: cl.Resources(origin), remaining: client.MaxResourceBytes}
	defer c.resources.Close()
	var err error
	c.declared, err = scriptAssets([]rendererpipe.Check{
		{URL: cdn + "/style", Kind: int(client.Sheet)},
		{URL: cdn + "/image", Kind: int(client.Image)},
		{URL: cdn + "/font", Kind: int(client.Font)},
		{URL: cdn + "/denied", Kind: int(client.Font)},
		{URL: cdn + "/private", Kind: int(client.Sheet)},
		{URL: cdn + "/local", Kind: int(client.Sheet)},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []client.ResourceKind{client.Script, client.Module, client.Image} {
		req := rendererpipe.Message{Type: "startup", Checks: []rendererpipe.Check{{URL: cdn + "/new", Kind: int(kind)}}}
		if err := c.prefetch(t.Context(), req, false); err != errProtocol {
			t.Errorf("accepted startup kind %v without script authority", kind)
		}
	}
	if err := c.prefetch(t.Context(), rendererpipe.Message{Checks: []rendererpipe.Check{
		{URL: cdn + "/image#crop", Kind: int(client.Image)},
		{URL: cdn + "/font", Kind: int(client.Font)},
		{URL: cdn + "/image?new", Kind: int(client.Image)},
		{URL: cdn + "/new", Kind: int(client.Font)},
	}}, false); err != nil {
		t.Fatal(err)
	}
	if count, _ := c.resources.Usage(); count != 2 {
		t.Fatalf("expected only the two declared assets, got %d requests", count)
	}
	if err := c.prefetch(t.Context(), rendererpipe.Message{Checks: []rendererpipe.Check{
		{URL: cdn + "/style", Kind: int(client.Sheet)},
	}}, false); err != errProtocol {
		t.Fatalf("accepted a stylesheet in the image and font batch: %v", err)
	}
	for _, tc := range []struct {
		path string
		kind client.ResourceKind
		want bool
	}{
		{"/style", client.Sheet, true}, {"/image", client.Image, true}, {"/font", client.Font, true},
		{"/image#crop", client.Image, true}, {"/image?new", client.Image, false}, {"/image", client.Sheet, false},
		{"/new", client.Image, false}, {"/new", client.Font, false}, {"/new", client.Sheet, false}, {"/new", client.VideoSize, false},
		{"/private", client.Sheet, false}, {"/local", client.Sheet, false},
		{"/denied", client.Font, false}, {"/frame", client.Frame, false},
	} {
		reply, data := c.resource(t.Context(), rendererpipe.Message{URL: cdn + tc.path}, tc.kind)
		if (reply.URL != "") != tc.want || (len(data) > 0) != tc.want {
			t.Errorf("unexpected resource decision for %s", tc.path)
		}
	}
	if len(before) != 1 || len(cl.CookieChanges(before)) != 0 {
		t.Fatal("expected only the original CDN cookie")
	}
}

// The supervisor can start a blank worker before receiving any commands.
// The worker must see no session data, even after it finishes its handshake.
type idleRenderer struct {
	bytes.Buffer
	closed bool
}

func (r *idleRenderer) Close() error {
	r.closed = true
	return nil
}

func TestSessionStoreRemainsLocal(t *testing.T) {
	open := worker.Open
	defer func() { worker.Open = open }()
	var spares []*idleRenderer
	launched := make(chan struct{}, initialRenderers)
	worker.Open = func(kind worker.Kind) (*worker.Pipes, error) {
		if kind != worker.Renderer {
			t.Errorf("unexpected worker %v", kind)
		}
		var handshake bytes.Buffer
		peer := rendererpipe.Pipe{Out: &handshake}
		if err := peer.Send(rendererpipe.Message{Type: rendererpipe.Version}, nil); err != nil {
			return nil, err
		}
		sent := new(idleRenderer)
		spares = append(spares, sent)
		launched <- struct{}{}
		return worker.NewPipes(sent, io.NopCloser(&handshake), http.NoBody), nil
	}
	in, commands := io.Pipe()
	defer commands.Close()
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- Serve(t.Context(), in, &out, nil) }()
	for range initialRenderers {
		select {
		case <-launched:
		case <-time.After(3 * time.Second):
			t.Fatal("renderer pool did not fill before the first command")
		}
	}
	enc := json.NewEncoder(commands)
	for _, kind := range []string{"clearCookies", "sessionCookies", "clearCache", "clearData", "trim", "sessionCookies"} {
		if err := enc.Encode(ipc.Request{Type: kind}); err != nil {
			t.Fatal(err)
		}
	}
	// Reading the final command from the pipe follows processing the trim.
	for _, spare := range spares {
		if !spare.closed || spare.Len() != 0 {
			t.Errorf("idle renderer closed=%v, bytes sent=%d", spare.closed, spare.Len())
		}
	}
	commands.Close()
	if err := <-done; err != nil || !strings.Contains(out.String(), `"type":"sessionCookies","bytes":2`) || !strings.Contains(out.String(), "\n[]") {
		t.Fatal(err, out.String())
	}
	if len(spares) != initialRenderers {
		t.Fatalf("trim refilled the pool: %d launches", len(spares))
	}
}

func TestRendererStartupReport(t *testing.T) {
	open := worker.Open
	defer func() { worker.Open = open }()
	for _, tc := range []struct {
		hello           rendererpipe.Message
		reason, version string
	}{
		{rendererpipe.Message{Type: "renderer-v9"}, "versionMismatch", "renderer-v9"},
		{rendererpipe.Message{Type: "renderer-v9", Serial: 1}, "invalidHandshake", ""},
		{rendererpipe.Message{Type: "renderer-vprivate"}, "invalidHandshake", ""},
		{rendererpipe.Message{}, "unexpectedExit", ""},
	} {
		launches := 0
		worker.Open = func(worker.Kind) (*worker.Pipes, error) {
			launches++
			var hello bytes.Buffer
			if tc.hello.Type != "" {
				p := rendererpipe.Pipe{Out: &hello}
				if err := p.Send(tc.hello, nil); err != nil {
					return nil, err
				}
			}
			return worker.NewPipes(new(idleRenderer), io.NopCloser(&hello), http.NoBody), nil
		}
		var out bytes.Buffer
		in := strings.NewReader(`{"type":"load","generation":1,"url":"else:welcome","width":1,"scale":1}
{"type":"clearCookies"}
`)
		if err := Serve(t.Context(), in, &out, nil); err != nil {
			t.Fatal(err)
		}
		var reply, next ipc.Event
		dec := json.NewDecoder(&out)
		want := ipc.RendererStartup{EngineProtocol: rendererpipe.Version, RendererProtocol: tc.version, Failure: tc.reason}
		if dec.Decode(&reply) != nil || reply.Type != "error" || reply.Text != "restricted renderer failed startup checks" ||
			reply.RendererStartup == nil || *reply.RendererStartup != want || launches != initialRenderers+1 {
			t.Fatalf("wanted %+v, got %+v, launches=%d, error=%q", want, reply.RendererStartup, launches, reply.Text)
		}
		if dec.Decode(&next) != nil || next.RendererStartup != nil {
			t.Fatal("startup details leaked to the next command")
		}
	}
}

func TestRendererStartupTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		open := worker.Open
		defer func() { worker.Open = open }()
		in, out := io.Pipe()
		defer out.Close()
		worker.Open = func(worker.Kind) (*worker.Pipes, error) {
			return worker.NewPipes(new(idleRenderer), in, http.NoBody), nil
		}
		_, err := new(tab).start(t.Context(), nil, nil)
		if failure, ok := err.(*handshakeError); !ok || failure.reason != "timeout" {
			t.Fatalf("expected handshake timeout, got %#v", err)
		}
	})
}

func TestHistoryAfterFailedTrim(t *testing.T) {
	in := strings.NewReader(`{"type":"load","generation":1,"url":"else:welcome","width":1,"scale":1}
{"type":"load","generation":2,"url":"else:about","width":1,"scale":1}
{"type":"trim"}
{"type":"back","generation":3,"width":1,"scale":1}
{"type":"forward","generation":4,"width":1,"scale":1}
`)
	var out bytes.Buffer
	err := Serve(t.Context(), in, &out, func() (*exec.Cmd, error) {
		return exec.Command(os.Args[0], "-test.run=^TestPeer$", "--", "closedInput"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"else:welcome", "else:about", "else:welcome", "else:about"} {
		var reply ipc.Event
		header, err := out.ReadBytes('\n')
		if err != nil || json.Unmarshal(header, &reply) != nil || reply.Type != "rgba" || reply.URL != want || reply.Back != (i%2 == 1) || reply.Forward != (i == 2) {
			t.Fatalf("visit %d: %s, %v", i, header, err)
		}
		out.Next(reply.Bytes)
	}
}

func TestRendererPrelaunch(t *testing.T) {
	for _, fail := range []bool{false, true} {
		var out bytes.Buffer
		in := strings.NewReader(`{"type":"load","generation":1,"url":"else:welcome","width":1,"scale":1}` + "\n")
		launches := 0
		err := Serve(t.Context(), in, &out, func() (*exec.Cmd, error) {
			launches++
			if fail && launches == 1 {
				return nil, io.ErrClosedPipe
			}
			return exec.Command(os.Args[0], "-test.run=^TestPeer$", "--", "clean"), nil
		})
		want := initialRenderers
		if fail {
			want++
		}
		var reply ipc.Event
		startup := ipc.RendererStartup{EngineProtocol: rendererpipe.Version, RendererProtocol: rendererpipe.Version}
		if err != nil || launches != want || json.NewDecoder(&out).Decode(&reply) != nil || reply.Type != "rgba" ||
			reply.RendererStartup == nil || *reply.RendererStartup != startup {
			t.Fatalf("fail=%v, launches=%d, error=%v, reply=%q", fail, launches, err, out.String())
		}
	}
}

// A renderer may not turn a layout, tile, or inspection into an arbitrary
// fetch. Without a resize, only an explicit preview pass can load a movie.
func TestRendererBoundaryDeferredRequests(t *testing.T) {
	origin, _ := url.Parse("https://example.invalid/")
	for _, tc := range []struct {
		name    string
		preview bool
		resize  bool
		kind    client.ResourceKind
	}{
		{"unsolicited movie", false, false, client.Video},
		{"late image", true, false, client.Image},
		{"late script", true, false, client.Script},
		{"late module", true, false, client.Module},
		{"late stylesheet", true, false, client.Sheet},
		{"resize stylesheet", false, true, client.Sheet},
		{"resize frame", false, true, client.Frame},
		{"resize movie", false, true, client.Video},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var replies bytes.Buffer
			peer := rendererpipe.Pipe{Out: &replies}
			if err := peer.Send(rendererpipe.Message{Type: "get", Serial: 2, Kind: int(tc.kind), URL: origin.String()}, nil); err != nil {
				t.Fatal(err)
			}
			c := child{serial: 1, origin: origin, cssWidth: 400, density: 1, resources: client.New().Resources(origin), pipe: rendererpipe.Pipe{In: &replies, Out: io.Discard}}
			defer c.resources.Close()
			req := ipc.Request{Type: "layout", Width: 400, Zoom: 1, Scale: 1, Native: true, FixedLayers: true, Staged: true, PreviewVideos: tc.preview}
			if tc.resize {
				req.Width = 800
			}
			if _, _, err := c.call(t.Context(), req, &content.Document{URL: origin}, nil); err != errProtocol {
				t.Fatalf("expected protocol rejection, got %v", err)
			}
		})
	}
}

func TestSupervisedCookieReply(t *testing.T) {
	const origin = "https://one.example"
	for _, tc := range []struct {
		id    int64
		url   string
		count int
		ok    bool
	}{
		{7, origin, 0, true},
		{7, origin, 51, true},
		{7, origin, client.MaxStoredCookies + 1, false},
		{6, origin, 0, false},
		{7, "https://two.example", 0, false},
	} {
		var in, out bytes.Buffer
		json.NewEncoder(&in).Encode(ipc.Request{Type: "cookieReply", RequestID: tc.id, URL: tc.url, StoredCookies: make([]ipc.StoredCookie, tc.count)})
		_, err := lookupCookies(ipc.NewReader(&in), ipc.NewWriter(&out), 7, origin)
		var query ipc.Event
		if (err == nil) != tc.ok || json.Unmarshal(out.Bytes(), &query) != nil || query.Type != "cookieQuery" || query.RequestID != 7 || query.URL != origin {
			t.Fatal("unexpected scoped exchange", tc)
		}
	}
}

func TestRendererBoundaryScripts(t *testing.T) {
	prior := worker.Open
	defer func() { worker.Open = prior }()
	launches := 0
	worker.Open = func(worker.Kind) (*worker.Pipes, error) { launches++; return nil, io.ErrClosedPipe }
	u, _ := url.Parse("https://example.invalid/")
	for _, name := range []string{"late", "disabled", "redirect away", "redirect to exception", "CSP", "non-HTML", "bad size", "duplicate warm", "wrong kind", "missing warm", "duplicate", "late script load", "late module load"} {
		t.Run(name, func(t *testing.T) {
			launches = 0
			doc := &content.Document{URL: u, MediaType: "text/html"}
			req := ipc.Request{Type: "layout", Width: 320, Scale: 1, Zoom: 1}
			var replies bytes.Buffer
			peer := rendererpipe.Pipe{Out: &replies}
			resources := client.New().Resources(u)
			defer resources.Close()
			c := child{origin: u, resources: resources, pipe: rendererpipe.Pipe{In: &replies, Out: io.Discard}}
			msg := rendererpipe.Message{Type: "script", Serial: 1, URL: u.String()}
			warm := rendererpipe.Message{Type: "warmScript", Serial: 1}
			if name == "late" {
				warm.Serial = 2
			}
			if name != "missing warm" {
				if err := peer.Send(warm, nil); err != nil {
					t.Fatal(err)
				}
			}
			want := 0
			switch name {
			case "late":
				c.serial = 1
				msg.Serial = 2
			case "disabled":
				req.DisableJavaScript = true
			case "redirect away":
				req.Native, req.DisableJavaScript = true, true
				req.URL = "https://allowed.invalid/"
				req.JavaScriptSites = map[string]bool{"allowed.invalid": true}
			case "redirect to exception":
				req.Native, req.DisableJavaScript = true, true
				req.URL = "https://elsewhere.invalid/"
				req.JavaScriptSites = map[string]bool{"example.invalid": true}
				want = 1
				if err := peer.Send(msg, []byte("{}")); err != nil {
					t.Fatal(err)
				}
			case "CSP":
				doc.Policies = []string{"script-src 'none'"}
			case "non-HTML":
				doc.MediaType = "text/plain"
			case "bad size":
				want = 1 // Launch may start, but the payload must still be rejected.
				msg.SourceBytes = 100
			case "wrong kind":
				want = 1
				msg.Modules = true
			case "duplicate warm":
				want = 1
				if err := peer.Send(warm, nil); err != nil {
					t.Fatal(err)
				}
			case "duplicate", "late script load", "late module load":
				want = 1
				if err := peer.Send(msg, []byte("{}")); err != nil {
					t.Fatal(err)
				}
			}
			body := []byte("{}")
			switch name {
			case "late script load":
				msg.Type, msg.Kind, body = "get", int(client.Script), nil
			case "late module load":
				msg.Type, msg.Kind, body = "get", int(client.Module), nil
			}
			if err := peer.Send(msg, body); err != nil {
				t.Fatal(err)
			}
			if _, _, err := c.call(t.Context(), req, doc, resources); err != errProtocol || launches != want {
				t.Fatalf("got %v, launches %d, want protocol error and %d", err, launches, want)
			}
		})
	}
}

// A renderer can pass on one event for each frame, and then load what the
// page's scripts added.
func TestRendererBoundaryEvents(t *testing.T) {
	u, _ := url.Parse("https://example.invalid/")
	event := func(c *rendererpipe.Pipe, data string) {
		if err := c.Send(rendererpipe.Message{Type: "event", Serial: 2}, []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"no scripts", "twice", "layout", "load before a change"} {
		var replies, sent bytes.Buffer
		peer := rendererpipe.Pipe{Out: &replies}
		resources := client.New().Resources(u)
		c := child{origin: u, resources: resources, serial: 1, pipe: rendererpipe.Pipe{In: &replies, Out: &sent}}
		req := ipc.Request{Type: "frame"}
		switch name {
		case "layout":
			req = ipc.Request{Type: "layout", Width: 320, Scale: 1, Zoom: 1}
			event(&peer, "{}")
		case "twice":
			event(&peer, "{}")
			event(&peer, "{}")
		case "load before a change":
			event(&peer, "{}")
			if err := peer.Send(rendererpipe.Message{Type: "get", Serial: 2, URL: u.String(), Kind: int(client.Image)}, nil); err != nil {
				t.Fatal(err)
			}
		default:
			event(&peer, "{}")
		}
		_, _, err := c.call(t.Context(), req, nil, nil)
		if (err == errProtocol) == (name == "no scripts") || c.edited {
			t.Errorf("%s: %v", name, err)
		}
		if name == "no scripts" {
			read := rendererpipe.Pipe{In: &sent}
			_, _, _ = read.Receive(1<<20, 1<<20) // the request
			if m, data, err := read.Receive(1<<20, 1<<20); err != nil || m.Type != "snapshot" || len(data) != 0 {
				t.Errorf("%s: %+v %q %v", name, m, data, err)
			}
		}
		resources.Close()
	}
}

func TestRendererBoundaryScriptAssets(t *testing.T) {
	const site = "https://site.example/"
	image := rendererpipe.Check{URL: site, Kind: int(client.Image)}
	large := make([]rendererpipe.Check, 5)
	for i := range large {
		large[i] = rendererpipe.Check{URL: site + strings.Repeat("x", 60000+i), Kind: image.Kind}
	}
	for _, bad := range [][]rendererpipe.Check{
		{image, image}, large, {{URL: site, Kind: int(client.Script)}},
		{{URL: site + "#fragment", Kind: image.Kind}}, {{URL: "https://account@site.example/", Kind: image.Kind}},
		{{URL: "/path", Kind: image.Kind}}, {{URL: "http://site.example/", Kind: image.Kind}},
	} {
		if _, err := scriptAssets(bad); err == nil {
			t.Errorf("accepted invalid declaration %.60v", bad)
		}
	}
}

func TestInheritReloadHints(t *testing.T) {
	const original = "https://example.invalid/page"
	origin, _ := url.Parse(original)
	key := strings.Repeat("0", 64)
	old := &child{origin: origin}
	old.inheritHints(nil, ipc.Request{Native: true}, content.Document{URL: origin, MediaType: "text/html", Body: []byte("page")})
	old.hints = memo.Hints{key: {1}}
	for _, tc := range []struct {
		action, target, body string
		want                 bool
	}{
		{"reload", original, "page", true},
		{"load", original, "page", false},
		{"reload", original, "changed", false},
		{"reload", original + "2", "page", false},
		{"reload", "https://other.invalid/page", "page", false},
	} {
		u, _ := url.Parse(tc.target)
		next := &child{origin: u}
		next.inheritHints(old, ipc.Request{Native: true, Action: tc.action}, content.Document{URL: u, MediaType: "text/html", Body: []byte(tc.body)})
		if got := len(next.hints[key]) != 0; got != tc.want {
			t.Fatalf("%+v: received hints %v", tc, got)
		}
	}
}

func TestCancelPendingRenderer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		open := worker.Open
		defer func() { worker.Open = open }()
		var sent idleRenderer
		in, out := io.Pipe()
		defer out.Close()
		worker.Open = func(worker.Kind) (*worker.Pipes, error) {
			// Delay the handshake until the navigation has been cancelled.
			return worker.NewPipes(&sent, in, http.NoBody), nil
		}
		tab := new(tab)
		tab.warmRenderers(t.Context(), initialRenderers)
		synctest.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		start := time.Now()
		c, err := tab.takeRenderer(ctx)
		if c != nil || err != context.Canceled || len(tab.launches) != 0 || !sent.closed || time.Since(start) != 0 {
			t.Fatalf("cancelled launch: child=%v, err=%v, closed=%v, delay=%v", c, err, sent.closed, time.Since(start))
		}
	})
}

func TestRendererDiagnostics(t *testing.T) {
	var first, other tab
	query := func(tab *tab) []byte {
		t.Helper()
		f, err := tab.handle(t.Context(), ipc.Request{Type: "rendererFailure"}, nil)
		if err != nil || f.h.Bytes != len(f.data) {
			t.Fatalf("diagnostics: %v, %v", f.h, err)
		}
		return f.data
	}
	log := strings.NewReader(strings.Repeat("a", 8192) + strings.Repeat("b", 128<<10))
	first.collectFailure(io.NopCloser(log))
	if log.Len() != 0 {
		t.Fatal("stderr was not fully drained")
	}
	first.collectFailure(io.NopCloser(strings.NewReader("")))
	var failure rendererFailure
	if err := json.Unmarshal(query(&first), &failure); err != nil || failure.Text != strings.Repeat("a", 8192) || failure.Date <= 0 {
		t.Fatalf("unexpected renderer diagnostics: %v, %d bytes", err, len(failure.Text))
	}
	if string(query(&other)) != "null" {
		t.Fatal("renderer diagnostics crossed tabs")
	}
}

func TestLocalResponseProgress(t *testing.T) {
	for mask := 0; mask < 16; mask++ {
		r := ipc.Request{Native: mask&1 != 0, Progress: mask&2 != 0, TraceAPIs: mask&4 != 0, LogResponses: mask&8 != 0}
		var out bytes.Buffer
		tab := tab{client: client.New()}
		tab.observeLoad(r, ipc.NewWriter(&out))
		if tab.client.LogResponses != (mask == 15) {
			t.Fatalf("unexpected capture for flags %04b", mask)
		}
		info := client.RequestInfo{}
		if tab.client.LogResponses {
			info.LocalResponse = &ipc.LocalResponse{Body: "excerpt"}
		}
		tab.client.OnRequest(info)
		if bytes.Contains(out.Bytes(), []byte("excerpt")) != (mask == 15) || len(tab.network) != 1 || tab.network[0].LocalResponse != nil {
			t.Fatalf("incorrect progress or Network entry for flags %04b", mask)
		}
	}
}

func TestDownloadApproval(t *testing.T) {
	serve := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		if r.URL.RawQuery == "page" {
			w.Header().Set("Content-Type", "text/html")
		}
		if r.URL.RawQuery == "long" {
			io.WriteString(w, "extra")
		}
		io.WriteString(w, "data")
	})
	a, b := httptest.NewServer(serve), httptest.NewServer(serve)
	defer a.Close()
	defer b.Close()
	for _, test := range []struct {
		name, url  string
		generation int
	}{
		{"same", a.URL + "/a.zip", 1},
		{"origin", b.URL + "/a.zip", 1},
		{"name", a.URL + "/other.zip", 1},
		{"size", a.URL + "/a.zip?long", 1},
		{"stale", a.URL + "/a.zip", 2},
		{"page", a.URL + "/a.zip?page", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			tab := &tab{client: client.New()}
			tab.session = session.NewRemote(tab.client, tab.prepare)
			var out bytes.Buffer
			w := ipc.NewWriter(&out)
			r := ipc.Request{URL: a.URL + "/a.zip", Generation: 1, RequestID: 1, Native: true, Initial: true}
			var offer client.DownloadOffer
			if err := tab.navigate(t.Context(), r, "load", w); !errors.As(err, &offer) {
				t.Fatalf("offer: %v", err)
			}
			r.Download, r.URL, r.Generation, r.RequestID = true, test.url, test.generation, 2
			err := tab.navigate(t.Context(), r, "load", w)
			if err == nil || (err == client.ErrDownloaded) != (test.name == "same") || (out.Len() > 0) != (test.name == "same") {
				t.Fatalf("approval: %v, wrote %d bytes", err, out.Len())
			}
			out.Reset()
			if err := tab.navigate(t.Context(), r, "load", w); err == nil || out.Len() != 0 {
				t.Fatal("reused offer")
			}
		})
	}
}

// Back and forward supply all local snapshots because the native app
// doesn't know which document the supervisor will select.
func TestLocalPageIsolation(t *testing.T) {
	prior := worker.Open
	defer func() { worker.Open = prior }()
	worker.Open = func(worker.Kind) (*worker.Pipes, error) { t.Fatal("unexpected worker"); return nil, io.ErrClosedPipe }
	req := ipc.Request{Type: "layout", Action: "back", Native: true, Width: 320, Scale: 1, Zoom: 1,
		Settings:   &ipc.Settings{UserAgent: "private-setting"},
		Favourites: &ipc.LibraryPage{Query: "private-favourite"},
		RSS:        &ipc.RSSPage{Selected: "private-feed"},
		History:    &ipc.LibraryPage{Query: "private-history"}}
	for _, address := range []string{"else:settings", "else:favourites", "else:history", "else:rss", "else:welcome", "https://example.invalid/"} {
		t.Run(address, func(t *testing.T) {
			u, _ := url.Parse(address)
			doc := &content.Document{URL: u, MediaType: "text/html"}
			resources := client.New().Resources(u)
			defer resources.Close()
			var in, out bytes.Buffer
			peer := rendererpipe.Pipe{In: &out, Out: &in}
			c := child{origin: u, pipe: rendererpipe.Pipe{In: &in, Out: &out}}
			for serial := uint64(1); serial <= 2; serial++ {
				if err := peer.Send(rendererpipe.Message{Type: "reply", Serial: serial, Event: &ipc.Event{Type: "error"}}, nil); err != nil {
					t.Fatal(err)
				}
				if _, _, err := c.call(t.Context(), req, doc, resources); err != nil {
					t.Fatal(err)
				}
				m, _, err := peer.Receive(rendererpipe.MaxHeader, 0)
				if err != nil {
					t.Fatal(err)
				}
				r := m.Request
				if (r.Settings != nil) != (serial == 1 && address == "else:settings") ||
					(r.Favourites != nil) != (serial == 1 && address == "else:favourites") ||
					(r.RSS != nil) != (serial == 1 && address == "else:rss") ||
					(r.History != nil) != (serial == 1 && address == "else:history") ||
					(m.ScriptAgent != "") != (serial == 1 && u.Scheme == "https") {
					t.Fatalf("wrong local data or script permission on command %d", serial)
				}
			}
		})
	}
}

func TestBuiltInPagesRejectBrokerRequests(t *testing.T) {
	u, _ := url.Parse("else:settings")
	resources := client.New().Resources(u)
	defer resources.Close()
	for _, kind := range []string{"script", "get", "prefetch"} {
		for _, serial := range []uint64{1, 2} {
			var in bytes.Buffer
			peer := rendererpipe.Pipe{Out: &in}
			msg := rendererpipe.Message{Type: kind, Serial: serial, Kind: int(client.Sheet)}
			var data []byte
			switch kind {
			case "script":
				data = []byte("{}")
			case "prefetch":
				msg.Checks = []rendererpipe.Check{{Kind: int(client.Sheet)}}
			}
			if err := peer.Send(msg, data); err != nil {
				t.Fatal(err)
			}
			c := child{origin: u, serial: serial - 1, resources: resources, pipe: rendererpipe.Pipe{In: &in, Out: io.Discard}}
			doc := &content.Document{URL: u, MediaType: "text/html"}
			if _, _, err := c.call(t.Context(), ipc.Request{Type: "layout"}, doc, resources); err != errProtocol {
				t.Fatalf("%s on command %d: %v", kind, serial, err)
			}
		}
	}
}

func TestLayoutCacheBudget(t *testing.T) {
	var cache layoutCache
	defer cache.clear()
	park := func(cache *layoutCache, size uint64) *idleRenderer {
		t.Helper()
		var reply bytes.Buffer
		pipe := rendererpipe.Pipe{Out: &reply}
		if err := pipe.Send(rendererpipe.Message{Type: "parked", Serial: 2, MemoryBytes: size}, nil); err != nil {
			t.Fatal(err)
		}
		sent := new(idleRenderer)
		remote := worker.NewPipes(sent, io.NopCloser(&reply), http.NoBody)
		c := &child{serial: 1, remote: remote, pipe: rendererpipe.Pipe{In: remote.Out, Out: remote.In}, remaining: client.MaxResourceBytes, pixels: rendererPixels}
		cache.save(t.Context(), c, &session.Snapshot{Page: &document.Page{Source: []byte("page")}})
		return sent
	}
	save := func(size uint64) *idleRenderer { return park(&cache, size) }
	first := save(layoutBudget / 2)
	second := save(layoutBudget / 2)
	if !first.closed || second.closed || len(cache.entries()) != 1 {
		t.Fatal("source bytes must count toward eviction")
	}
	if !save(layoutBudget+1).closed || second.closed {
		t.Fatal("oversized layout displaced a usable one")
	}
	for range maxSavedLayouts {
		save(1 << 20)
	}
	if !second.closed || len(cache.entries()) != maxSavedLayouts {
		t.Fatal("expected oldest renderer to close")
	}
	cache.clear()
	if len(cache.entries()) != 0 {
		t.Fatal("cache was not cleared")
	}
	var app Application
	a, b := layoutCache{pool: &app.layouts}, layoutCache{pool: &app.layouts}
	old := park(&a, layoutBudget/2)
	stale := a.entries()[0]
	active := park(&b, layoutBudget/2)
	if !old.closed || app.layouts.take(stale) || active.closed {
		t.Fatal("global eviction failed")
	}
	entry := b.entries()[0]
	if !app.layouts.take(entry) {
		t.Fatal("could not claim layout")
	}
	defer entry.renderer.close()
	left, right := park(&a, 1024), park(&b, 1024)
	a.clear()
	if !left.closed || right.closed {
		t.Fatal("tab close affected other tab")
	}
	app.Trim()
	if !right.closed || active.closed || app.layouts.bytes != 0 {
		t.Fatal("pressure must release only parked workers")
	}

	// Active tabs share the same allowance as displays and parked workers.
	parked := park(&a, 1024)
	pool := &app.layouts
	(&displayBind{pool: pool, epoch: pool.epoch}).store(make([]byte, 256))
	if pool.displayBytes != 256 {
		t.Fatal("missing display")
	}
	a.charge(layoutBudget / 2)
	b.charge(layoutBudget/2 - 1028)
	if parked.closed || pool.displayBytes != 0 || pool.bytes != 1028 {
		t.Fatal("expected only the display to be evicted")
	}
	b.charge(layoutBudget / 2)
	if !parked.closed || pool.bytes != 0 {
		t.Fatal("parked renderer survived pressure")
	}
	b.charge(layoutBudget)
	b.charge(layoutBudget)
	if !park(&a, 1).closed || pool.active != layoutBudget+layoutBudget/2 {
		t.Fatal("over-budget admission or duplicate charge")
	}
	a.charge(0)
	b.charge(0)
	if pool.active != 0 || park(&a, 1024).closed {
		t.Fatal("released capacity was not reusable")
	}
	a.clear()
	if got := (&child{remaining: client.MaxResourceBytes, pixels: rendererPixels}).layoutBytes(1, ^uint64(0)); got != layoutBudget+1 {
		t.Fatalf("unbounded worker report: %d", got)
	}

}

func TestSiteScriptHostMatching(t *testing.T) {
	r := ipc.Request{Native: true, DisableJavaScript: true, JavaScriptSites: map[string]bool{"docs.example.org": true, "xn--caf-dma.example": true}}
	for address, want := range map[string]bool{
		"https://Docs.Example.org.:8443/path?query": true,
		"https://example.org/":                      false,
		"https://sub.docs.example.org/":             false,
		"https://docs.example.org.other.invalid/":   false,
		"https://café.example/":                     true,
		"else:settings":                             false,
	} {
		u, err := url.Parse(address)
		if err != nil || scriptsDisabled(r, u) == want {
			t.Errorf("unexpected script permission for %s: want allowed=%v", address, want)
		}
	}
}

func TestSharedDisplayBudget(t *testing.T) {
	var p layoutPool
	// Simulate a parked renderer leaving just four bytes for shared lists.
	p.bytes = layoutBudget - 4
	a := displayBind{pool: &p}
	b := displayBind{pool: &p}
	b.key.document.URL[0] = 1
	a.store([]byte("old"))
	b.store([]byte("new"))
	if len(p.displays) != 1 || p.displays[0].key != b.key || p.bytes != layoutBudget-1 {
		t.Fatal("shared layout exceeded combined budget")
	}
	p.clearDisplays()
	b.store([]byte("late"))
	if p.bytes != layoutBudget-4 || len(p.displays) != 0 {
		t.Fatal("in-flight save survived clear")
	}
}

func TestSharedStyleEntry(t *testing.T) {
	p := layoutPool{bytes: layoutBudget - 12}
	bind := func(css string) *displayBind {
		d := &displayBind{pool: &p, digest: sha256.New()}
		d.add(css)
		return d
	}
	save := func(css string) {
		d := bind(css)
		if d.lookup(true) != nil {
			t.Fatal("different stylesheet matched")
		}
		d.add("img")
		d.lookup(false)
		d.styleBytes = 2
		d.store([]byte("cssnap"))
	}
	save("a")
	save("b")
	d := bind("a")
	if string(d.lookup(true)) != "cs" {
		t.Fatal("missing style prefix")
	}
	d.add("changed")
	if d.lookup(false) != nil {
		t.Fatal("different picture matched")
	}
	save("c")
	if len(p.displays) != 2 || p.bytes != layoutBudget || bind("b").lookup(true) != nil {
		t.Fatal("style hit did not protect the whole entry from eviction")
	}
	d = bind("a")
	d.lookup(true)
	d.add("img")
	if string(d.lookup(false)) != "snap" {
		t.Fatal("missing layout")
	}
	p.clearDisplays()
	if p.bytes != layoutBudget-12 || bind("a").lookup(true) != nil {
		t.Fatal("style data survived clear")
	}
}
