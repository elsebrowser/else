package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"time"
)

// Consume complete frames without copying pixels into a second buffer.
// This measures the helper, excluding OS pipe bandwidth and Swift.
type benchmarkSink struct {
	bytes int
	done  chan time.Time
}

func (s *benchmarkSink) Write(data []byte) (int, error) {
	if s.bytes == 0 {
		var h event
		if err := json.Unmarshal(data, &h); err != nil {
			return 0, err
		}
		if h.Type == "error" {
			return 0, fmt.Errorf("engine: %s", h.Text)
		}
		s.bytes = h.Bytes
	} else {
		s.bytes -= len(data)
	}
	if s.bytes == 0 {
		s.done <- time.Now()
	}
	return len(data), nil
}

func BenchmarkTilePool(b *testing.B) {
	const section = `<section><b>Reading a long document.</b> This paragraph includes a <a href="/more">link to another article</a> and
 <i>italic text</i> to exercise overhangs. When the page scrolls past the edge of a tile, the next line should continue without seams.
 <code>example()</code> is set in a different face.</section>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<style>section{display:block;margin:12px 20px;padding:12px;font-size:17px;background:#f8fafb;border-radius:6px;box-shadow:2px 5px 4px #5558}</style>`+strings.Repeat(section, 90))
	}))
	defer srv.Close()
	for _, mode := range []string{"serial", concurrentTiles} {
		b.Run(mode, func(b *testing.B) {
			in, send := io.Pipe()
			sink := &benchmarkSink{done: make(chan time.Time, 8)}
			ended := make(chan error, 1)
			go func() { ended <- serveFixture(in, sink); in.Close(); close(sink.done) }()
			defer func() {
				send.Close()
				if err := <-ended; err != nil {
					b.Error(err)
				}
			}()
			io.WriteString(send, strings.NewReplacer("960", "1024", "about:welcome", srv.URL, concurrentTiles, mode).Replace(concurrentLayout))
			<-sink.done
			var batch bytes.Buffer
			enc := json.NewEncoder(&batch)
			for i := range 8 {
				enc.Encode(request{Type: "tile", LayoutID: 1, RequestID: int64(i + 2), Column: i % 2, Row: i / 2, TileSize: 512, Scale: 2})
			}
			var first time.Duration
			b.ReportAllocs()
			for b.Loop() {
				start := time.Now()
				if _, err := send.Write(batch.Bytes()); err != nil {
					b.Fatal(err)
				}
				stamp, ok := <-sink.done
				if !ok {
					b.Fatal("engine stopped")
				}
				first += stamp.Sub(start)
				for range 7 {
					<-sink.done
				}
			}
			b.ReportMetric(float64(first.Microseconds())/float64(b.N), "us/first")
		})
	}
}
