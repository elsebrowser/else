package rendererpipe

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/memo"
	"github.com/elsebrowser/else/internal/script/protocol"
)

func TestBounds(t *testing.T) {
	for _, s := range []string{`{"Type":"reply","Origin":"forged"}`, `{"Type":"reply"}{}`, `{"Type":"script","Type":"reply"}`, `{"type":"script"}`, strings.Repeat("[", 18) + strings.Repeat("]", 18)} {
		var b bytes.Buffer
		binary.Write(&b, binary.BigEndian, [2]uint32{uint32(len(s)), 0})
		b.WriteString(s)
		if _, _, err := (Pipe{In: &b}).Receive(500, 0); err == nil {
			t.Fatal("accepted", s)
		}
	}
}

func FuzzReceive(f *testing.F) {
	var b bytes.Buffer
	(Pipe{Out: &b}).Send(Message{Type: "resource", Serial: 1}, []byte{10, 0, 255})
	f.Add(b.Bytes())
	f.Add([]byte{0, 0, 0, 1, 255, 255, 255, 255})
	f.Fuzz(func(t *testing.T, data []byte) {
		p := Pipe{In: bytes.NewReader(data)}
		_, body, err := p.Receive(4096, 4096)
		if err == nil && len(body) > 4096 {
			t.Fatal("unbounded payload")
		}
	})
}

func TestResourceBatchBounds(t *testing.T) {
	for kind, limit := range map[string]int{"check": MaxChecks, "prefetch": MaxPrefetch, "startup": MaxPrefetch, "preload": 2} {
		for _, n := range []int{0, 1, limit, limit + 1} {
			var wire bytes.Buffer
			pipe := Pipe{In: &wire, Out: &wire}
			if err := pipe.Send(Message{Type: kind, Checks: make([]Check, n)}, nil); err != nil {
				t.Fatal(err)
			}
			_, _, err := pipe.Receive(MaxHeader, 0)
			if (err == nil) != (n > 0 && n <= limit) {
				t.Errorf("%s batch %d: %v", kind, n, err)
			}
		}
	}
}

func TestBoundsScript(t *testing.T) {
	for _, tc := range []struct {
		msg Message
		n   uint32
	}{
		{Message{Type: "script"}, 0},
		{Message{Type: "script"}, protocol.MaxRequest + 1},
		{Message{Type: "script", Assets: make([]Check, MaxAssets+1)}, 1},
		{Message{Type: "script", URL: strings.Repeat("x", 2<<20)}, 1},
		{Message{Type: "get", Assets: []Check{{URL: "https://example.org/"}}}, 0},
	} {
		var wire bytes.Buffer
		p := Pipe{In: &wire, Out: &wire}
		if err := p.Send(tc.msg, nil); err != nil {
			t.Fatal(err)
		}
		binary.BigEndian.PutUint32(wire.Bytes()[4:8], tc.n)
		wire.WriteByte(42)
		if _, _, err := p.Receive(MaxHeader, MaxPayload); err == nil || wire.Len() != 1 {
			t.Errorf("%s (%d bytes) accepted or read body", tc.msg.Type, tc.n)
		}
	}
}

func TestReloadHintBounds(t *testing.T) {
	key := strings.Repeat("f", 64)
	for _, test := range []struct {
		kind   string
		serial uint64
		size   int
		ok     bool
	}{
		{"bind", 1, 1, true}, {"reply", 1, memo.MaxHintBytes, true}, {"bind", 1, memo.MaxHintBytes + 1, false}, {"reply", 2, 1, false}, {"get", 1, 1, false},
	} {
		var data bytes.Buffer
		pipe := Pipe{In: &data, Out: &data}
		if err := pipe.Send(Message{Type: test.kind, Serial: test.serial, Hints: memo.Hints{key: make([]byte, test.size)}}, nil); err != nil {
			t.Fatal(err)
		}
		m, _, err := pipe.Receive(MaxHeader, 0)
		if (err == nil) != test.ok || test.ok && len(m.Hints[key]) != test.size {
			t.Fatalf("%+v: %v", test, err)
		}
	}
}
