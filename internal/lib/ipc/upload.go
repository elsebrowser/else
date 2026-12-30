package ipc

import (
	"encoding/binary"
	"errors"
	"io"
)

const (
	MaxUploadBytes = 100 << 20
	UploadChunk    = 64 << 10
)

func (s *Submission) UploadSize() (int64, error) {
	var total int64
	if s != nil {
		for _, field := range s.Fields {
			if f := field.File; f != nil {
				if f.Size < 0 || f.Size > MaxUploadBytes-total {
					return 0, errors.New("invalid upload size (100 MiB aggregate limit)")
				}
				total += f.Size
			}
		}
	}
	return total, nil
}

func (s *Submission) CloseUpload() {
	if s != nil && s.Stream != nil {
		s.Stream.Close()
	}
}

// After a command declaring file bytes, read big-endian length-prefixed
// chunks in field order. A zero length aborts the rest of this submission.
// Never interpret a malformed or truncated binary frame as a JSON command.
func splitChunk(data []byte, eof bool) (int, []byte, error) {
	if len(data) >= 4 {
		n := binary.BigEndian.Uint32(data)
		if n > UploadChunk {
			return 0, nil, errors.New("oversized upload chunk")
		}
		end := 4 + int(n)
		if len(data) >= end {
			return end, data[4:end], nil
		}
	}
	if eof {
		return 0, nil, io.ErrUnexpectedEOF
	}
	return 0, nil, nil
}

// One goroutine owns the scanner until Next joins it. The unbuffered pipe
// blocks on the HTTP reader. On early rejection drain only this frame sequence
// so a subsequent command starts on its original boundary.
func (r *Reader) BeginUpload(s *Submission) error {
	size, err := s.UploadSize()
	if err != nil {
		r.err = err
		return err
	}
	if size == 0 {
		return nil
	}
	reader, writer := io.Pipe()
	s.Stream = reader
	r.pending = make(chan error, 1)
	go func() { r.pending <- r.pump(writer, size) }()
	return nil
}

func (r *Reader) pump(w *io.PipeWriter, left int64) (err error) {
	r.binary = true
	defer func() { r.binary = false; w.CloseWithError(err) }()
	for left > 0 {
		if !r.lines.Scan() {
			if err := r.lines.Err(); err != nil {
				return err
			}
			return io.ErrUnexpectedEOF
		}
		chunk := r.lines.Bytes()
		if len(chunk) == 0 {
			w.CloseWithError(errors.New("upload interrupted"))
			return nil
		}
		if int64(len(chunk)) > left {
			return errors.New("upload exceeds declared size")
		}
		_, _ = w.Write(chunk) // A closed reader means the request finished early.
		left -= int64(len(chunk))
	}
	return nil
}
