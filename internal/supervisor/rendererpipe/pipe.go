// Package rendererpipe carries one document on a private, ordered pipe.
// It is independent of the Swift-facing protocol. Bodies are never base64.
package rendererpipe

import (
	"encoding/binary"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"image"
	"io"
	"net/url"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/lib/memo"
	"github.com/elsebrowser/else/internal/lib/policy"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/script/protocol"
)

const (
	MaxDisplay = 16 << 20
	Version    = "renderer-v15"
	MaxHeader  = 16 << 20
	MaxPayload = 128 << 20
)

// LayoutBudget covers parked renderers, their resources and shared snapshots.
const LayoutBudget = 512 << 20

const MaxChecks = 64 // One bit per result in Message.Blocked.

// Startup, preload and prefetch have no bitmask reply. Each can queue
// up to the document's request limit, subject to the wire byte budget.
const MaxPrefetch = resource.MaxResourceRequests

// The pre-script declaration list shares the script frame. Bound the
// decoded list independently of the page's network transfer budget.
const MaxAssets = 4096
const MaxAssetBytes = 256 << 10

// AssetKey includes the full query. Fragments are never sent over HTTP,
// the size probe and preview are requests for the same movie, and a mask is
// declared as any other image is.
func AssetKey(u *url.URL, kind resource.ResourceKind) Check {
	if kind == resource.VideoSize {
		kind = resource.Video
	}
	if kind == resource.SharedImage {
		kind = resource.Image
	}
	target := *u
	target.Fragment, target.RawFragment = "", ""
	return Check{URL: target.String(), Kind: int(kind)}
}

type Check struct {
	URL  string
	Kind int
}

type Message struct {
	StyleBytes int  `json:",omitempty"`
	Display    bool `json:",omitempty"`
	// ScriptClean means the script snapshot still matches the input tree.
	// Reuse offers a validated layout on a snapshot and resets its live bindings on render.
	ScriptClean  bool                     `json:",omitempty"`
	Reuse        bool                     `json:",omitempty"`
	MemoryBytes  uint64                   `json:",omitempty"` // Go memory held by a parked renderer.
	Search       *content.Search          `json:",omitempty"`
	AssetFrame   string                   `json:",omitempty"` // get only, key of an admitted isolated frame
	Navigation   content.NavigationTiming `json:",omitzero"`
	Hints        memo.Hints               `json:",omitempty"` // initial bind and reply only
	Assets       []Check                  `json:",omitempty"`
	Cookies      bool                     `json:",omitempty"`
	ScriptAgent  string                   `json:",omitempty"` // Nonempty only on a script-enabled bind.
	Policies     []string                 `json:",omitempty"` // Content-Security-Policy fields for those scripts.
	SourceBytes  int64                    `json:",omitempty"`
	Modules      bool                     `json:",omitempty"`
	VideoTargets int                      `json:",omitempty"`
	VideoLoaded  int                      `json:",omitempty"`
	Formats      []string                 `json:",omitempty"` // Supported image candidates on bind.
	DecodeFailed bool                     `json:",omitempty"` // A fetched image was rejected by the helper.
	Checks       []Check                  `json:",omitempty"`
	Blocked      uint64                   `json:",omitempty"`
	Width        int                      `json:",omitempty"`
	Height       int                      `json:",omitempty"`
	Natural      image.Point              `json:",omitzero"` // of a picture that was shrunk to Width and Height
	Alternates   map[string]string        `json:",omitempty"`
	Type         string
	Serial       uint64
	URL          string             `json:",omitempty"`
	Media        string             `json:",omitempty"`
	Shared       bool               `json:",omitempty"` // The page may read what it asked for.
	Pixels       int                `json:",omitempty"`
	Kind         int                `json:",omitempty"`
	Request      *ipc.Request       `json:",omitempty"`
	Event        *ipc.Event         `json:",omitempty"`
	Rules        policy.FormActions `json:",omitempty"`
	Note         string             `json:",omitempty"` // why the page has lost its scripts
}

type Pipe struct {
	In  io.Reader
	Out io.Writer
}

func (p Pipe) Send(m Message, data []byte) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(b) > MaxHeader || len(data) > MaxPayload {
		return errors.New("renderer message too large")
	}
	var size [8]byte
	binary.BigEndian.PutUint32(size[:4], uint32(len(b)))
	binary.BigEndian.PutUint32(size[4:], uint32(len(data)))
	for _, part := range [][]byte{size[:], b, data} {
		if len(part) == 0 {
			continue
		}
		n, err := p.Out.Write(part)
		if err != nil {
			return err
		}
		if n != len(part) {
			return io.ErrShortWrite
		}
	}
	return nil
}

func (p Pipe) Receive(maxHeader, maxBody int) (Message, []byte, error) {
	m, n, err := p.ReceiveHeader(maxHeader, maxBody)
	if err != nil {
		return Message{}, nil, err
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(p.In, data); err != nil {
		return Message{}, nil, err
	}
	return m, data, nil
}

// ReceiveHeader lets the supervisor validate out-of-order tile replies
// before allocating their payload. Read exactly n bytes or retire the pipe.
func (p Pipe) ReceiveHeader(maxHeader, maxBody int) (Message, int, error) {
	var m Message
	var size [8]byte
	if _, err := io.ReadFull(p.In, size[:]); err != nil {
		return m, 0, err
	}
	h, n := binary.BigEndian.Uint32(size[:4]), binary.BigEndian.Uint32(size[4:])
	if maxHeader < 0 || maxBody < 0 || h == 0 || h > uint32(min(maxHeader, MaxHeader)) || n > uint32(min(maxBody, MaxPayload)) {
		return m, 0, errors.New("invalid renderer frame size")
	}
	b := make([]byte, h)
	if _, err := io.ReadFull(p.In, b); err != nil {
		return m, 0, err
	}
	// Bound nesting before decoding recursive fixed-layer headers.
	if !bounded(b) {
		return m, 0, errors.New("invalid renderer header")
	}
	// Keep the wire representation of RGBA and timing fields while
	// rejecting duplicate keys, case aliases and invalid UTF-8.
	if err := jsonv2.Unmarshal(b, &m, jsonv2.RejectUnknownMembers(true),
		json.FormatByteArrayAsArray(true), json.FormatDurationAsNano(true)); err != nil {
		return m, 0, err
	}
	if m.Type == "" || m.Type == "reply" && (m.Event == nil || m.Event.Bytes != int(n)) {
		return Message{}, 0, errors.New("invalid renderer message")
	}
	if len(m.Hints) > 0 && (m.Serial != 1 || m.Type != "bind" && m.Type != "reply" || !memo.Valid(m.Hints)) {
		return m, 0, errors.New("invalid renderer hints")
	}
	if m.Type == "check" || m.Type == "prefetch" || m.Type == "startup" || m.Type == "preload" {
		limit := MaxPrefetch
		if m.Type == "check" {
			limit = MaxChecks
		} else if m.Type == "preload" {
			limit = 2
		}
		if len(m.Checks) == 0 || len(m.Checks) > limit || h > 1<<20 || n != 0 {
			return m, 0, errors.New("invalid resource batch")
		}
	}
	if m.Type == "get" && (h > 128<<10 || n != 0) {
		return m, 0, errors.New("oversized resource request")
	}
	if m.Type != "script" && len(m.Assets) > 0 {
		return m, 0, errors.New("unexpected asset declaration")
	}
	if m.Type == "script" && (h > 2<<20 || len(m.Assets) > MaxAssets || n == 0 || n > protocol.MaxRequest) {
		return m, 0, errors.New("invalid script request size")
	}
	if m.Type == "event" && (h > 1<<10 || n == 0 || n > protocol.MaxEvent) {
		return m, 0, errors.New("invalid script event size")
	}
	return m, int(n), nil
}

// Cap structural work as well as byte size. In particular repeated nulls
// in a typed array can expand into much larger zero-valued Go structs.
func bounded(b []byte) bool {
	entries := 0
	depth := 0
	quoted, escape := false, false
	for _, c := range b {
		if escape {
			escape = false
			continue
		}
		if c == '"' {
			quoted = !quoted
			continue
		}
		if quoted {
			escape = c == '\\'
			continue
		}
		switch c {
		case ',':
			entries++
			if entries > 256<<10 {
				return false
			}
		case '{', '[':
			depth++
			if depth > 16 {
				return false
			}
		case '}', ']':
			depth--
		}
	}
	return true
}
