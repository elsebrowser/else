package client

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Only regular native tabs opt in. The service supplies a dedicated
// directory in its container. Renderers never receive its path.
func (c *Client) SetFontCache(dir string) { c.fontDir = dir }

const (
	fontDiskBudget   = 32 << 20
	scriptDiskBudget = 64 << 20
	diskHeaderLimit  = 64 << 10
)

type diskMetadata struct {
	Encoded int64
	Key     string
	Header  http.Header
	Until   time.Time
}

type diskFile string

func (t cacheTransport) file(req *http.Request, k cacheKey) diskFile {
	if t.diskDir == "" || k.partition == "" || req.URL.Scheme != "https" || len(req.Header.Values("Cookie")) != 0 {
		return ""
	}
	suffix := ".font"
	if k.kind == "Script" || k.kind == "Module" {
		suffix = ".js-cache"
	} else if k.kind != "Font" {
		return ""
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{k.partition, k.kind, k.address, k.accept, req.UserAgent(), k.variant}, "\x00")))
	return diskFile(filepath.Join(t.diskDir, fmt.Sprintf("%x%s", sum, suffix)))
}

func (file diskFile) limit() int64 {
	if strings.HasSuffix(string(file), ".font") {
		return MaxFontBytes
	}
	return MaxScriptBytes
}

func (file diskFile) read() *cacheEntry {
	if file == "" {
		return nil
	}
	f, err := os.Open(string(file))
	if err != nil {
		return nil
	}
	defer f.Close()
	// Bind metadata and body to the request key and reject corrupt entries.
	data, err := io.ReadAll(io.LimitReader(f, file.limit()+diskHeaderLimit+sha256.Size+1))
	if err != nil || len(data) <= sha256.Size {
		return nil
	}
	payload, digest := data[:len(data)-sha256.Size], data[len(data)-sha256.Size:]
	if sha256.Sum256(payload) != [sha256.Size]byte(digest) {
		return nil
	}
	meta, body, ok := bytes.Cut(payload, []byte{'\n'})
	var entry diskMetadata
	if !ok || len(meta) >= diskHeaderLimit || len(body) == 0 || int64(len(body)) > file.limit() || json.Unmarshal(meta, &entry) != nil || entry.Header == nil || checkFields(entry.Header) != nil ||
		entry.Key != filepath.Base(string(file)) || entry.Encoded < 0 || entry.Encoded > 2*file.limit() {
		return nil
	}
	now := time.Now()
	if entry.Until.After(now) {
		os.Chtimes(string(file), now, now)
	}
	return &cacheEntry{header: entry.Header, body: body, until: entry.Until, encoded: entry.Encoded}
}

func (file diskFile) write(h http.Header, body []byte, until time.Time, encoded int64) {
	if file == "" || len(body) == 0 || int64(len(body)) > file.limit() || len(h.Values("Set-Cookie")) != 0 || len(h.Values("Set-Cookie2")) != 0 {
		return
	}
	for _, v := range strings.Split(strings.ToLower(strings.Join(h.Values("Cache-Control"), ",")), ",") {
		name, _, _ := strings.Cut(v, "=")
		if strings.TrimSpace(name) == "private" {
			return
		}
	}
	for _, v := range strings.Split(strings.ToLower(strings.Join(h.Values("Vary"), ",")), ",") {
		if strings.TrimSpace(v) == "cookie" {
			return
		}
	}
	// Keep validators and response policy, not arbitrary tracking headers.
	header := make(http.Header)
	for _, name := range []string{"Cache-Control", "Date", "Expires", "Age", "ETag", "Last-Modified", "Vary", "Content-Type", "Content-Encoding", "X-Content-Type-Options", "Access-Control-Allow-Origin", "Cross-Origin-Resource-Policy", "Content-Security-Policy"} {
		if values := h.Values(name); len(values) > 0 {
			header[http.CanonicalHeaderKey(name)] = values
		}
	}
	meta, err := json.Marshal(diskMetadata{Header: header, Until: until, Encoded: encoded, Key: filepath.Base(string(file))})
	if err != nil || len(meta) >= diskHeaderLimit {
		return
	}
	dir := filepath.Dir(string(file))
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	f, err := os.CreateTemp(dir, ".writing-")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	hash := sha256.New()
	dst := io.MultiWriter(f, hash)
	if _, err = dst.Write(append(meta, '\n')); err == nil {
		if _, err = dst.Write(body); err == nil {
			_, err = f.Write(hash.Sum(nil))
		}
	}
	if f.Close() != nil || err != nil || os.Rename(f.Name(), string(file)) != nil {
		return
	}
	if filepath.Ext(string(file)) == ".font" {
		trimDisk(dir, ".font", fontDiskBudget)
	} else {
		trimDisk(dir, ".js-cache", scriptDiskBudget)
	}
}

// Evict least recently used files first. A zero budget clears all published entries.
func trimDisk(dir, suffix string, budget int64) {
	if dir == "" {
		return
	}
	entries, _ := os.ReadDir(dir)
	var files []os.FileInfo
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".writing-") {
			// Discard interrupted writes after a crash or an explicit clear.
			if info, err := e.Info(); err == nil && (budget == 0 || time.Since(info.ModTime()) > time.Hour) {
				os.Remove(filepath.Join(dir, e.Name()))
			}
			continue
		}
		if !strings.HasSuffix(e.Name(), suffix) || !e.Type().IsRegular() {
			continue
		}
		if info, err := e.Info(); err == nil {
			files = append(files, info)
		}
	}
	slices.SortFunc(files, func(a, b os.FileInfo) int { return b.ModTime().Compare(a.ModTime()) })
	for i, f := range files {
		budget -= f.Size()
		if budget < 0 || i >= 512 {
			os.Remove(filepath.Join(dir, f.Name()))
		}
	}
}

// ClearFontCache removes persistent entries from the service cache directory.
func ClearFontCache(dir string) { trimDisk(dir, ".font", 0) }

func ClearScriptCache(dir string) { trimDisk(dir, ".js-cache", 0) }
