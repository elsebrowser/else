package main

import (
	"errors"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

// Layout keeps the JSON envelope so the existing pipe reader can delimit
// replies before choosing a decoder. Older clients get inline JSON runs.
func (e *engine) layoutMessage(r request) (event, []byte, error) {
	if r.Geometry != "" && r.Geometry != binaryGeometry {
		return event{}, nil, errors.New("unsupported layout geometry")
	}
	reply, err := e.layoutReply(r)
	if err != nil || r.Geometry == "" {
		return reply, nil, err
	}
	data, err := ipc.EncodeGeometry(reply.Runs, reply.Links, reply.Cursors)
	if err != nil {
		return event{}, nil, err
	}
	if fg := reply.FixedLayer; fg != nil {
		suffix, err := ipc.EncodeGeometry(fg.Runs, fg.Links, fg.Cursors)
		if err != nil {
			return event{}, nil, err
		}
		fg.Bytes = len(suffix)
		fg.Runs, fg.Links, fg.Cursors = nil, nil, nil
		data = append(data, suffix...)
	}
	reply.Runs, reply.Links, reply.Cursors = nil, nil, nil
	reply.Geometry, reply.Bytes = binaryGeometry, len(data)
	return reply, data, nil
}
