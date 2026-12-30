package ipc

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"
	"testing/iotest"
	"testing/synctest"
)

func TestUploadLimit(t *testing.T) {
	s := Submission{Fields: []Field{{File: &Upload{Size: MaxUploadBytes - 1}}, {File: &Upload{Size: 1}}}}
	if n, err := s.UploadSize(); n != MaxUploadBytes || err != nil {
		t.Fatal(n, err)
	}
	for _, n := range []int64{-1, 2, 1 << 62} {
		s.Fields[1].File.Size = n
		if _, err := s.UploadSize(); err == nil {
			t.Fatal("accepted size", n)
		}
	}
}

func TestBinaryUpload(t *testing.T) {
	for _, mode := range []string{"complete", "abort", "rejected", "oversize", "truncated", "overflow"} {
		t.Run(mode, func(t *testing.T) {
			var input bytes.Buffer
			input.WriteString("{}\n")
			payload := bytes.Repeat([]byte{0, 255, 10, 13}, UploadChunk/4)
			binary.Write(&input, binary.BigEndian, uint32(len(payload)))
			input.Write(payload)
			switch mode {
			case "abort":
				binary.Write(&input, binary.BigEndian, uint32(0))
			case "oversize":
				binary.Write(&input, binary.BigEndian, uint32(UploadChunk+1))
			case "overflow":
				binary.Write(&input, binary.BigEndian, uint32(2))
				input.WriteString("ab")
			case "truncated":
				input.WriteByte(0)
			default:
				binary.Write(&input, binary.BigEndian, uint32(1))
				input.WriteByte(9)
			}
			if mode != "truncated" {
				input.WriteString("{\"type\":\"next\"}\n")
			}
			r := NewReader(iotest.OneByteReader(&input))
			s := Submission{Fields: []Field{{File: &Upload{Size: UploadChunk + 1}}}}
			if !r.Next() || r.BeginUpload(&s) != nil {
				t.Fatal("begin")
			}
			if mode == "rejected" {
				s.CloseUpload()
			} else {
				b, err := io.ReadAll(s.Stream)
				s.CloseUpload()
				if mode == "complete" {
					if !bytes.Equal(b, append(payload, 9)) || err != nil {
						t.Fatal(len(b), err)
					}
				} else if err == nil || !bytes.Equal(b, payload) {
					t.Fatal(len(b), err)
				}
			}
			var next Request
			if mode == "oversize" || mode == "overflow" || mode == "truncated" {
				if r.Next() || r.Err() == nil {
					t.Fatal("malformed binary frame accepted")
				}
			} else if !r.Next() || r.Decode(&next) != nil || next.Type != "next" {
				t.Fatal("lost pipe framing", r.Err())
			}
		})
	}
}

// With no consumer, scanner read-ahead must stay bounded even for a
// maximum-size upload. Closing the consumer lets the next command through.
func TestUploadBackpressure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		in, out := io.Pipe()
		defer in.Close()
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer out.Close()
			io.WriteString(out, "{}\n")
			frame := make([]byte, UploadChunk+4)
			binary.BigEndian.PutUint32(frame, UploadChunk)
			for range MaxUploadBytes / UploadChunk {
				if _, err := out.Write(frame); err != nil {
					return
				}
			}
			io.WriteString(out, "{\"type\":\"next\"}\n")
		}()
		reader := NewReader(in)
		s := Submission{Fields: []Field{{File: &Upload{Size: MaxUploadBytes}}}}
		if !reader.Next() || reader.BeginUpload(&s) != nil {
			t.Fatal("begin")
		}
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("input drained before HTTP read")
		default:
		}
		s.CloseUpload()
		var next Request
		if !reader.Next() || reader.Decode(&next) != nil || next.Type != "next" {
			t.Fatal("framing after early close", reader.Err())
		}
		<-done
	})
}
