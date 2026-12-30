package client

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

// ErrDownloaded ends navigation before the session commits a page or history entry.
var ErrDownloaded = errors.New("download complete")

func downloadName(resp *http.Response) (string, bool) {
	disposition, params, _ := mime.ParseMediaType(resp.Header.Get("Content-Disposition"))
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	name := params["filename"]
	if name == "" {
		name = path.Base(resp.Request.URL.Path)
	}
	if disposition == "attachment" || strings.HasPrefix(kind, "image/") ||
		strings.HasPrefix(kind, "application/vnd.openxmlformats-officedocument.") ||
		strings.HasPrefix(kind, "application/vnd.oasis.opendocument.") ||
		strings.HasPrefix(kind, "application/vnd.ms-") {
		return name, true
	}
	switch kind {
	case "application/pdf", "application/msword", "application/rtf", "text/rtf", "text/csv", "application/epub+zip",
		"application/octet-stream", "application/zip", "application/x-zip-compressed", "application/gzip", "application/x-gzip",
		"application/x-tar", "application/x-7z-compressed", "application/vnd.rar", "application/x-rar-compressed",
		"application/x-bzip2", "application/x-xz", "application/zstd":
		return name, true
	}
	return "", false
}

// DownloadOffer ends navigation like ErrDownloaded, with nothing saved. The
// user is asked, and the navigation is sent again to fetch the file.
type DownloadOffer struct {
	Name   string
	Origin string
	Size   int64 // zero if the server gave no length
}

func (DownloadOffer) Error() string { return "download offered" }

// Event describes the offer to the app.
func (d DownloadOffer) Event(id int64) ipc.Event {
	return ipc.Event{Type: "downloadOffer", RequestID: id, Title: d.Name, URL: d.Origin, Size: d.Size}
}

type DownloadHandler func(name string, body io.Reader) error

var errDownloadSize = errors.New("download is too large")

// downloadBody counts bytes after HTTP decompression, as a small compressed
// body can otherwise fill the disk.
type downloadBody struct {
	body io.Reader
	left int64
}

func (d *downloadBody) Read(p []byte) (int, error) {
	if d.left < 0 {
		return 0, errDownloadSize
	}
	if int64(len(p)) > d.left {
		p = p[:d.left+1]
	}
	n, err := d.body.Read(p)
	d.left -= int64(n)
	if d.left < 0 {
		return 0, errDownloadSize
	}
	return n, err
}
