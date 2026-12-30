package ipc

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
)

const MaxRequestBytes = 4 << 20

// Reader separates recoverable JSON errors from fatal pipe errors.
type Reader struct {
	lines   *bufio.Scanner
	binary  bool
	pending chan error
	err     error
}

func NewReader(in io.Reader) *Reader {
	lines := bufio.NewScanner(in)
	lines.Buffer(nil, MaxRequestBytes)
	// A partial command at EOF must never initiate a navigation or POST.
	r := &Reader{lines: lines}
	lines.Split(func(data []byte, eof bool) (int, []byte, error) {
		if r.binary {
			return splitChunk(data, eof)
		}
		return bufio.ScanLines(data, false)
	})
	return r
}

func (r *Reader) Next() bool {
	if r.pending != nil {
		r.err = <-r.pending
		r.pending = nil
	}
	return r.err == nil && r.lines.Scan()
}

func (r *Reader) Decode(req *Request) error {
	err := json.Unmarshal(r.lines.Bytes(), req)
	if _, ok := err.(*json.UnmarshalTypeError); ok {
		// The engine sends these diagnostics verbatim in error frames. Preserve
		// the original Go names even though the wire types moved packages.
		return errors.New(legacyNames.Replace(err.Error()))
	}
	return err
}

var legacyNames = strings.NewReplacer(
	"Request.", "request.",
	"ipc.Request", "main.request",
	"ipc.Submission", "main.submission",
	"ipc.Field", "forms.Field",
)

func (r *Reader) Err() error {
	if r.err != nil {
		return r.err
	}
	return r.lines.Err()
}

// Writer emits one newline-delimited header followed immediately by raw bytes.
// Writes from the download and tile pipelines must never interleave.
type Writer struct {
	mu     sync.Mutex
	header *json.Encoder
	out    io.Writer
}

func NewWriter(out io.Writer) *Writer { return &Writer{header: json.NewEncoder(out), out: out} }

func (w *Writer) Write(header Event, data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.header.Encode(header); err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	n, err := w.out.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return err
}

// Download sends bounded interim frames. Only a final "downloaded" reply
// authorizes publishing the file, including when the body is empty.
func (w *Writer) Download(id int64) func(string, io.Reader) error {
	return func(name string, body io.Reader) error {
		if err := w.Write(Event{Type: "download", RequestID: id, Title: name}, nil); err != nil {
			return err
		}
		buf := make([]byte, 128<<10)
		for {
			n, err := body.Read(buf)
			if n > 0 {
				if writeErr := w.Write(Event{Type: "chunk", RequestID: id, Bytes: n}, buf[:n]); writeErr != nil {
					return writeErr
				}
			}
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
		}
	}
}
