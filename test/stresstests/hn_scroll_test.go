package stresstests

import (
	"errors"
	"image"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/processlimit"
	"github.com/elsebrowser/else/internal/render/layout"
	"golang.org/x/net/html"
)

const hnDir = "../../testdata/fixtures/hn-vote/"

// TestHNScroll replays the hover repaints triggered by scrolling down and back
// up Hacker News item 51080177. The renderer ran out of memory growing Hits.
func TestHNScroll(t *testing.T) {
	const child = "ELSE_HN_SCROLL_CHILD"
	if os.Getenv(child) != "1" {
		for _, name := range []string{"item.html", "hn.css"} {
			if _, err := os.Stat(hnDir + name); errors.Is(err, os.ErrNotExist) {
				t.Skip("missing offline fixture: " + hnDir + name)
			} else if err != nil {
				t.Fatal(err)
			}
		}
		// The address space limit cannot be undone. Give each run a fresh process.
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestHNScroll$", "-test.v")
		cmd.Env = append(os.Environ(), child+"=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("scroll replay: %v\n%.4000s", err, out)
		}
		t.Logf("%s", out)
		return
	}

	debug.SetMemoryLimit(384 << 20)
	if runtime.GOOS == "darwin" {
		if err := processlimit.Apply(512 << 20); err != nil {
			t.Fatal(err)
		}
	}
	// Model the rest of the renderer's live working set during the repaint.
	held := make([]byte, 52<<20)
	defer runtime.KeepAlive(held)
	step := hnScroll(t, true)
	for i := range 5 {
		step(i)
	}
}

// BenchmarkHNScroll measures one hover repaint with the previous frame live.
// Keep the artificial memory pressure and process limit in TestHNScroll.
func BenchmarkHNScroll(b *testing.B) {
	for _, size := range []string{"page", "double"} {
		b.Run(size, func(b *testing.B) {
			step := hnScroll(b, size == "double")
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				step(i)
				i++
			}
		})
	}
}

func hnScroll(t testing.TB, double bool) func(int) {
	read := func(name string) string {
		data, err := os.ReadFile(hnDir + name)
		if errors.Is(err, os.ErrNotExist) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	// Repeat complete comment rows to reach the command count of the crash report.
	body := read("item.html")
	const row = `<tr class="athing comtr`
	first, last := strings.Index(body, row), strings.LastIndex(body, row)
	if first < 0 || last <= first {
		t.Fatal("expected multiple HN comment rows")
	}
	if double {
		body = body[:first] + body[first:last] + body[first:]
	}
	body = strings.Replace(body, "</head>", "<style>"+read("hn.css")+"</style></head>", 1)
	root, err := html.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	const width, height, zoom = 1199, 737, 1.25
	p := &layout.Prepared{Page: &document.Page{DOM: root}, Width: width, ViewportHeight: height, Motion: &style.Motion{}, Scripted: true}
	t.Cleanup(p.Rest)
	p.PrepareRenderStyles()
	list, err := p.LayoutViewport(width, height, zoom)
	if err != nil {
		t.Fatal(err)
	}

	var links []image.Point
	for _, hit := range list.Hits {
		if !hit.Text || hit.Node.Data != "a" || hit.Node.Parent == nil {
			continue
		}
		if class, _ := state.Attr(hit.Node.Parent, "class"); class == "comhead" {
			links = append(links, hit.Bounds.Min.Add(image.Pt(1, 1)))
		}
	}
	if len(links) < 4 {
		t.Fatalf("only %d comment links", len(links))
	}
	t.Logf("%d commands, %d pointer regions", len(list.Commands), len(list.Hits))
	route := [...]int{0, len(links) / 2, len(links) - 1, len(links) / 2}
	return func(i int) {
		at := links[route[i%len(route)]]
		top := max(0, at.Y-height/2)
		list = layout.AtScroll(list, top)
		edits := p.Point(list, layout.Pointer{Page: at, Fixed: at.Sub(image.Pt(0, top))})
		next, err := p.Advance(float64(i+1), edits, width, height, zoom)
		// The renderer needs the old frame until it compares the two.
		runtime.KeepAlive(list)
		if err != nil || next == nil {
			t.Fatalf("missing repaint at step %d, point %v: %v", i+1, at, err)
		}
		list = next
	}
}
