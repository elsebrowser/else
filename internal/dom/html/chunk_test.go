package html

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

type chunkReader struct {
	src  *strings.Reader
	size int
}

func (r chunkReader) Read(p []byte) (int, error) {
	return r.src.Read(p[:min(len(p), r.size)])
}

func TestDOMAcrossReadSizes(t *testing.T) {
	// Place each split at the end of the first read of that size.
	source := `<!doctype html><title>Café &amp; 茶</title><p>`
	split := func(size int, before, after string) {
		source += strings.Repeat("x", size-len(source)-len(before)) + before + after
	}
	split(127, "&am", "p;")
	split(257, "&#x1F", "600;")
	split(511, `</p><div title="日本語 &quo`, `t;é&quot;">a&nbsp;b</div>`)
	split(1024, "<!-- α &amp; --", ">")
	split(2049, `<script>if (a < b && c) { x = "🌍 &amp;"; }</scr`, "ipt>")
	split(4096, "🌍"[:1], "🌍"[1:])

	want, err := Parse([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 2, 3, 7, 64, 127, 257, 511, 1024, 2049, 4096} {
		t.Run(fmt.Sprintf("%d_bytes", size), func(t *testing.T) {
			got, err := parseSource(chunkReader{strings.NewReader(source), size}, false, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.DOM, want.DOM) {
				t.Fatal("DOM differs from the full document parse")
			}
		})
	}
}
