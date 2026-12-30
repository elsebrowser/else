// Package fixture locates offline data for suites run from test/<suite>.
package fixture

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/elsebrowser/else/internal/render/raster"
)

// renders is where make renders writes pictures of the saved pages.
const renders = "../../testdata/renders"

var WriteRenders = flag.Bool("renders", false, "write sample PNGs to testdata/renders")

// Dir returns a folder of saved pages in the Git-ignored testdata
// folder, skipping the test on a checkout that does not have it.
func Dir(t testing.TB, name string) string {
	t.Helper()
	dir := filepath.Join("..", "..", "testdata", "fixtures", name)
	if _, err := os.Stat(dir); err != nil {
		t.Skip("no " + dir)
	}
	return dir
}

// Save writes a named PNG alongside the other offline renders.
func Save(t *testing.T, name string, c *raster.Canvas) {
	t.Helper()
	path := filepath.Join(renders, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.PNG(f); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
