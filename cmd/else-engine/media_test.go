package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
)

func TestMediaInspection(t *testing.T) {
	previous := content.NativeImages
	defer func() { content.NativeImages = previous }()
	content.NativeImages = nil
	e := newTab(t)
	reply := e.exchange(request{Type: "media", RequestID: 10})
	var report sourceView
	if reply.header.Type != "media" || reply.header.RequestID != 10 || reply.header.Bytes != len(reply.data) || json.Unmarshal(reply.data, &report) != nil || !strings.Contains(report.Text, "unavailable") || report.Spans == nil {
		t.Fatalf("unexpected media inspection %+v", reply.header)
	}
}
