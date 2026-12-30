package wire

import (
	"bytes"
	"encoding/gob"
	"encoding/json"
	"image"
	"io"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"
)

func TestExchange(t *testing.T) {
	req := protocol.Request{Window: protocol.Window{FetchLimit: 2}}
	const call = "{\"URL\":\"/data\",\"Method\":\"GET\"}\n"
	const done = "[{\"Depth\":1,\"Type\":3,\"Data\":\"html\"}]\n"
	var input bytes.Buffer
	count := 0
	tree, err := Exchange(&input, strings.NewReader(call+call+done), req, func(q protocol.FetchRequest) *content.FetchResponse {
		if q.URL != "/data" || q.Method != "GET" {
			t.Fatal(q)
		}
		count++
		if count == 2 {
			return nil
		}
		return &content.FetchResponse{Status: 404, Body: []byte("missing")}
	})
	if err != nil || len(tree) != 1 || count != 2 {
		t.Fatal(err, count)
	}
	decoder := json.NewDecoder(&input)
	var initial protocol.Request
	var result *content.FetchResponse
	if gob.NewDecoder(&input).Decode(&initial) != nil || decoder.Decode(&result) != nil || result.Status != 404 || string(result.Body) != "missing" || decoder.Decode(&result) != nil || result != nil {
		t.Error("bad reply")
	}
	for _, bad := range []string{done + call, call + call + call + done, call, `{"Origin":"forged"}`, `{}{}`, `{"URL":"` + strings.Repeat("x", protocol.MaxFetchMessage) + `"}`} {
		if _, err := Exchange(&input, strings.NewReader(bad), req, func(protocol.FetchRequest) *content.FetchResponse { return nil }); err == nil {
			t.Errorf("accepted %.50q", bad)
		}
	}
}

func TestWorkerInput(t *testing.T) {
	u, _ := url.Parse("https://example.org/a%2Fb/style.css?rev=1")
	sheet := &content.Document{URL: u, Body: []byte("p{color:red}"), Links: []string{"private"}, HistoryCookies: [32]byte{1}}
	font := &content.Document{Body: []byte{0, 1, 255}, MediaType: "font/woff2", HistoryCookies: [32]byte{2}}
	req := protocol.Request{
		Window: protocol.Window{Width: 390, ImportLimit: 3,
			Sheets: map[string]*content.Document{"missing": nil, "style": sheet, "empty": {}},
			Fonts:  map[string]*content.Document{"absent": nil, "font": font},
			Images: map[string]image.Point{"cover": image.Pt(400, 600)},
		},
		Scripts: []protocol.Script{{Code: "a\nb", Element: 1}, {URL: "https://example.org/a.js", Module: true}},
		Tree:    protocol.Tree{{Depth: 1, Type: 3, Data: "div"}, {Depth: 2, Type: 1, Data: "x\x00✓"}},
	}
	var input bytes.Buffer
	if err := WriteRequest(&input, req); err != nil {
		t.Fatal(err)
	}
	var got protocol.Request
	if err := gob.NewDecoder(&input).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(req.Window.Sheets) != 3 || sheet.HistoryCookies[0] != 1 || font.HistoryCookies[0] != 2 {
		t.Fatal("host document mutated")
	}
	req.Window.Sheets = map[string]*content.Document{"style": {URL: u, Body: sheet.Body}, "empty": {}}
	req.Window.Fonts = map[string]*content.Document{"font": {Body: font.Body, MediaType: font.MediaType}}
	if !reflect.DeepEqual(got, req) {
		t.Fatalf("unexpected request %#v", got)
	}
}

func TestWorkerRequestRejectedBeforeFetch(t *testing.T) {
	for _, line := range []string{
		`{"URL":"/","Method":"GET","FrameSheet":true,"Credentials":"omit"}`,
		`{"URL":"/","Method":"GET","FrameSheet":true,"Frame":"document","Credentials":"omit"}`,
		`{"URL":"/","Method":"GET","FrameSheet":true,"Frame":"child","Credentials":"include"}`,
		`{"URL":"/","Method":"POST","FrameSheet":true,"Frame":"child","Credentials":"omit"}`,
		`{"URL":"/","Method":"TRACE"}`, `{"Method":"GET"}`, `{"URL":"/","Method":"GET","Body":"eA=="}`, `{"URL":"/","Method":"POST","Module":true}`,
		`{"URL":"https://other.example/","Method":"GET","Cookie":"get"}`,
		`{"URL":"","Method":"GET","Cookie":"set"}`,
		`{"URL":"","Method":"GET","Cookie":"get","Classic":true}`,
		`{"URL":"/","Method":"GET","Credentials":"invalid"}`,
		`{"URL":"","Method":"GET","Frame":"document","Cookie":"get"}`,
		`{"URL":"/","Method":"POST","Frame":"document"}`,
		`{"URL":"/","Method":"GET","Frame":"document","Classic":true}`,
		`{"URL":null,"Method":"GET"}`, `{"url":"/","Method":"GET"}`,
		`{"URL":"/","Method":"GET","Module":null}`,
		`{"URL":"/","Method":"GET","Origin":"forged"}`,
		`{"URL":"/","URL":"/other","Method":"GET"}`,
		`{"URL":"/","Method":"GET","Classic":true,"Module":true}`,
		`{"URL":"/","Method":"HEAD","Module":true}`,
		`{"URL":"/","Method":"POST","Font":true}`,
		`{"URL":"/","Method":"GET","Font":true,"Classic":true}`,
		`{"URL":"/","Method":"GET","Font":true,"Frame":"document"}`,
		`{"URL":"/","Method":"GET","Font":true,"Headers":[["Accept","*/*"]]}`,
		`{"URL":"/","Method":"GET","Imports":["/a"]}`,
		`{"URL":"/","Method":"GET","Classic":true,"Imports":["/a"]}`,
		`{"URL":"/","Method":"GET","Module":true,"Imports":[null]}`,
		`{"URL":"/","Method":"GET","Module":true,"Imports":["/a"]}`, // Only one request left.
		`{"URL":"/","Method":"GET"}{}`,
		"{\"URL\":\"\xff\",\"Method\":\"GET\"}",
	} {
		if _, err := replies(line+"\n[]\n", func(protocol.FetchRequest) *content.FetchResponse {
			t.Fatalf("forwarded %q", line)
			return nil
		}); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
}

func TestWorkerFrameOrder(t *testing.T) {
	const get = `{"URL":"/","Method":"GET"}`
	const module = `{"URL":"/","Method":"GET","Module":true}` + "\n"
	for _, tc := range []struct {
		wire    string
		allowed int
	}{
		{get, 0}, {"[]", 0}, {"[]\n[]\n", 0}, {"[]\n" + get + "\n", 0},
		{module + module + "[]\n", 1}, {get + "\n" + get + "\n[]\n", 1},
	} {
		calls := 0
		_, err := replies(tc.wire, func(protocol.FetchRequest) *content.FetchResponse { calls++; return nil })
		if err == nil || calls != tc.allowed {
			t.Errorf("%q: err %v, calls %d", tc.wire, err, calls)
		}
	}
}

func replies(wire string, fetch protocol.Fetch) ([]byte, error) {
	c := New(io.Discard, strings.NewReader(wire), 1, 1)
	return c.last(fetch)
}

func TestSupervisedReadBatch(t *testing.T) {
	const get = `{"Method":"GET","URL":"/a"}`
	for _, test := range []struct {
		other string
		limit int
		valid bool
	}{
		{get, 2, true}, {get, 1, false},
		{`{"Method":"POST","URL":"/write"}`, 2, false},
		{`{"Method":"GET","URL":"/script","Classic":true}`, 2, false},
		{`{"Method":"GET","URL":"","Cookie":"get"}`, 2, false},
		{`{"Method":"GET","URL":"/child","Frame":"document"}`, 2, false},
		{`{"Method":"GET","URL":"/a","Credentials":"bad"}`, 2, false},
	} {
		raw := `{"Reads":[` + get + "," + test.other + `]}` + "\n[]\n"
		c := New(io.Discard, strings.NewReader(raw), test.limit, 0)
		c.Note = func(protocol.Note) {}
		called := false
		_, err := c.Reply(func(q protocol.FetchRequest) *content.FetchResponse {
			called = true
			q.Batch.Results = []protocol.ReadResult{{Index: 1}, {Index: 0}}
			return nil
		})
		if called != test.valid || (err == nil) != test.valid || test.valid && c.remaining != 0 {
			t.Errorf("%+v: called %v, remaining %d, error %v", test, called, c.remaining, err)
		}
	}
}
