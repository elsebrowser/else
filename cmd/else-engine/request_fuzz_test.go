package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

// Parse frames only. Mutated URLs and submissions must never be dispatched.
func FuzzRequest(f *testing.F) {
	for _, s := range []string{
		"{\"type\":\"layout\",\"width\":390,\"url\":\"about:welcome\"}\n",
		"{\"type\":\"tile\",\"row\":1,\"requestID\":2}\r\n{}\n",
		"{\"submission\":{\"form\":1,\"fields\":[{\"name\":\"q\",\"value\":\"abc\"}]}}\n",
		"{\"type\":\"load\"}", "bad json\n{}\npartial",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 32<<10 || bytes.Count(data, []byte{'\n'}) > 64 {
			return
		}
		lines := bytes.Split(data, []byte{'\n'})
		reader := ipc.NewReader(bytes.NewReader(data))
		for _, line := range lines[:len(lines)-1] {
			if !reader.Next() {
				t.Fatal("missing frame")
			}
			var msg request
			err := reader.Decode(&msg)
			if err == nil {
				err = reader.BeginUpload(msg.Submission)
			}
			if err == nil && !json.Valid(line) {
				t.Fatal("incorrect request framing")
			}
			if msg.Submission != nil {
				msg.Submission.CloseUpload()
				if size, err := msg.Submission.UploadSize(); size != 0 || err != nil {
					return
				}
			}
			if err == nil {
				if _, err := json.Marshal(msg); err != nil {
					t.Fatal(err)
				}
			}
		}
		if reader.Next() {
			t.Fatal("accepted unterminated frame")
		}
	})
}
