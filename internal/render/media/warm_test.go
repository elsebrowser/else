package media

import (
	"bytes"
	"encoding/binary"
	"io"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/worker"
)

// Hold the first reply until a format consumer has joined the probe.
func TestWarmImages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		prev, open := content.NativeImages, worker.Open
		defer func() { content.NativeImages, worker.Open = prev, open }()
		in, out := io.Pipe()
		defer out.Close()
		var requests bytes.Buffer
		launches := 0
		worker.Open = func(kind worker.Kind) (*worker.Pipes, error) {
			launches++
			return worker.NewPipes(nopWriteCloser{&requests}, in, io.NopCloser(bytes.NewReader(nil))), nil
		}
		defer Install()()
		WarmImages([]byte("<p>Text only</p>"))
		synctest.Wait()
		if launches != 0 {
			t.Fatal("started a worker for plain text")
		}
		WarmImages([]byte("<img src=a>"))
		synctest.Wait()
		if launches != 1 || requests.Len() == 0 {
			t.Fatal("first probe did not start during parsing")
		}
		WarmImages([]byte("<img src=b>"))
		var formats []string
		go func() { formats = content.NativeImages.Formats() }()
		synctest.Wait()
		if formats != nil {
			t.Fatal("published formats before the checks finished")
		}

		var reply []byte
		for range 4 {
			reply = binary.BigEndian.AppendUint32(reply, 64)
		}
		reply = append(reply, bytes.Repeat([]byte{255, 0, 0, 255}, 64*64)...)
		if _, err := out.Write(bytes.Repeat(reply, len(imageFormats))); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if launches != 1 || !Ready() || !slices.Equal(formats, content.NativeImages.Formats()) || !slices.Contains(formats, "image/gif") {
			t.Fatalf("launches %d, formats %v", launches, formats)
		}
		BindImages(content.NativeImages, nil)
		if !Ready() || launches != 1 {
			t.Fatal("clear lost cached codec results")
		}
	})
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

func TestShutdownDuringWarmImages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		prev, open := content.NativeImages, worker.Open
		defer func() { content.NativeImages, worker.Open = prev, open }()
		in, out := io.Pipe()
		defer out.Close()
		worker.Open = func(worker.Kind) (*worker.Pipes, error) {
			return worker.NewPipes(nopWriteCloser{io.Discard}, in, io.NopCloser(bytes.NewReader(nil))), nil
		}
		shutdown := Install()
		WarmImages([]byte("<style>body{background:url(bg)}</style>"))
		synctest.Wait()
		start := time.Now()
		shutdown()
		if time.Since(start) != 0 {
			t.Fatal("shutdown waited for the codec timeout")
		}
		if _, err := out.Write([]byte{1}); err != io.ErrClosedPipe {
			t.Fatalf("probe pipe still open: %v", err)
		}
	})
}

// The first message to the worker must contain the requested picture.
func TestDirectImageDecode(t *testing.T) {
	prev, open := content.NativeImages, worker.Open
	defer func() { content.NativeImages, worker.Open = prev, open }()
	var sent bytes.Buffer
	worker.Open = func(worker.Kind) (*worker.Pipes, error) {
		// A zero header is a normal decode rejection.
		return worker.NewPipes(nopWriteCloser{&sent}, io.NopCloser(bytes.NewReader(make([]byte, 16))), io.NopCloser(bytes.NewReader(nil))), nil
	}
	defer Install()()
	if !slices.Contains(SupervisedFormats(content.NativeImages), "image/avif") || sent.Len() != 0 {
		t.Fatal("format selection touched the helper")
	}
	doc := &content.Document{MediaType: "image/avif", Body: []byte("invalid")}
	if doc.DecodeNative(t.Context(), 1, 1) != nil || sent.Len() != 16+len(doc.Body) || !bytes.Equal(sent.Bytes()[16:], doc.Body) {
		t.Fatalf("unexpected native decode, sent %d bytes", sent.Len())
	}
}
