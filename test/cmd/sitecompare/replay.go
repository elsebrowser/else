package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/network/snapshot"
)

type viewKey struct {
	url  string
	size image.Point
}

type recording struct {
	dir, sizes string
	urls       []string
	scale      int
	blockAds   bool
	rows       map[viewKey]result
	skip       map[string]string
}

func localFile(name string) bool {
	return filepath.IsLocal(name) && filepath.Base(name) == name && name != "."
}

func readRecording(dir string) (*recording, error) {
	if dir == "latest" {
		b, err := os.ReadFile(filepath.Join(recordings, "latest-recording.txt"))
		if err != nil || !localFile(strings.TrimSpace(string(b))) {
			return nil, fmt.Errorf("no recorded suite yet, run make compare-live once")
		}
		dir = filepath.Join(recordings, strings.TrimSpace(string(b)))
	}
	rows, err := readResults(filepath.Join(dir, "results.json"))
	if err != nil {
		return nil, err
	}
	rec := &recording{dir: filepath.Clean(dir), rows: make(map[viewKey]result)}
	var sizes []string
	recorded := false
	for _, r := range rows {
		if len(rec.urls) == 0 {
			rec.scale, rec.blockAds = r.Scale, r.AdBlocking
		}
		key := viewKey{r.URL, image.Pt(r.Width, r.Height)}
		if _, ok := rec.rows[key]; ok || r.Scale != rec.scale || r.AdBlocking != rec.blockAds || r.Replay != "" && r.Replay != "Chrome HAR" || r.Saved {
			return nil, fmt.Errorf("inconsistent live recording")
		}
		if !slices.Contains(rec.urls, r.URL) {
			rec.urls = append(rec.urls, r.URL)
		}
		if r.URL == rec.urls[0] {
			sizes = append(sizes, fmt.Sprintf("%dx%d", r.Width, r.Height))
		}
		if r.Snapshot != "" {
			recorded = true
		}
		rec.rows[key] = r
	}
	if !recorded {
		return nil, fmt.Errorf("run has no response archives, capture with -record first")
	}
	rec.sizes = strings.Join(sizes, ",")
	if b, err := os.ReadFile(filepath.Join(dir, "unscored.json")); err == nil {
		if err = json.Unmarshal(b, &rec.skip); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return rec, nil
}

type replayImage struct {
	image.Image
	encoded []byte
}

// Keep the bytes we actually decoded so the report can reuse the PNG.
// Large files still stream through the normal decoder without retaining
// another copy alongside the decoded pixels.
func decodeReplayImage(f *os.File) (*replayImage, error) {
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > 8<<20 {
		img, err := decodeReference(f)
		if err != nil {
			return nil, err
		}
		return &replayImage{Image: img}, nil
	}
	data := make([]byte, stat.Size())
	if _, err := io.ReadFull(f, data); err != nil {
		return nil, err
	}
	return decodeScreenshot(data)
}

// Live Chrome captures and small replay files can go straight to the report.
func decodeScreenshot(data []byte) (*replayImage, error) {
	src := bytes.NewReader(data)
	img, err := decodeReference(src)
	if err != nil {
		return nil, err
	}
	// Do not copy anything following the PNG end marker.
	return &replayImage{img, data[:len(data)-src.Len()]}, nil
}

func (r *recording) archive(row result) ([]byte, error) {
	if !localFile(row.Snapshot) {
		return nil, fmt.Errorf("invalid snapshot filename")
	}
	f, err := os.OpenInRoot(r.dir, row.Snapshot)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, snapshot.MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > snapshot.MaxBytes {
		return nil, fmt.Errorf("invalid archive size")
	}
	return data, nil
}

func (r *recording) reference(row result) (*replayImage, error) {
	if !localFile(row.Chrome.File) {
		return nil, fmt.Errorf("invalid Chrome filename")
	}
	f, err := os.OpenInRoot(r.dir, row.Chrome.File)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return decodeReplayImage(f)
}

func writeReplayIndex(out, dir string, skip map[string]string) error {
	if len(skip) > 0 {
		b, err := json.Marshal(skip)
		if err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(dir, "unscored.json"), b, 0600); err != nil {
			return err
		}
	}
	return writeIndex(out, filepath.Base(dir))
}

// A reviewed, pre-rendered PNG can supplement a blank script-free view.
// The default replay can use this image without executing any scripts.
func (r *recording) scriptedReference(row result, original image.Image) (capture, *replayImage, error) {
	if row.Unscored != "Blank Chrome viewport" || !whiteViewport(original) {
		return capture{}, nil, nil
	}
	root, err := os.OpenRoot(r.dir)
	if err != nil {
		return capture{}, nil, err
	}
	defer root.Close()
	data, err := root.ReadFile("scripted-references.json")
	if os.IsNotExist(err) {
		return capture{}, nil, nil
	}
	if err != nil {
		return capture{}, nil, err
	}
	var refs map[string]capture
	if err = json.Unmarshal(data, &refs); err != nil {
		return capture{}, nil, err
	}
	ref, ok := refs[row.Chrome.File]
	if !ok {
		return capture{}, nil, nil
	}
	if !localFile(ref.File) || ref.HTML == "" || ref.FinalURL == "" || ref.HTML != row.Else.HTML || ref.FinalURL != row.Else.FinalURL || ref.Error != "" {
		return capture{}, nil, fmt.Errorf("invalid scripted reference for %s", row.Chrome.File)
	}
	f, err := root.Open(ref.File)
	if err != nil {
		return capture{}, nil, err
	}
	defer f.Close()
	img, err := decodeReplayImage(f)
	if err != nil {
		return capture{}, nil, err
	}
	if img.Bounds().Size() != image.Pt(row.Width, row.Height).Mul(row.Scale) || whiteViewport(img) {
		return capture{}, nil, fmt.Errorf("blank or incorrectly sized scripted reference %s", ref.File)
	}
	ref.Scripted = true
	return ref, img, nil
}
