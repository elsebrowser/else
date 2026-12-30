package runner

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/script/launch"
	"github.com/elsebrowser/else/internal/script/prepare"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

var ErrPolicy = prepare.ErrPolicy

type replayExtraTimeKey struct{}

// WithReplayExtraTime extends the script timer for one offline diagnostic.
// The enclosing page and resource deadlines still apply.
func WithReplayExtraTime(ctx context.Context, extra time.Duration) context.Context {
	return context.WithValue(ctx, replayExtraTimeKey{}, extra)
}

func workerAllowances(ctx context.Context) (initial, grants time.Duration) {
	initial, grants = StartupAllowance, 30*time.Second-StartupAllowance
	extra, _ := ctx.Value(replayExtraTimeKey{}).(time.Duration)
	return initial + min(max(extra, 0), client.ResourceTimeout), grants
}

// Page runs the CLI worker after parsing, before layout.
func Page(ctx context.Context, root *html.Node, window protocol.Window, resources *client.Resources, base *url.URL, report func(error)) error {
	window.ChallengeHosts = resources.ChallengeHosts
	return prepare.Page(ctx, root, window, resources, base, func(text string) {
		if report != nil {
			report(errors.New("script " + text))
		}
	}, func(loading context.Context, window protocol.Window, scripts []protocol.Script, sourceBytes int64) error {
		return broker(loading, resources, base, sourceBytes, 0, func(ctx context.Context, fetch protocol.Fetch) error {
			path, err := os.Executable()
			if err != nil {
				return err
			}
			modules := slices.ContainsFunc(scripts, func(s protocol.Script) bool { return s.Module })
			cmd, err := launch.Command(ctx, filepath.Join(filepath.Dir(path), "else-js"), modules)
			if err != nil {
				return err
			}
			return execute(ctx, root, scripts, cmd, window, report, fetch)
		})
	})
}

// The supervisor and CLI share deadlines and network policy. If
// network is set it is the longest to wait for fetches in all.
func broker(parent context.Context, resources *client.Resources, base *url.URL, sourceBytes int64, network time.Duration, run func(context.Context, protocol.Fetch) error) error {
	remaining := client.MaxResourceBytes - sourceBytes
	// Keep the page deadline active throughout. Only the time spent in
	// the browser's HTTP call is excluded from the worker allowance.
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	// Replay diagnostics leave the normal grants for added scripts and modules intact.
	remainingTime, grants := workerAllowances(ctx)
	if network != 0 {
		remainingTime = eventScript
	}
	loaded := map[string]bool{}
	// grant adds time for a script the first time that it is fetched.
	grant := func(doc *content.Document, longer time.Duration) {
		if key := doc.URL.String(); !loaded[key] {
			loaded[key] = true
			longer = min(grants, longer)
			remainingTime += longer
			grants -= longer
		}
	}
	expire := func() { cancel(context.DeadlineExceeded) }
	start := time.Now()
	timer := time.AfterFunc(remainingTime, expire)
	defer timer.Stop()
	fetch := func(request protocol.FetchRequest) *content.FetchResponse {
		if !timer.Stop() {
			return nil
		}
		remainingTime -= time.Since(start)
		if remainingTime <= 0 {
			expire()
			return nil
		}
		loading := ctx
		if start := time.Now(); network != 0 {
			var stop context.CancelFunc
			loading, stop = context.WithDeadline(ctx, start.Add(network))
			defer func() {
				stop()
				if network -= time.Since(start); network == 0 {
					network = -1
				}
			}()
		}
		if request.TimeoutMS != 0 {
			var stop context.CancelFunc
			loading, stop = context.WithTimeout(loading, time.Duration(request.TimeoutMS)*time.Millisecond)
			defer stop()
		}
		var response *content.FetchResponse
		upgrade := resources.Policies.Upgrade()
		u := upgrade.Resolve(base, request.URL)
		if b := request.Batch; b != nil {
			reads := make([]client.Read, len(b.Reads))
			for i, q := range b.Reads {
				reads[i] = client.Read{Method: q.Method, URL: upgrade.Resolve(base, q.URL), Headers: q.Headers, Credentials: q.Credentials, Timeout: time.Duration(q.TimeoutMS) * time.Millisecond}
			}
			resources.ReadTogether(loading, reads, func(i int, resp *content.FetchResponse, took time.Duration) {
				b.Results = append(b.Results, protocol.ReadResult{Index: i, Response: resp, ElapsedMS: took.Milliseconds()})
			})
		} else if request.Frame == "document" {
			if doc := resources.ChallengeDocument(loading, u); doc != nil {
				response = scriptResponse(doc)
			}
		} else if request.Frame != "" {
			resources.WithChallenge(request.Frame, func(child *client.Resources) {
				if request.FrameSheet {
					if doc := child.Load(loading, u, client.Sheet); doc != nil {
						response = scriptResponse(doc)
					}
				} else if request.Classic || request.Module {
					kind := client.Script
					if request.Module {
						kind = client.Module
					}
					if doc := child.Load(loading, u, kind); doc != nil {
						response = scriptResponse(doc)
					}
				} else {
					response = child.Send(loading, request.Method, u, request.Headers, request.Body)
				}
			})
		} else if request.Cookie != "" {
			value := resources.DocumentCookie(request.Cookie == "set", string(request.Body))
			response = &content.FetchResponse{Body: []byte(value)}
		} else if request.Font {
			// As when the page is drawn, a font that a script asks for has to be
			// from the page's own origin.
			if doc := resources.LoadScriptAsset(loading, u, client.Font, 0); doc != nil {
				response = scriptResponse(doc)
			}
		} else if request.Classic {
			if doc := resources.Load(loading, u, client.Script); doc != nil && int64(len(doc.Body)) <= remaining {
				remaining -= int64(len(doc.Body))
				grant(doc, sourceTime(int64(len(doc.Body))))
				response = scriptResponse(doc)
			}
		} else if request.Module {
			if len(request.Imports) > 0 {
				queue := []client.Transfer{{URL: u, Kind: client.Module}}
				for _, raw := range request.Imports {
					queue = append(queue, client.Transfer{URL: upgrade.Resolve(base, raw), Kind: client.Module})
				}
				resources.Prefetch(loading, queue)
			}
			if doc := resources.Load(loading, u, client.Module); doc != nil {
				grant(doc, 100*time.Millisecond)
				response = scriptResponse(doc)
			}
		} else {
			response = resources.SendWithCredentials(loading, request.Method, u, request.Headers, request.Body, request.Credentials)
		}
		start = time.Now()
		timer.Reset(remainingTime)
		return response
	}
	return run(ctx, fetch)
}

// scriptResponse has the policy of a script too, which counts if it starts a worker.
func scriptResponse(doc *content.Document) *content.FetchResponse {
	r := &content.FetchResponse{URL: doc.URL.String(), Status: 200, Body: doc.Body}
	for _, policy := range doc.Policies {
		r.Headers = append(r.Headers, [2]string{"Content-Security-Policy", policy})
	}
	return r
}

// StartupAllowance is what a page's scripts have as it loads, within the thirty
// seconds that it has in all. A small page can have a lot of work to do.
// Tests shorten it for a script that never ends.
var StartupAllowance = 10 * time.Second

// sourceTime is two seconds for each MiB.
func sourceTime(sourceBytes int64) time.Duration {
	return time.Duration(sourceBytes) * 2 * time.Second / (1 << 20)
}
