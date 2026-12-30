package main

import (
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
)

func TestNativeForms(t *testing.T) {
	for _, method := range []string{"GET", "POST"} {
		t.Run(method, func(t *testing.T) {
			requests := make(chan string, 4)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				if r.URL.Path == "/submit" {
					body, _ := io.ReadAll(r.Body)
					requests <- r.Method + " " + r.URL.RawQuery + " " + string(body) + " " + r.Header.Get("Content-Type")
					fmt.Fprint(w, "<p>Result</p>")
					return
				}
				fmt.Fprintf(w, `<form action="/submit?old=1" method="%s"><label for="q">Search</label><input required name=q id=q style="font:18px sans-serif">
    <input type=hidden name=k value=y><select name=s><option disabled>No<option value="1">Yes</select>
    <input type=password form=unowned value="secret"><button>Send</button></form>
    <form action="javascript:bad()"><input type=checkbox checked></form>`, method)
			}))
			defer srv.Close()
			e := newTab(t)

			r := request{Type: "layout", RequestID: 1, Generation: 1, Native: true, URL: srv.URL, Scale: 1, Width: 400}
			h := e.exchange(r).header
			if len(h.Forms) != 2 || len(h.Controls) != 6 || h.Forms[1].Action != "" {
				t.Fatalf("forms: %+v", h)
			}
			c := h.Controls
			if s := c[0].TextStyle; s == nil || !s.Native || s.Size != 18 {
				t.Fatalf("native search field: %+v", s)
			}
			if c[0].Label != "Search" || !c[0].Required || !c[1].Bounds.Empty() || c[2].Selected != 1 || c[3].Value != "" || c[4].Kind != "submit" || c[5].Form != 2 || !c[5].Checked {
				t.Fatal(c)
			}
			for _, i := range []int{0, 2, 3, 4, 5} {
				if c[i].Bounds.Empty() {
					t.Fatal("missing native box", c[i])
				}
			}
			r.Generation++
			r.URL = h.Forms[0].Action
			r.Submission = &submission{Form: 1, Fields: []forms.Field{{Name: "q", Value: "A & é\nB"}, {Name: "q", Value: "2"}}}
			if h = e.exchange(r).header; h.Type != "layout" {
				t.Fatal(h)
			}
			encoded := "q=A+%26+%C3%A9%0D%0AB&q=2"
			want := "GET " + encoded + "  "
			if method == "POST" {
				want = "POST old=1 " + encoded + " application/x-www-form-urlencoded"
			}
			if got := <-requests; got != want {
				t.Fatalf("got %q want %q", got, want)
			}
			r.Width = 560
			if h = e.exchange(r).header; h.Type != "layout" || len(requests) != 0 {
				t.Fatal("replayed submission")
			}
		})
	}
}

// make test-mac builds the Swift smoke binary and app before running this.
func TestMacFormNavigation(t *testing.T) {
	if os.Getenv("ELSE_MAC_TEST") != "1" {
		t.Skip("requires the native app")
	}
	var styles, results, posts, uploads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/style.css" {
			styles.Add(1)
			w.Header().Set("Content-Type", "text/css")
			w.Header().Set("Cache-Control", "max-age=3600")
			io.WriteString(w, "form {padding:10px}")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/upload-form":
			io.WriteString(w, `<title>Files</title><form action=/upload method=post enctype=multipart/form-data>
            <input type=file multiple name=f><button>Upload</button><button formaction=/slow>Slow</button></form>`)
		case "/slow":
			// Stall the transport until Stop cancels the upload.
			time.Sleep(300 * time.Millisecond)
			if _, err := io.Copy(io.Discard, r.Body); err == nil {
				t.Error("cancelled upload completed")
			}
		case "/upload":
			if r.ContentLength <= ipc.MaxUploadBytes || r.ContentLength > ipc.MaxUploadBytes+4096 {
				t.Errorf("unexpected length %d", r.ContentLength)
			}
			m, err := r.MultipartReader()
			if err != nil {
				t.Error(err)
				return
			}
			for range 2 {
				part, err := m.NextPart()
				if err != nil {
					t.Error(err)
					return
				}
				n, err := io.Copy(io.Discard, part)
				if err != nil || n != ipc.MaxUploadBytes/2 || part.FormName() != "f" || part.FileName() == "" {
					t.Errorf("bad upload %d %v", n, err)
				}
			}
			if _, err := m.NextPart(); err != io.EOF {
				t.Errorf("multipart trailer: %v", err)
			}
			uploads.Add(1)
			io.WriteString(w, "<title>Uploaded</title><p>Done</p>")
		case "/formats":
			io.WriteString(w, `<title>Formats</title><link rel=alternate type="text/markdown" href="/article.md"><link rel=alternate type="application/json" href="/article.json"><p>Original article <a href="/next.md">Next</a></p>`)
		case "/article.md":
			w.Header().Set("Content-Type", "text/markdown")
			io.WriteString(w, "# Reading mode\n\n[Next](next.md)")
		case "/next.md":
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			io.WriteString(w, "# Direct Markdown\n\n[Another](article.md)")
		case "/article.json":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"status":"Published"}`)
		case "/lazy.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32"><rect width="32" height="32" fill="blue"/></svg>`)
		case "/post":
			posts.Add(1)
			if r.Method != "POST" || r.PostFormValue("q") != "preserve" {
				t.Errorf("unexpected native POST: %s %v", r.Method, r.PostForm)
			}
			io.WriteString(w, "<title>Sent</title><p>Thanks</p>")
		case "/sticky", "/sticky-backdrop":
			bg := ""
			if r.URL.Path == "/sticky-backdrop" {
				bg = "background:linear-gradient(red,blue) fixed"
			}
			io.WriteString(w, `<!doctype html><body style="margin:0;`+bg+`">
   <header style="position:sticky;top:0;height:32px;background:green">Header</header>
   <div style="height:100px"></div>
   <nav style="position:sticky;top:32px;height:32px;background:yellow"><a href="/next">Menu</a></nav>
   <div style="height:3200px">Article</div>`)
		case "/fixed":
			io.WriteString(w, `<a href="/body">Article</a><div style="height:3200px">Scroll</div>
			<div style="position:fixed;bottom:0;left:0;width:360px;height:70px;background:#ff0000">
			<a href="/next">Pinned</a><form method=post action=/post><input name=q><button>Send</button></form></div>`)
		case "/":
			w.Header().Set("Set-Cookie", "sid=one; HttpOnly; Path=/result")
			io.WriteString(w, `<link rel=stylesheet href="/style.css"><form action=/result><input type=search name=q required>
   <input type=checkbox name=exact checked><select name=lang><option value=en>English<option value=fr>French</select>
   <button name=op value=search>Go</button></form>
   <form method=post><table><tr><td>Username</td><td><input name=acct></td></tr>
   <tr><td>Password</td><td><input type=password name=pw></td></tr></table><input type=submit value=Login></form>`)
		case "/result":
			n := results.Add(1)
			if n == 1 {
				if r.Header.Get("Cookie") != "" || r.URL.RawQuery != "q=%C3%A9+%26+tea&exact=on&lang=fr&op=search" {
					t.Errorf("unexpected submission %q %q", r.Header.Get("Cookie"), r.URL.RawQuery)
				}
			} else if r.Header.Get("Cookie") != "" {
				t.Error("cookie survived clearing")
			}
			// Keep the image below the viewport so the native check exercises
			// a second layout without repeating the form submission.
			io.WriteString(w, `<title>Result</title><link rel=stylesheet href="/style.css"><p style="height:2000px">Found</p><img loading=lazy src="/lazy.svg">`)
		default:
			t.Errorf("unknown resource %q", r.URL.Path)
		}
	}))
	defer srv.Close()
	output := nativeFixture(t, "--form-fixture", srv.URL)
	if os.Getenv("ELSE_M9_BENCH") == "1" {
		for _, line := range strings.Split(string(output), "\n") {
			if strings.HasPrefix(line, "M9 ") {
				t.Log(line)
			}
		}
	}
	if uploads.Load() != 1 {
		t.Errorf("expected one completed upload, got %d", uploads.Load())
	}
	if posts.Load() != 1 {
		t.Fatalf("one button action sent %d POST requests", posts.Load())
	}
	if styles.Load() != 3 || results.Load() != 2 {
		t.Fatalf("expected cached style then fresh fetches after restart and clearing, got %d styles and %d results", styles.Load(), results.Load())
	}
}

func TestFormBoundary(t *testing.T) {
	var sent atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sent.Add(1) }))
	defer other.Close()
	for _, method := range []string{"GET", "POST"} {
		for _, kind := range []string{"direct", "base", "password", "302", "307"} {
			t.Run(method+"/"+kind, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "text/html")
					if r.URL.Path == "/send" {
						if kind == "302" || kind == "307" {
							code := 302
							if kind == "307" {
								code = 307
							}
							http.Redirect(w, r, other.URL, code)
							return
						}
						sent.Add(1)
						return
					}
					action := "/send"
					if kind == "direct" {
						action = other.URL
					}
					if kind == "base" {
						fmt.Fprintf(w, "<base href=%q>", other.URL)
					}
					fmt.Fprintf(w, "<form method=%s action=%q>", method, action)
					if kind == "password" {
						fmt.Fprint(w, "<input type=password name=p>")
					}
					fmt.Fprint(w, "<button>Submit</button></form>")
				}))
				defer srv.Close()
				e := newTab(t)

				r := request{Type: "layout", RequestID: 1, Generation: 1, Native: true, URL: srv.URL, Scale: 1, Width: 400}
				h := e.exchange(r).header
				if len(h.Forms) != 1 {
					t.Fatal(h)
				}
				r.URL = h.Forms[0].Action
				r.Submission = &submission{Form: 1, Fields: []forms.Field{{Name: "p", Value: "test"}}}
				r.Generation++
				got := e.exchange(r).header
				want := "cross-origin"
				if kind == "password" {
					want = "password"
				}
				if got.Type != "error" || !strings.Contains(got.Text, want) || sent.Load() != 0 {
					t.Fatalf("expected %s refusal, got %s, deliveries %d", want, got.Text, sent.Load())
				}
				r.Submission = nil
				r.RequiresFormContext = true
				r.Width++
				if h := e.exchange(r).header; h.Text != "form context unavailable" || sent.Load() != 0 {
					t.Fatal("retried failed form as GET", h)
				}
			})
		}
	}
}

func TestFormResultPrivacy(t *testing.T) {
	var results atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/submit":
			http.Redirect(w, r, "/done", 303)
		case "/done":
			if r.Method != "GET" || r.Header.Get("Cache-Control") != "no-store" {
				t.Error("form result eligible for storage")
			}
			results.Add(1)
			w.Header().Set("Cache-Control", "max-age=3600")
			fmt.Fprint(w, "<title>Private result</title>")
		default:
			fmt.Fprint(w, "<form action=/submit method=post><button>Send</button></form>")
		}
	}))
	defer srv.Close()
	e := newTab(t)

	r := request{Type: "layout", RequestID: 1, Generation: 1, Native: true, URL: srv.URL, Scale: 1, Width: 400}
	if h := e.exchange(r).header; h.Type != "layout" || h.FromForm {
		t.Fatal(h)
	}
	r.URL = srv.URL + "/submit"
	r.Submission = &submission{Form: 1}
	for _, action := range []string{"load", "reload", "back", "forward"} {
		r.Generation++
		r.Action = action
		h := e.exchange(r).header
		if h.Type != "layout" || h.FromForm != (action != "back") {
			t.Fatal(action, h)
		}
		r.Submission = nil
	}
	r.Submission = nil
	if results.Load() != 3 || !e.exchange(r).header.Back {
		t.Fatal("wrong form history")
	}
	h := e.exchange(request{Type: "clearData"}).header
	page := e.exchange(r).header
	network := e.exchange(request{Type: "network", Generation: r.Generation})
	if h.Type != "clearData" || page.Back || page.Forward || string(network.data) != "[]" || !page.FromForm {
		t.Fatal("failed to clear browsing data")
	}
}

func TestFormActionPolicy(t *testing.T) {
	for _, via := range []string{"header", "meta", "redirect"} {
		t.Run(via, func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				switch r.URL.Path {
				case "/":
					w.Header().Add("Content-Security-Policy", "form-action 'self'")
					switch via {
					case "header":
						w.Header().Add("Content-Security-Policy", "form-action 'none'")
					case "meta":
						fmt.Fprint(w, `<meta http-equiv="Content-Security-Policy" content="form-action 'none'">`)
					case "redirect":
						w.Header().Add("Content-Security-Policy", "form-action http://"+r.Host+"/start")
					}
					fmt.Fprint(w, "<form action=/start method=post><button>submit</button></form>")
				case "/start":
					hits.Add(1)
					http.Redirect(w, r, "/final", 307)
				default:
					t.Error("reached prohibited form destination")
				}
			}))
			defer srv.Close()
			e := newTab(t)

			r := request{Type: "layout", RequestID: 1, Generation: 1, Native: true, URL: srv.URL, Scale: 1, Width: 400}
			h := e.exchange(r).header
			if len(h.Forms) != 1 || h.Forms[0].Blocked != (via != "redirect") {
				t.Fatal(h)
			}
			r.Generation++
			r.URL = h.Forms[0].Action
			r.Submission = &submission{Form: 1}
			h = e.exchange(r).header
			if h.Type != "error" || !strings.Contains(h.Text, "Content Security Policy") || (hits.Load() == 1) != (via == "redirect") {
				t.Fatal(h, hits.Load())
			}
		})
	}
}

// A login form and a registration form can use the same field names in
// separate tables. A cell containing only an input still needs a width.
func TestNativeTableForms(t *testing.T) {
	const fields = `<table><tr><td>username:</td><td><input type=text name=acct size=20></td></tr>
    <tr><td>password:</td><td><input type=password name=pw size=20></td></tr></table>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<b>Login</b><br><form method=post>`+fields+`<br><input type=submit value=login></form>
        <b>Create Account</b><form method=post><input type=hidden name=creating value=1>`+fields+`<br><input type=submit value="create account"></form>`)
	}))
	defer srv.Close()
	e := newTab(t)

	r := request{Type: "layout", Native: true, Generation: 1, URL: srv.URL + "/login?goto=news", Scale: 2}
	for _, width := range []int{850, 240, 390} {
		r.Width = width
		r.RequestID++
		h := e.exchange(r).header
		if h.Type != "layout" || len(h.Forms) != 2 || len(h.Controls) != 7 || !h.Controls[3].Bounds.Empty() {
			t.Fatal(h)
		}
		for i, first := range []int{0, 4} {
			user, password, button := h.Controls[first], h.Controls[first+1], h.Controls[first+2]
			if user.Form != i+1 || password.Form != user.Form || button.Form != user.Form || password.Kind != "password" {
				t.Fatal("incorrect form ownership or field type")
			}
			u, p, b := user.Bounds, password.Bounds, button.Bounds
			if u.Dx() < 80 || u.Dy() < 20 || u.Max.X > width || u.Min.X <= 8 || p.Dx() != u.Dx() || p.Min.X != u.Min.X || p.Min.Y < u.Max.Y || p.Dy() < 20 || b.Empty() || b.Min.Y < p.Max.Y {
				t.Fatalf("width %d, form %d: username %v, password %v, button %v", width, i+1, u, p, b)
			}
		}
	}
}

func TestMultipartSubmitter(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/" {
			fmt.Fprint(w, `<form action="/default"><input name=f type=file multiple value="/private">
 <select name=x multiple required><option selected>a<option disabled selected>b<option selected>c</select>
 <button formaction="/upload" formmethod="POST" formenctype="multipart/form-data" formnovalidate>Send</button>
 <button disabled formaction="/upload">Disabled</button></form>`)
			return
		}
		hits.Add(1)
		if r.Method != "POST" || r.URL.Path != "/upload" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			return
		}
		if err := r.ParseMultipartForm(1024); err != nil {
			t.Error(err)
			return
		}
		if got := strings.Join(r.PostForm["x"], ","); got != "a,c" {
			t.Errorf("selections %q", got)
		}
		file, header, err := r.FormFile("f")
		if err != nil {
			t.Error(err)
			return
		}
		defer file.Close()
		b, err := io.ReadAll(file)
		if err != nil || string(b) != "\x00\xff\n" || header.Filename != "résumé.bin" || header.Header.Get("Content-Type") != "application/octet-stream" {
			t.Errorf("file %v %v %v", b, header, err)
		}
		fmt.Fprint(w, "<p>Done</p>")
	}))
	defer srv.Close()
	e := newTab(t)

	r := request{Type: "layout", RequestID: 1, Generation: 1, Native: true, URL: srv.URL, Scale: 1, Width: 400}
	h := e.exchange(r).header
	if len(h.Controls) != 4 {
		t.Fatal(h)
	}
	c := h.Controls
	if c[0].Disabled || !c[0].Multiple || c[0].Value != "" || c[1].Disabled || !c[1].Options[2].Selected || !c[1].Options[1].Disabled || c[2].Override == nil || !c[2].Override.NoValidate {
		t.Fatal(c)
	}
	r.URL = srv.URL + "/upload"
	for _, id := range []int{0, 3, 9, 2} {
		r.Generation++
		r.Submission = &submission{Form: 1, Submitter: &id, Stream: io.NopCloser(strings.NewReader("\x00\xff\n")), Fields: []forms.Field{
			{Name: "f", Value: "résumé.bin", File: &ipc.Upload{Size: 3}},
			{Name: "x", Value: "a"}, {Name: "x", Value: "c"},
		}}
		h = e.exchange(r).header
		if id != 2 && (h.Type != "error" || hits.Load() != 0) {
			t.Fatal(h)
		}
	}
	if h.Type != "layout" || hits.Load() != 1 {
		t.Fatal(h)
	}
}

func TestPagePaintedControls(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<style>
  body{margin:0}
  nav{display:flex;width:260px;align-items:center}
  nav button{display:flex;padding:0 12px}
  nav span{width:70px;padding-right:16px}
  nav i{width:16px}
  input{appearance:none;width:200px;height:32px;box-sizing:border-box;border:1px solid #555;padding:0 8px;background:black;color:white;font-size:16px}
  .basket{display:block;width:195px;height:34px;background:#428bca;color:white;border:1px solid blue;border-radius:4px}
  .tab{padding:0 20px;height:44px}
  </style>
  <nav><button><span>Explore</span><i></i></button><input type=search placeholder=Search></nav>
  <form><button class=basket>Add to basket</button><button>Default</button></form>
  <button type=button class=tab><span>Products</span></button>
  <textarea rows=1 style="font-size:18px;color:#123456;border:0;padding:12px 6px"></textarea>`)
	}))
	defer srv.Close()
	e := newTab(t)

	h := e.exchange(request{Type: "layout", RequestID: 1, Generation: 1, Native: true, URL: srv.URL, Scale: 1, Width: 400}).header
	if len(h.Controls) != 6 {
		t.Fatal(h.Controls)
	}
	c := h.Controls
	if !c[0].PageButton || c[0].Bounds.Dx() != 130 || c[1].Bounds.Min.X != 130 {
		t.Fatalf("navigation: %+v", c[:2])
	}
	if s := c[1].TextStyle; s == nil || s.Inset != 9 || s.Size != 16 || s.RGB != 0xffffff || c[1].Bounds.Dy() != 32 {
		t.Fatalf("search: %+v %+v", s, c[1])
	}
	if !c[2].PageButton || c[2].Bounds.Dx() != 195 || c[2].Bounds.Dy() != 34 || c[2].Form != 1 || c[2].Kind != "submit" || c[3].PageButton || c[3].Bounds.Empty() {
		t.Fatal(c[2:4])
	}
	if !c[4].PageButton || c[4].Bounds.Dy() != 44 {
		t.Fatal(c[4])
	}
	if s := c[5].TextStyle; s == nil || s.Size != 18 || s.RGB != 0x123456 || s.Inset != 6 || s.Top != 12 {
		t.Fatalf("textarea: %+v %+v", s, c[5])
	}
	var text []string
	for _, run := range h.Runs {
		text = append(text, run.Text)
	}
	if got := strings.Join(strings.Fields(strings.Join(text, " ")), " "); got != "Explore Add to basket Products" {
		t.Fatal(got)
	}
}

// Native fields are left out when the page hides them, as a closed dialog does.
func TestHiddenControls(t *testing.T) {
	const body = `<input><div style="visibility:hidden"><input><input style="visibility:visible"></div>
	<div style="opacity:0"><div><input></div></div><input type=checkbox style="opacity:0">
	<input style="visibility:hidden;opacity:0"><div style="opacity:0.5"><input></div>`
	var e engine
	r := request{Native: true, Scale: 1, Zoom: 1, Width: 400, Viewport: 300}
	m := rendererpipe.Message{URL: "https://example.org/", Media: "text/html", Request: &r}
	if err := e.bind(m, []byte(body), &remoteLoader{}); err != nil {
		t.Fatal(err)
	}
	defer e.painter.Close()
	if err := e.prepareLayout(r); err != nil {
		t.Fatal(err)
	}
	var h event
	e.addRuns(e.list, &h)
	want := []bool{false, true, false, true, false, true, false}
	if len(h.Controls) != len(want) {
		t.Fatal(h.Controls)
	}
	for i, hidden := range want {
		if c := h.Controls[i]; c.Bounds.Empty() != hidden {
			t.Errorf("field %d: %v", i, c.Bounds)
		}
	}
}

// With no script worker, the renderer must activate a label's checkbox and
// carry its new state into both the native form and the next CSS layout.
func TestScriptFreeCheckbox(t *testing.T) {
	const body = `<!doctype html><style>
	body{margin:0} form{position:fixed;inset:0} label{display:block;width:100px;height:80px}
	input{display:none} img{width:100px;height:80px}
	input:checked + img + span{display:block} .mark{display:none}
	</style><form><label><input type=checkbox name=one><img src="data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw=="><span class=mark>Selected</span></label>
	<input type=checkbox name=two id=choice checked><label for=choice><span>Two</span></label>
	<label><input type=checkbox disabled></label>
	<label for=choice><a href="#other">Link</a></label><button type=reset>Reset</button></form>`
	var e engine
	defer e.painter.Close()
	r := request{Type: "layout", RequestID: 1, Native: true, Motion: true, FixedLayers: true, Width: 320, Viewport: 400, Scale: 1, Zoom: 1}
	m := rendererpipe.Message{URL: "https://example.invalid/", Media: "text/html", Request: &r}
	if err := e.bind(m, []byte(body), &remoteLoader{}); err != nil {
		t.Fatal(err)
	}
	refresh := func() event {
		h, _, err := e.layoutMessage(r)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	h := refresh()
	over := layout.Over(e.list, layout.Pointer{Page: image.Pt(6, 440), Fixed: image.Pt(6, 40)})
	if over == nil || over.Data != "img" {
		t.Fatal("expected a click on the image inside the fixed label")
	}
	activate := func(action request, changed bool) {
		t.Helper()
		action.LayoutID = e.layoutID
		reply, err := e.moveOn(action)
		if err != nil {
			t.Fatal(err)
		}
		if reply.Motion.Relayout != changed {
			t.Fatalf("activation: relayout = %v, want %v", reply.Motion.Relayout, changed)
		}
		h = refresh()
	}
	click := func(y int, changed bool) {
		t.Helper()
		activate(request{Pointer: &ipc.Pointer{Page: image.Pt(6, y+400), Fixed: image.Pt(6, y), Clicked: true}}, changed)
	}
	check := func(one, two bool) {
		t.Helper()
		if len(h.Controls) != 4 || h.Controls[0].Checked != one || h.Controls[1].Checked != two || h.Controls[2].Checked {
			t.Fatalf("unexpected controls: %+v", h.Controls)
		}
		if h.FixedLayer == nil {
			t.Fatal("missing fixed form")
		}
		selected := false
		for _, part := range h.FixedLayer.Runs {
			if part.Text == "Selected" {
				selected = true
			}
		}
		if selected != one {
			t.Errorf("CSS selection visible = %t, want %t", selected, one)
		}
	}
	check(false, true)
	click(40, true)
	check(true, true)
	click(88, true)
	check(true, false)
	click(175, false)
	click(248, false)
	check(true, false)
	click(40, true)
	check(false, false)
	activate(request{Uses: []ipc.Use{{ID: 0, Clicked: true}}}, true)
	check(true, false)
	activate(request{Uses: []ipc.Use{{ID: 3, Clicked: true}}}, true)
	check(false, true)
}
