package protocol

import (
	"net/url"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
)

func TestCanvasSourceOriginAndBudget(t *testing.T) {
	page, _ := url.Parse("https://example.org/")
	local, _ := page.Parse("image.png")
	other, _ := url.Parse("https://other.example.org/image.png")
	doc := &content.Document{URL: other, Body: []byte{1, 2, 3}}
	remaining := 4
	var sources CanvasSources
	sources.Add(page, local, doc, "a", &remaining)
	doc.URL = local
	sources.Add(page, other, doc, "a", &remaining)
	if len(sources) != 0 || remaining != 4 {
		t.Fatal("a picture from elsewhere took more than half of the room")
	}
	roomy := 100
	var foreign CanvasSources
	foreign.Add(page, other, doc, "a", &roomy)
	doc.URL = other
	foreign.Add(page, local, doc, "b", &roomy)
	if len(foreign) != 2 || foreign["a"].Readable || foreign["b"].Readable {
		t.Fatal("exposed cross-origin image")
	}
	doc.URL = local
	sources.Add(page, local, doc, "a", &remaining)
	sources.Add(page, local, doc, "b", &remaining)
	if len(sources) != 1 || sources["a"] == nil || !sources["a"].Readable || remaining != 0 {
		t.Fatal(sources, remaining)
	}
}
