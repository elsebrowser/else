package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

// A foreign frame goes on running after it has loaded, wherever it is in the page.
func TestForeignFrameTurns(t *testing.T) {
	const address = "https://challenges.cloudflare.com/frame"
	const child = `<!doctype html><p>waiting</p><script>
 const say = text => parent.postMessage(text, "*");
 say("loaded");
 setTimeout(() => {
  document.querySelector("p").textContent = "done";
  fetch("/data", {method: "POST", body: "a"}).then(r => r.text()).then(text => say("fetched " + text));
 }, 200);
 const worker = new Worker(URL.createObjectURL(new Blob(["postMessage(1)"])));
 worker.onmessage = () => say("worker");
 let frames = 0;
 const step = () => { if (++frames < 5) requestAnimationFrame(step); else say("frames"); };
 requestAnimationFrame(step);
 onmessage = e => setTimeout(() => say("answered " + e.data), 100);
</script>`
	for name, place := range map[string]string{
		"page":     `host.append(frame);`,
		"shadow":   `host.attachShadow({mode: "closed"}).append(frame);`,
		"nested":   `const inner = document.createElement("div"); inner.attachShadow({mode: "closed"}).append(frame); host.attachShadow({mode: "open"}).append(inner);`,
		"inserted": `setTimeout(() => host.attachShadow({mode: "closed"}).append(frame), 100);`,
	} {
		t.Run(name, func(t *testing.T) {
			src := `const host = document.querySelector("div"), frame = document.createElement("iframe");
 frame.src = "` + address + `";
 onmessage = e => { console.log(e.data); if (e.data === "loaded") frame.contentWindow.postMessage("hello", "*"); };
 ` + place
			doc, err := html.Parse(strings.NewReader("<body><div></div>"))
			if err != nil {
				t.Fatal(err)
			}
			var said []string
			s, err := Start(t.Context(), protocol.Inline([]string{src}), doc,
				protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 8},
				func(err error) { t.Error(err) }, func(n protocol.Note) { said = append(said, n.Text) },
				func(q protocol.FetchRequest) *content.FetchResponse {
					if q.URL == address {
						return &content.FetchResponse{URL: q.URL, Status: 200, Body: []byte(child)}
					}
					return &content.FetchResponse{URL: q.URL, Status: 200, Body: []byte("ok")}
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
			slices.Sort(said)
			if got := strings.Join(said, ","); got != "answered hello,fetched ok,frames,loaded,worker" {
				t.Error(got)
			}
			for _, link := range s.dom.challenges {
				if !strings.Contains(link.markup, "<p>done</p>") {
					t.Error(link.markup)
				}
			}
		})
	}
}

// A frame whose policy stops its scripts says which part of the policy did.
func TestForeignFramePolicy(t *testing.T) {
	for policy, want := range map[string]string{
		"default-src 'none'":                    "doesn't allow scripts",
		"sandbox allow-same-origin":             "sandbox",
		"require-trusted-types-for 'script'":    "",
		"sandbox allow-scripts; img-src 'none'": "",
	} {
		doc, err := html.Parse(strings.NewReader(`<body><iframe src="https://challenges.cloudflare.com/frame"></iframe><script></script>`))
		if err != nil {
			t.Fatal(err)
		}
		var errs []string
		if _, err := Start(t.Context(), protocol.Inline([]string{"1"}), doc,
			protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 8},
			func(err error) { errs = append(errs, err.Error()) }, nil,
			func(q protocol.FetchRequest) *content.FetchResponse {
				return &content.FetchResponse{URL: q.URL, Status: 200, Headers: [][2]string{{"Content-Security-Policy", policy}}, Body: []byte("<script>1</script>")}
			}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(errs, "|"); (got == "") != (want == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q", policy, got)
		}
	}
}

// A nonce authorizes the parser script. The frame's own policy then governs
// values it can write, independently of the embedding page.
func TestForeignFrameTrustedTypes(t *testing.T) {
	const policy = "script-src 'nonce-abc' 'unsafe-eval'; require-trusted-types-for 'script'; trusted-types widget default"
	const child = `<body><script nonce="abc">
 const p = trustedTypes.createPolicy("widget", {createHTML: s => s, createScript: s => s, createScriptURL: s => s});
 const script = document.createElement("script");
 for (const attempt of [
    () => trustedTypes.createPolicy("Widget", {}),
    () => trustedTypes.createPolicy("widget", {}),
    () => document.body.innerHTML = "<b>bad</b>",
    () => document.body.innerHTML = Object.create(TrustedHTML.prototype),
    () => script.src = p.createHTML("/bad"),
    () => script.setAttributeNS(null, "src", "/bad"),
    () => script.text = "bad",
    () => eval("1"),
    () => (() => {}).constructor("return 1"),
    () => new Worker("/bad")
 ]) {
    try { attempt(); throw Error("accepted " + attempt); }
    catch (e) { if (!(e instanceof TypeError)) throw e; }
 }
 const html = p.createHTML("<b>ready</b>");
 html.toString = () => "wrong";
 document.body.innerHTML = html;
 script.src = p.createScriptURL("/ok");
 if (!trustedTypes.isHTML(html) || !script.src.endsWith("/ok")) throw Error("wrong type");
 const result = new Function(p.createScript("return 42"))();
 trustedTypes.createPolicy("default", {createHTML: (s, type, sink) => type + " " + sink + " " + s});
 const el = document.createElement("div");
 el.innerHTML = "converted";
 console.log(document.body.textContent + " " + result + " " + eval(p.createScript("6*7")) + " " + el.textContent);
</script>`
	doc, err := html.Parse(strings.NewReader(`<body><iframe src="https://challenges.cloudflare.com/frame"></iframe><script></script>`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	_, err = Start(t.Context(), protocol.Inline([]string{"1"}), doc,
		protocol.Window{URL: "https://example.org/", FetchLimit: 8},
		func(err error) { t.Error(err) }, func(n protocol.Note) { got = append(got, n.Text) },
		func(q protocol.FetchRequest) *content.FetchResponse {
			return &content.FetchResponse{URL: q.URL, Status: 200, Headers: [][2]string{{"Content-Security-Policy", policy}}, Body: []byte(child)}
		})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "|") != "ready 42 42 TrustedHTML Element innerHTML converted" {
		t.Error(got)
	}
}

func TestConfiguredChallengeFrame(t *testing.T) {
	for _, tc := range []struct {
		hosts   []string
		host    string
		allowed bool
	}{
		{nil, "ct.captcha-delivery.com", true},
		{[]string{}, "ct.captcha-delivery.com", false},
		{[]string{"verify.example.org"}, "verify.example.org", true},
		{[]string{"verify.example.org"}, "challenges.cloudflare.com", false},
	} {
		origin := "https://" + tc.host
		address := origin + "/frame?token=private"
		doc, err := html.Parse(strings.NewReader(`<body><iframe src="` + address + `"></iframe>`))
		if err != nil {
			t.Fatal(err)
		}
		loaded := false
		var warnings []string
		_, err = Start(t.Context(), protocol.Inline([]string{`if (document.querySelector("iframe").contentDocument) throw Error("foreign DOM exposed")`}), doc,
			protocol.Window{URL: "https://www.reuters.com/", Base: "https://www.reuters.com/", ChallengeHosts: tc.hosts, FetchLimit: 8},
			func(err error) { t.Error(err) }, func(n protocol.Note) {
				if n.Level == "warn" {
					warnings = append(warnings, n.Text)
				}
			}, func(q protocol.FetchRequest) *content.FetchResponse {
				if q.URL != address || q.Frame != "document" {
					t.Error(q)
				}
				loaded = true
				return &content.FetchResponse{URL: address, Status: 200, Body: []byte("<script>1</script>")}
			})
		if !tc.allowed {
			want := "[Else] Cross-origin frame blocked. " + origin + " is outside the iframe allow list (Settings → Additional rules)."
			if !slices.Equal(warnings, []string{want}) {
				t.Errorf("unexpected warnings: %q", warnings)
			}
		}
		if err != nil || loaded != tc.allowed {
			t.Errorf("%v %s: loaded=%t err=%v", tc.hosts, address, loaded, err)
		}
	}
}

func TestChallengeFrameExternalScript(t *testing.T) {
	const frame = "https://geo.captcha-delivery.com/interstitial/"
	const script = "https://ct.captcha-delivery.com/device.js"
	for _, tc := range []struct {
		name      string
		hosts     []string
		policy    string
		final     string
		load, run bool
	}{
		{"defaults", nil, "", script, true, true},
		{"removed", []string{"geo.captcha-delivery.com"}, "", script, false, false},
		{"CSP", nil, "script-src 'self'", script, false, false},
		{"redirect", nil, "", frame + "other.js", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := html.Parse(strings.NewReader(`<body><iframe src="` + frame + `"></iframe>`))
			if err != nil {
				t.Fatal(err)
			}
			var loaded, ran, blocked bool
			_, err = Start(t.Context(), protocol.Inline([]string{"1"}), doc,
				protocol.Window{URL: "https://www.reuters.com/", Base: "https://www.reuters.com/", ChallengeHosts: tc.hosts, FetchLimit: 8},
				func(err error) {
					if err.Error() == "the page's security policy allows none of them" {
						blocked = true
					} else {
						t.Error(err)
					}
				}, func(n protocol.Note) {
					if n.Text == "frame script ran" {
						ran = true
					}
				},
				func(q protocol.FetchRequest) *content.FetchResponse {
					switch q.URL {
					case frame:
						return &content.FetchResponse{URL: frame, Status: 200, Headers: [][2]string{{"Content-Security-Policy", tc.policy}}, Body: []byte(`<script src="` + script + `"></script>`)}
					case script:
						loaded = true
						if q.Frame != frame || !q.Classic || q.Module || q.Credentials != "omit" {
							t.Errorf("wrong script request: %+v", q)
						}
						return &content.FetchResponse{URL: tc.final, Status: 200, Body: []byte(`console.log("frame script ran")`)}
					default:
						t.Errorf("unexpected request %s", q.URL)
						return nil
					}
				})
			if blocked != (tc.policy != "") {
				t.Errorf("unexpected CSP result: blocked=%t", blocked)
			}
			if err != nil || loaded != tc.load || ran != tc.run {
				t.Errorf("loaded=%t ran=%t err=%v", loaded, ran, err)
			}
		})
	}
}
