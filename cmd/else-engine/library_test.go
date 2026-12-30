package main

import (
	"bytes"
	"html/template"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
)

func TestFavouritesPage(t *testing.T) {
	const address = "https://example.invalid/docs?q=abc&lang=en#intro"
	r := request{Type: "load", Generation: 1, URL: "about:favourites", Width: 390, Scale: 1, Native: true}
	for _, tc := range []struct {
		state *ipc.LibraryPage
		text  string
		names string
	}{
		{nil, "No favourites yet", ""},
		{&ipc.LibraryPage{Failed: true}, "Couldn’t read favourites", ""},
		{&ipc.LibraryPage{Query: "none"}, "No matching favourites", "query search clear"},
		{&ipc.LibraryPage{Rows: []ipc.LibraryEntry{{Address: address, Title: "Café <button>"}}, Next: true}, "Café <button>", "query search remove-0 next"},
	} {
		r.Favourites = tc.state
		f, _, err := newTab(t).render(r)
		if err != nil || f.URL != r.URL || f.Title != "Favourites" {
			t.Fatalf("page: %q %q %v", f.URL, f.Title, err)
		}
		var text strings.Builder
		for _, run := range f.Runs {
			text.WriteString(run.Text)
		}
		if !strings.Contains(text.String(), strings.ReplaceAll(tc.text, " ", "")) {
			t.Errorf("want %q in %q", tc.text, text.String())
		}
		var names []string
		for _, c := range f.Controls {
			if c.Disabled {
				t.Errorf("disabled %s", c.Name)
			}
			names = append(names, c.Name)
		}
		if strings.Join(names, " ") != tc.names {
			t.Errorf("controls %v, want %s", names, tc.names)
		}
		if tc.state != nil && len(tc.state.Rows) > 0 && (len(f.Links) == 0 || f.Links[0].Text != address) {
			t.Errorf("links: %+v", f.Links)
		}
	}
}

func TestHistoryPage(t *testing.T) {
	r := request{Type: "load", Generation: 1, URL: "about:history", Width: 390, Scale: 1, Native: true,
		History:    &ipc.LibraryPage{Rows: []ipc.LibraryEntry{{Title: "Visit", Address: "https://visit.invalid/"}}},
		Favourites: &ipc.LibraryPage{Rows: []ipc.LibraryEntry{{Title: "Saved", Address: "https://saved.invalid/"}}}}
	f, _, err := newTab(t).render(r)
	if err != nil || f.Title != "History" || len(f.Links) == 0 {
		t.Fatalf("history: %q %v", f.Title, err)
	}
	for _, link := range f.Links {
		if link.Text != "https://visit.invalid/" {
			t.Errorf("unexpected link %q", link.Text)
		}
	}
}

// Even a future template containing a script and a mistaken script-enabled
// bind must not hand the library DOM to a worker.
func TestLibraryBindStaysOffline(t *testing.T) {
	original := libraryTemplate
	defer func() { libraryTemplate = original }()
	libraryTemplate = template.Must(template.New("library").Parse(`<p>{{.Query}}</p><script>void 0</script>`))
	var wire bytes.Buffer
	loader := &remoteLoader{pipe: rendererpipe.Pipe{In: &bytes.Buffer{}, Out: &wire}}
	r := request{Width: 390, Scale: 1, Favourites: &ipc.LibraryPage{Query: "private-search"}}
	m := rendererpipe.Message{URL: "about:favourites", Media: "text/html", Request: &r, ScriptAgent: "test"}
	var e engine
	defer e.painter.Close()
	if err := e.bind(m, nil, loader); err != nil {
		t.Fatal(err)
	}
	if wire.Len() != 0 || e.live != nil || e.prepared.Scripted {
		t.Fatal("library requested external work or started scripts")
	}
}
