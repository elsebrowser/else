package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/elsebrowser/else/internal/network/client"
)

// rangeServer replaces the WPT range handlers at the transport boundary.
// The client still applies its own origin checks, headers and byte budgets.
type rangeServer struct {
	files     *files
	resources *client.Resources
	stash     map[string]string
}

func newRangeServer(f *files, base *url.URL) *rangeServer {
	s := &rangeServer{files: f, stash: make(map[string]string)}
	c := client.New()
	c.WrapTransport = func(string, http.RoundTripper) http.RoundTripper { return s }
	s.resources = c.Resources(base)
	return s
}
func (s *rangeServer) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	q := r.URL.Query()
	h := w.Header()
	switch r.URL.Path {
	case "/fetch/range/resources/partial-script.py":
		if q.Has("require-range") && r.Header.Get("Range") == "" {
			w.WriteHeader(412)
			break
		}
		if q.Get("type") == "image/png" {
			return nil, fs.ErrNotExist
		}
		offset, _ := strconv.Atoi(q.Get("pretend-offset"))
		const script = "self.scriptExecuted = true;"
		h.Set("Content-Type", "text/plain")
		h.Set("Accept-Ranges", "bytes")
		if q.Has("range-not-satisfiable") {
			h.Set("Content-Range", fmt.Sprintf("bytes */%d", offset+len(script)))
			w.WriteHeader(416)
			break
		}
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, offset+len(script)-1, offset+len(script)))
		w.WriteHeader(206)
		w.WriteString(script)
	case "/fetch/range/resources/stash-take.py":
		key := q.Get("key")
		value, ok := s.stash[key]
		delete(s.stash, key)
		h.Set("Content-Type", "application/json")
		if ok {
			json.NewEncoder(w).Encode(value)
		} else {
			w.WriteString("null")
		}
	case "/fetch/range/resources/long-wav.py":
		if key := q.Get("accept-encoding-key"); key != "" {
			s.stash[key] = r.Header.Get("Accept-Encoding")
		}
		h.Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
		h.Set("Content-Type", "audio/wav")
		// Five minutes of 8-bit mono PCM, as served by long-wav.py.
		data := make([]byte, 8000*300)
		copy(data, "RIFF    WAVEfmt ")
		binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
		for i, v := range []uint32{16, 0x10001, 8000, 8000, 0x80001} {
			binary.LittleEndian.PutUint32(data[16+4*i:], v)
		}
		copy(data[36:], "data")
		binary.LittleEndian.PutUint32(data[40:], uint32(len(data)-44))
		http.ServeContent(w, r, "sound.wav", time.Time{}, bytes.NewReader(data))
	case "/fetch/range/resources/video-with-aged-proxy-cache.py", "/fetch/range/resources/video-with-range.py":
		data, err := fs.ReadFile(s.files.root, "media/sine440.mp3")
		if err != nil {
			return nil, err
		}
		if r.URL.Path == "/fetch/range/resources/video-with-range.py" {
			var rewrites []struct {
				Request  [2]string
				Response []int
				Status   int
			}
			if err := json.Unmarshal([]byte(q.Get("rewrites")), &rewrites); err != nil {
				return nil, err
			}
			start, end, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Range"), "bytes="), "-")
			for _, rule := range rewrites {
				if (rule.Request[0] == "*" || start == rule.Request[0]) && (rule.Request[1] == "*" || end == rule.Request[1]) {
					if len(rule.Response) == 2 {
						r.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", rule.Response[0], rule.Response[1]-1))
					}
					if rule.Status == 200 {
						r.Header.Del("Range")
					}
				}
			}
		}
		h.Set("Content-Type", "audio/mpeg")
		h.Set("ETag", `"sine440-v1"`)
		if r.URL.Path == "/fetch/range/resources/video-with-aged-proxy-cache.py" {
			h.Set("Age", "86400")
			h.Set("Expires", "Wed, 21 Oct 2015 07:28:00 GMT")
		}
		http.ServeContent(w, r, "sine440.mp3", time.Time{}, bytes.NewReader(data))
	default:
		return nil, fs.ErrNotExist
	}
	resp := w.Result()
	resp.Request = r
	return resp, nil
}
