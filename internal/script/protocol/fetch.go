package protocol

import "github.com/elsebrowser/else/internal/lib/content"

// One JSON object per request. A null response denotes any network or policy
// failure. Keep the request independent of the worker's mutable location.
const MaxFetchMessage = 64 << 10

type FetchRequest struct {
	TimeoutMS       uint32 `json:",omitempty"`
	Method, URL     string
	Frame           string `json:",omitempty"` // "document" or the bound URL of a challenge child
	Credentials     string `json:",omitempty"`
	Cookie          string `json:",omitempty"`
	Module, Classic bool
	FrameSheet      bool        `json:",omitempty"`
	Font            bool        `json:",omitempty"` // for a face that a script made
	Headers         [][2]string `json:",omitempty"`
	Body            []byte      `json:",omitempty"`
	// Other static imports of this module that may download alongside URL.
	Imports []string `json:",omitempty"`
	// Batch is local to each endpoint. The wire validates each request separately.
	Batch *ReadBatch `json:"-"`
}
type Fetch func(FetchRequest) *content.FetchResponse

// Bound the simultaneous response bodies retained by a worker.
const MaxReadBatch = 6

type ReadBatch struct {
	Reads   []FetchRequest
	Results []ReadResult `json:"-"`
}

type ReadResult struct {
	Index     int
	Response  *content.FetchResponse
	ElapsedMS int64
}

func (q FetchRequest) IsRead() bool {
	return (q.Method == "GET" || q.Method == "HEAD") && q.Frame == "" && q.Cookie == "" && !q.FrameSheet && !q.Font && !q.Classic && !q.Module && len(q.Body) == 0 && len(q.Imports) == 0 && q.Batch == nil
}
