package sheet

import "testing"

func TestImportAndNamespace(t *testing.T) {
	if in, ok := ReadImport(`url("a.css") layer(base) supports(display: grid) screen`); !ok || in.Address != "a.css" || *in.Layer != "base" || *in.Supports != "display: grid" || len(in.Media) != 1 {
		t.Errorf("import is %+v, %v", in, ok)
	}
	if prefix, uri, ok := ReadNamespace(`svg url(urn:x)`); !ok || prefix != "svg" || uri != "urn:x" {
		t.Errorf("namespace is %q %q %v", prefix, uri, ok)
	}
}
