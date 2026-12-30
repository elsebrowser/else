// Command elserecord fetches a page once with the Else engine alone and saves
// its responses for offline replay, beside a results.json that -score, -full
// and -boxes read. No Chrome is started. Build it into bin/test/sites/, beside else-media,
// so that ICO, GIF and AVIF pictures are fetched and kept.
// Usage: elserecord OUT-DIR URL ...
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/network/snapshot"
	"github.com/elsebrowser/else/internal/render/graphics"
	"github.com/elsebrowser/else/internal/render/media"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type row struct {
	Snapshot, Replay, Captured, URL string
	Width, Height, Scale            int
	Unscored                        string
	Else                            struct {
		FinalURL string
		Height   int
		Failures []string
	}
}

func main() {
	defer media.Install()()
	if !media.Ready() {
		fmt.Fprintln(os.Stderr, "Stopped: the media helper is not ready, so some pictures would be saved empty. "+media.Report())
		os.Exit(1)
	}
	dir := os.Args[1]
	check(os.MkdirAll(dir, 0o755))
	var rows []row
	n := 0
	for _, address := range os.Args[2:] {
		for _, size := range [][2]int{{390, 844}, {1280, 900}} {
			n++
			r := row{Snapshot: fmt.Sprintf("%02d-%dx%d-responses.zip", n, size[0], size[1]), Replay: "Else capture", Captured: time.Now().UTC().Format(time.RFC3339), URL: address, Width: size[0], Height: size[1], Scale: 1, Unscored: "no Chrome picture yet"}
			s := snapshot.Record()
			c := client.New()
			c.WrapTransport = s.Wrap
			c.DisableDomainBlocking = true
			c.OnRequest = func(req client.RequestInfo) {
				if req.Error != "" {
					r.Else.Failures = append(r.Else.Failures, req.Kind+" · "+req.Error+" · "+req.URL)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			session := session.New(c)
			session.SetViewport(size[0], size[1])
			check(session.Open(ctx, address))
			page := session.Page()
			autofocus(page.DOM) // as Chrome and the scorer do, so what a focused field asks for is recorded
			display := graphics.Display{Width: size[0], Height: size[1], Density: 1}
			prepared, finish, _, err := graphics.PrepareStaged(ctx, c, page, display, false)
			check(err)
			if finish != nil {
				finish(ctx)
			}
			list, err := prepared.LayoutViewport(size[0], size[1], 1)
			check(err)
			cancel()
			r.Else.FinalURL, r.Else.Height = page.URL.String(), list.Bounds.Dy()
			data, err := s.Finish()
			check(err)
			check(os.WriteFile(filepath.Join(dir, r.Snapshot), data, 0o644))
			fmt.Println(r.Snapshot, address, r.Else.FinalURL, "height", r.Else.Height, "failures", len(r.Else.Failures))
			rows = append(rows, r)
		}
	}
	out, _ := json.MarshalIndent(rows, "", " ")
	check(os.WriteFile(filepath.Join(dir, "results.json"), out, 0o644))
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// autofocus gives the focus to the first control that asks for it when the
// page loads. It matches the function of the same name in test/cmd/sitecompare.
func autofocus(root *html.Node) {
	for n := range root.Descendants() {
		if _, asks := state.Attr(n, "autofocus"); !asks || n.Type != html.ElementNode {
			continue
		}
		switch n.DataAtom {
		case atom.Input, atom.Textarea, atom.Select, atom.Button:
		default:
			continue
		}
		kind, _ := state.Attr(n, "type")
		if _, off := state.Attr(n, "disabled"); off || strings.EqualFold(kind, "hidden") {
			continue
		}
		n.Attr = append(n.Attr, html.Attribute{Key: state.FocusMark, Val: "visible"})
		for up := n; up != nil && up.Type == html.ElementNode; up = up.Parent {
			up.Attr = append(up.Attr, html.Attribute{Key: state.FocusWithinMark})
		}
		return
	}
}
