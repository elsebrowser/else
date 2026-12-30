// Package wire handles bounded request and reply streams for script workers.
package wire

import (
	"bufio"
	"bytes"
	"encoding/gob"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"slices"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/script/protocol"
)

// Only the initial, host-generated message uses gob. This avoids scanning
// megabytes of source and base64 stylesheet data in the worker. Never
// decode gob from the worker. Its replies remain bounded, validated JSON.
func WriteRequest(input io.Writer, req protocol.Request) error {
	req.Window.Sheets = workerResources(req.Window.Sheets)
	req.Window.Fonts = workerResources(req.Window.Fonts)
	return gob.NewEncoder(input).Encode(req)
}

// Copy only the fields needed to resolve CSS and decode fonts. History
// cookies and URL credentials stay in the host. A failed load is a missing key.
func workerResources(resources map[string]*content.Document) map[string]*content.Document {
	if len(resources) == 0 {
		return nil
	}
	out := make(map[string]*content.Document, len(resources))
	for key, doc := range resources {
		if doc == nil {
			continue
		}
		resource := &content.Document{Body: doc.Body, MediaType: doc.MediaType}
		if doc.URL != nil {
			u := *doc.URL
			u.User = nil
			resource.URL = &u
		}
		out[key] = resource
	}
	return out
}

// Each line from the worker is either a fetch object or the final DOM array.
// A single outstanding request makes the order unambiguous.
func Exchange(input io.Writer, output io.Reader, req protocol.Request, fetch protocol.Fetch) (protocol.Tree, error) {
	if err := WriteRequest(input, req); err != nil {
		return nil, err
	}
	worker := New(input, output, req.Window.FetchLimit, req.Window.ImportLimit)
	raw, err := worker.last(fetch)
	if err != nil {
		return nil, err
	}
	return protocol.ExpandReply(raw, req.Tree)
}

// Conversation is the host's end of a worker's pipes. The host only takes
// part in fetches. The restricted renderer validates the replies and applies
// their changes against its private baseline.
type Conversation struct {
	input              *json.Encoder
	output             *bufio.Reader
	remaining, modules int
	Note               func(protocol.Note) // of a supervised worker
	notes              int
}

func New(input io.Writer, output io.Reader, remaining, modules int) Conversation {
	send := json.NewEncoder(input)
	send.SetEscapeHTML(false)
	return Conversation{input: send, output: bufio.NewReader(output), remaining: remaining, modules: modules}
}

// Line reads up to a newline. A worker dying mid-write must not turn an
// unterminated last line into a complete request.
func (c *Conversation) Line() ([]byte, error) {
	var line []byte
	for {
		part, err := c.output.ReadSlice('\n')
		if len(line)+len(part) > protocol.MaxReply+1 {
			return nil, bufio.ErrTooLong
		}
		line = append(line, part...)
		if err == nil {
			return line[:len(line)-1], nil
		}
		if err != bufio.ErrBufferFull {
			if err == io.EOF && len(line) > 0 {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		}
	}
}

// Reply is the worker's next one, after any fetches. The worker says no more
// until it is sent something.
func (c *Conversation) Reply(fetch protocol.Fetch) ([]byte, error) {
	for {
		line, err := c.Line()
		if err == io.EOF {
			return nil, errors.New("incomplete worker reply")
		} else if err != nil {
			return nil, err
		}
		if len(line) == 0 || line[0] == '[' && c.output.Buffered() > 0 {
			return nil, errors.New("unexpected worker reply")
		}
		if line[0] == '[' {
			return line, nil
		}
		if line[0] == '"' && c.Note != nil && c.notes < protocol.MaxNotes {
			var text string
			if jsonv2.Unmarshal(line, &text) != nil {
				return nil, errors.New("invalid worker note")
			}
			note, ok := protocol.ParseNote(text)
			if !ok {
				return nil, errors.New("invalid worker note")
			}
			c.notes++
			c.Note(note)
			continue
		}
		if fetch == nil || line[0] != '{' || len(line) > protocol.MaxFetchMessage {
			return nil, errors.New("unexpected worker request")
		}
		if bytes.HasPrefix(line, []byte(`{"Reads":`)) {
			var group struct{ Reads []json.RawMessage }
			if c.Note == nil || jsonv2.Unmarshal(line, &group, jsonv2.RejectUnknownMembers(true)) != nil || len(group.Reads) < 2 || len(group.Reads) > min(c.remaining, protocol.MaxReadBatch) {
				return nil, errors.New("invalid worker read batch")
			}
			batch := &protocol.ReadBatch{}
			for _, raw := range group.Reads {
				q, ok := fetchMessage(raw)
				if !ok || !q.IsRead() {
					return nil, errors.New("invalid worker read")
				}
				batch.Reads = append(batch.Reads, q)
			}
			c.remaining -= len(batch.Reads)
			fetch(protocol.FetchRequest{Batch: batch})
			if len(batch.Results) != len(batch.Reads) {
				return nil, errors.New("incomplete read batch")
			}
			for _, result := range batch.Results {
				if err := c.input.Encode(result); err != nil {
					return nil, err
				}
			}
			continue
		}
		request, ok := fetchMessage(line)
		if !ok {
			return nil, errors.New("invalid worker request")
		}
		if request.Module || request.Classic {
			if (request.Module && request.Classic) || c.modules <= len(request.Imports) || request.Method != "GET" {
				return nil, errors.New("invalid module request")
			}
			c.modules--
		} else if request.Cookie == "" {
			if c.remaining <= 0 {
				return nil, errors.New("unexpected worker request")
			}
			c.remaining--
		}
		if err := c.input.Encode(fetch(request)); err != nil {
			return nil, err
		}
	}
}

// last is the reply of a worker that ends once it has given it.
func (c *Conversation) last(fetch protocol.Fetch) ([]byte, error) {
	line, err := c.Reply(fetch)
	if err != nil {
		return nil, err
	}
	if _, err := c.output.ReadByte(); err == nil {
		return nil, errors.New("unexpected worker reply")
	} else if err != io.EOF {
		return nil, err
	}
	return line, nil
}

// Use strict JSON for untrusted requests. Require the URL even when it
// resolves to the current document, and distinguish omitted flags from null.
func fetchMessage(line []byte) (protocol.FetchRequest, bool) {
	var q struct {
		Method                     string
		Credentials, Cookie, Frame string
		TimeoutMS                  uint32
		URL                        *string
		Module, Classic            *bool
		Font, FrameSheet           bool
		Headers                    [][2]string
		Body                       []byte
		Imports                    []string
	}
	q.Module, q.Classic = new(bool), new(bool)
	if jsonv2.Unmarshal(line, &q, jsonv2.RejectUnknownMembers(true)) != nil ||
		!slices.Contains([]string{"", "omit", "same-origin", "include"}, q.Credentials) ||
		q.URL == nil || q.Module == nil || q.Classic == nil || !slices.Contains([]string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"}, q.Method) ||
		len(q.Body) > 0 && (q.Method == "GET" || q.Method == "HEAD") || len(q.Imports) >= resource.MaxModuleBatch ||
		len(q.Imports) > 0 && (!*q.Module || slices.Contains(q.Imports, "")) {
		return protocol.FetchRequest{}, false
	}
	if q.Frame != "" && (q.Cookie != "" || len(q.Imports) != 0 || q.Frame == "document" && (q.Method != "GET" || *q.Module || *q.Classic || len(q.Headers) != 0)) {
		return protocol.FetchRequest{}, false
	}
	if q.FrameSheet && (q.Frame == "" || q.Frame == "document" || q.Method != "GET" || q.Font || *q.Module || *q.Classic || len(q.Headers) != 0 || q.Credentials != "omit") {
		return protocol.FetchRequest{}, false
	}
	if q.Font && (q.Method != "GET" || q.Frame != "" || q.Cookie != "" || *q.Module || *q.Classic || len(q.Headers) != 0) {
		return protocol.FetchRequest{}, false
	}
	if q.Cookie != "" && (*q.URL != "" || *q.Module || *q.Classic || len(q.Headers) != 0 || q.Credentials != "" ||
		!(q.Cookie == "get" && q.Method == "GET" || q.Cookie == "set" && q.Method == "POST")) {
		return protocol.FetchRequest{}, false
	}
	return protocol.FetchRequest{TimeoutMS: q.TimeoutMS, Frame: q.Frame, Cookie: q.Cookie, Credentials: q.Credentials, Method: q.Method, URL: *q.URL, Module: *q.Module, Classic: *q.Classic, FrameSheet: q.FrameSheet, Font: q.Font, Headers: q.Headers, Body: q.Body, Imports: q.Imports}, true
}
