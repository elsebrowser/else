package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"os/exec"
	"time"
)

type documentResponse struct {
	RequestID string
	Response  struct {
		URL    string
		Status int
	}
}

// Chrome's DevTools pipe carries NUL-delimited JSON on child FDs 3 and 4.
// Wait for one command at a time while servicing paused HAR requests asynchronously.
type pipe struct {
	har          *harPage
	misses       int
	scriptMisses int
	documents    map[string]documentResponse
	in           *bufio.Reader
	out          *os.File
	session      string
	loaded       map[string]bool
	paused       map[int]pausedPage // by the ID of the command that asks for the body
	id           int
}

type header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// pausedPage is a live response held until its doctype has been checked.
type pausedPage struct {
	id                 string
	ResponseStatusCode int
	ResponseHeaders    []header
}

type params map[string]any

func (p *pipe) read(id int, loader string, dst any) error {
	for {
		raw, err := p.in.ReadBytes(0)
		if err != nil {
			return fmt.Errorf("Chrome pipe: %w", err)
		}
		var m struct {
			ID                int
			Method, SessionID string
			Params            struct {
				Name, LoaderID, Type, ResourceType string
				Request                            struct{ URL, Method string }
				documentResponse
				pausedPage
			}
			Error  *struct{ Message string }
			Result json.RawMessage
		}
		if err = json.Unmarshal(raw[:len(raw)-1], &m); err != nil {
			return err
		}
		if p.har != nil && m.SessionID == p.session && m.Method == "Page.javascriptDialogOpening" {
			// Unattended captures cannot answer page prompts. Never accept a dialog.
			if err := p.send("Page.handleJavaScriptDialog", params{"accept": false}); err != nil {
				return err
			}
			continue
		}
		if p.har != nil && m.Method == "Fetch.requestPaused" && m.SessionID == p.session {
			if m.Params.Request.Method != "GET" {
				p.misses++
				if err := p.send("Fetch.failRequest", params{"requestId": m.Params.RequestID, "errorReason": "BlockedByClient"}); err != nil {
					return err
				}
				continue
			}
			if err := p.fulfil(m.Params.RequestID, m.Params.Request.URL, m.Params.ResourceType); err != nil {
				return err
			}
			continue
		}
		if p.har == nil && m.Method == "Fetch.requestPaused" && m.SessionID == p.session {
			page := m.Params.pausedPage
			page.id = m.Params.RequestID
			if page.ResponseStatusCode != 200 {
				// Redirects and failures have no page to change.
				if err := p.send("Fetch.continueRequest", params{"requestId": page.id}); err != nil {
					return err
				}
				continue
			}
			if err := p.send("Fetch.getResponseBody", params{"requestId": page.id}); err != nil {
				return err
			}
			if p.paused == nil {
				p.paused = make(map[int]pausedPage)
			}
			p.paused[p.id] = page
			continue
		}
		if page, ok := p.paused[m.ID]; ok && m.ID != 0 {
			delete(p.paused, m.ID)
			if m.Error != nil {
				return fmt.Errorf("reading page: %s", m.Error.Message)
			}
			if err := p.addDoctype(page, m.Result); err != nil {
				return err
			}
			continue
		}
		if m.Method == "Network.responseReceived" && m.SessionID == p.session && m.Params.Type == "Document" {
			if p.documents == nil {
				p.documents = make(map[string]documentResponse)
			}
			p.documents[m.Params.LoaderID] = m.Params.documentResponse
		}
		if m.Method == "Page.lifecycleEvent" && m.SessionID == p.session && m.Params.Name == "load" {
			if p.loaded == nil {
				p.loaded = make(map[string]bool)
			}
			p.loaded[m.Params.LoaderID] = true
			if loader != "" && loader == m.Params.LoaderID {
				return nil
			}
		}
		if id == 0 || m.ID != id {
			continue
		}
		if m.Error != nil {
			return fmt.Errorf("%s", m.Error.Message)
		}
		if dst == nil {
			return nil
		}
		return json.Unmarshal(m.Result, dst)
	}
}

func (p *pipe) call(method string, args params, dst any) error {
	if err := p.send(method, args); err != nil {
		return err
	}
	return p.read(p.id, "", dst)
}

func (p *pipe) send(method string, args params) error {
	p.id++
	msg := params{"id": p.id, "method": method}
	if args != nil {
		msg["params"] = args
	}
	if p.session != "" {
		msg["sessionId"] = p.session
	}
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if _, err = p.out.Write(append(b, 0)); err != nil {
		return err
	}
	return nil
}

func chrome(ctx context.Context, executable, address string, size image.Point, scale int, info *capture) (*replayImage, error) {
	profile, err := os.MkdirTemp("", "else-compare-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(profile)
	input, send, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer input.Close()
	defer send.Close()
	receive, output, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer receive.Close()
	defer output.Close()
	args := []string{
		"--headless", "--no-first-run", "--no-default-browser-check",
		"--disable-background-networking", "--disable-extensions", "--disable-sync",
		"--hide-scrollbars", "--remote-debugging-pipe", "--user-data-dir=" + profile}
	if info.har != nil {
		args = append(args, "--host-resolver-rules=MAP * ~NOTFOUND")
		if !info.Scripted {
			args = append(args, "--no-proxy-server")
		}
	}
	if info.Scripted {
		if info.har == nil {
			return nil, fmt.Errorf("scripted Chrome requires offline responses")
		}
		args = append(args, "--disable-quic", "--force-webrtc-ip-handling-policy=disable_non_proxied_udp", "--proxy-server=http://offline.invalid:1", "--proxy-bypass-list=<-loopback>")
	}
	cmd := exec.CommandContext(ctx, executable, append(args, "about:blank")...)
	// Keep Chrome diagnostics off the report and avoid mixing them with page data.
	if os.Getenv("SITECOMPARE_DEBUG") != "" {
		cmd.Stderr = os.Stderr
	}
	cmd.ExtraFiles = []*os.File{input, output}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	input.Close()
	output.Close()
	defer func() {
		send.Close()
		timer := time.AfterFunc(2*time.Second, func() { cmd.Process.Kill() })
		cmd.Wait()
		timer.Stop()
	}()
	// Bound reads even if a child process retains the descriptor.
	stop := context.AfterFunc(ctx, func() { receive.Close() })
	defer stop()
	p := pipe{har: info.har, in: bufio.NewReader(receive), out: send}
	var version struct{ Product string }
	if err = p.call("Browser.getVersion", nil, &version); err != nil {
		return nil, fmt.Errorf("starting Chrome (try -chrome or SITECOMPARE_DEBUG=1): %w", err)
	}
	info.Version = version.Product
	var target struct{ TargetID, SessionID string }
	if err = p.call("Target.createTarget", params{"url": "about:blank"}, &target); err != nil {
		return nil, err
	}
	if err = p.call("Target.attachToTarget", params{"targetId": target.TargetID, "flatten": true}, &target); err != nil {
		return nil, err
	}
	p.session = target.SessionID
	for _, step := range []struct {
		method string
		args   params
	}{
		{"Page.enable", nil},
		{"Page.setLifecycleEventsEnabled", params{"enabled": true}},
		{"Network.enable", nil},
		{"Emulation.setScriptExecutionDisabled", params{"value": !info.Scripted}},
		{"Emulation.setDeviceMetricsOverride", params{"width": size.X, "height": size.Y, "screenWidth": size.X, "screenHeight": size.Y, "deviceScaleFactor": scale, "mobile": false}},
	} {
		if err = p.call(step.method, step.args, nil); err != nil {
			return nil, fmt.Errorf("%s: %w", step.method, err)
		}
	}
	pattern := params{"urlPattern": "*", "requestStage": "Request"}
	if p.har == nil {
		pattern = params{"urlPattern": "*", "resourceType": "Document", "requestStage": "Response"}
	}
	if err = p.call("Fetch.enable", params{"patterns": []params{pattern}}, nil); err != nil {
		return nil, err
	}
	var nav struct{ LoaderID, ErrorText string }
	if err = p.call("Page.navigate", params{"url": address}, &nav); err != nil {
		return nil, err
	}
	if nav.ErrorText != "" || nav.LoaderID == "" {
		return nil, fmt.Errorf("navigation failed: %s", nav.ErrorText)
	}
	if !p.loaded[nav.LoaderID] {
		if err = p.read(0, nav.LoaderID, nil); err != nil {
			return nil, err
		}
	}
	doc := p.documents[nav.LoaderID]
	info.FinalURL = doc.Response.URL
	if doc.Response.Status >= 400 {
		return nil, fmt.Errorf("Chrome received HTTP %d", doc.Response.Status)
	}
	var body struct {
		Body          string
		Base64Encoded bool
	}
	if p.call("Network.getResponseBody", params{"requestId": doc.RequestID}, &body) == nil {
		b := []byte(body.Body)
		if body.Base64Encoded {
			b, err = base64.StdEncoding.DecodeString(body.Body)
		}
		if err == nil {
			info.HTML = digest(b)
		}
	}
	// The load event can precede font display. Flush style and wait for
	// the current font set before measuring or capturing. The viewport timeout bounds the wait.
	var ready struct {
		ExceptionDetails json.RawMessage
		Result           struct{ ClassName string }
	}
	expression := "document.documentElement.getBoundingClientRect(); document.fonts.ready"
	if info.Scripted {
		// Let deferred startup work schedule layout before checking web fonts.
		expression = "new Promise(resolve=>setTimeout(resolve,500)).then(()=>{document.documentElement.getBoundingClientRect();return document.fonts.ready})"
	}
	if err = p.call("Runtime.evaluate", params{"expression": expression, "awaitPromise": true}, &ready); err != nil {
		return nil, fmt.Errorf("waiting for Chrome fonts: %w", err)
	}
	if len(ready.ExceptionDetails) > 0 || ready.Result.ClassName != "FontFaceSet" {
		return nil, fmt.Errorf("Chrome font readiness failed (%s)", ready.Result.ClassName)
	}
	var metrics struct{ CSSContentSize struct{ Height float64 } }
	if err = p.call("Page.getLayoutMetrics", nil, &metrics); err != nil {
		return nil, err
	}
	info.Height = int(metrics.CSSContentSize.Height)
	// Box inspection needs no pixels. Full-page capture already saves the
	// top viewport as its first screen.
	wantViewport := info.boxes == nil && info.screens == ""
	if wantViewport || info.screens != "" {
		if err = p.holdStill(); err != nil {
			return nil, err
		}
	}
	var screenshot struct{ Data []byte }
	if wantViewport {
		if err = p.call("Page.captureScreenshot", params{"format": "png"}, &screenshot); err != nil {
			return nil, err
		}
	}
	if info.metrics != nil {
		*info.metrics, err = p.textSamples()
		if err != nil {
			return nil, err
		}
	}
	if info.boxes != nil {
		if *info.boxes, err = p.boxes(); err != nil {
			return nil, err
		}
	}
	if info.screens != "" {
		if err = p.saveScreens(info.screens, size.Y); err != nil {
			return nil, err
		}
	}
	info.ScriptMisses = p.scriptMisses
	if p.har != nil && p.misses > 0 {
		info.Failures = append(info.Failures, fmt.Sprintf("%d unavailable archived resources", p.misses))
	}
	p.session = ""
	// Ask the browser to exit before removing its temporary profile.
	_ = p.call("Browser.close", nil, nil)
	if !wantViewport {
		return nil, nil
	}
	return decodeScreenshot(screenshot.Data)
}

// holdStill holds every video at its first frame, ends every animation that
// has an end and holds the others at their start, which is what ours shows. One
// that plays by itself would be at a different point in each picture.
func (p *pipe) holdStill() error {
	const stop = `for (const v of document.querySelectorAll('video')) {
	v.pause();
	if (v.currentTime > 0) v.currentTime = 0;
}
for (const a of document.getAnimations()) {
	if (a.timeline !== document.timeline || a.playState !== 'running') continue;
	const {delay, endTime} = a.effect.getComputedTiming();
	if (endTime <= 60000) {
		a.finish();
	} else {
		a.pause();
		a.currentTime = Math.max(delay, 0);
	}
}`
	var data struct{ ExceptionDetails json.RawMessage }
	if err := p.call("Runtime.evaluate", params{"expression": stop}, &data); err != nil {
		return err
	}
	if data.ExceptionDetails != nil {
		return fmt.Errorf("Chrome could not hold the page still: %s", data.ExceptionDetails)
	}
	return nil
}
