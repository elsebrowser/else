package font

import (
	"testing"

	"github.com/elsebrowser/else/internal/render/typography"
)

func TestNamedFallbacks(t *testing.T) {
	for _, family := range []string{"raleway", "inter", "tinos", "atkinson hyperlegible"} {
		t.Run(family, func(t *testing.T) {
			key := Key{Family: family}
			regular := key.SystemFace()
			if len(regular) == 0 || regular[0].Font == nil || regular[0].Font != key.SystemFace()[0].Font {
				t.Fatal("missing or not shared")
			}
			faces := Faces{key: regular}
			r := Request{Families: "Missing, \"" + family + "\", serif", Weight: 400}
			c := faces.Match(r, nil, SpaceSample)
			if c.Family != family || c.Weight != 400 || c.Web != regular[0].Font || !c.Web.Has('A') || !c.Web.Has('é') {
				t.Fatal("regular fallback", c)
			}
			r.Weight = 700
			bold := faces.Match(r, nil, SpaceSample)
			if bold.Web == nil || bold.Weight != 700 || (bold.Web != c.Web) != (family == "atkinson hyperlegible" || family == "tinos") {
				t.Fatal("bold fallback", bold)
			}
			r.Italic = true
			italic := Key{family, true}
			faces[italic] = italic.SystemFace()
			synthesised := family != "inter"
			if slant := faces.Match(r, nil, SpaceSample); slant.Upright != synthesised || slant.Web == nil || (slant.Web == bold.Web) != synthesised {
				t.Fatal("italic fallback", slant)
			}
			// A late face must take precedence even across the style boundary.
			author := new(typography.WebFont)
			faces[key] = append(faces[key], FaceRange{Min: 400, Max: 400, Font: author})
			r.Styles = [3]FaceStyle{ItalicFace, ObliqueFace, NormalFace}
			if got := faces.Match(r, nil, SpaceSample); got.Web != author {
				t.Fatal("masked author face", got)
			}
			r.Families = "sans-serif, " + family
			if got := faces.Match(r, nil, SpaceSample); got.Web != nil {
				t.Fatal("replaced generic", got)
			}
		})
	}
}

func TestGenericFallbacks(t *testing.T) {
	// Simulate both installed and missing collections on every platform.
	systemFaces.Lock()
	previous := systemFaces.loaded
	systemFaces.loaded = make(map[Key][]FaceRange)
	systemFaces.Unlock()
	defer func() {
		systemFaces.Lock()
		systemFaces.loaded = previous
		systemFaces.Unlock()
	}()

	for _, tc := range []struct{ generic, file, named, fallback string }{
		{"sans-serif", "Helvetica", "helvetica", "inter"},
		{"serif", "Times", "times", "tinos"},
	} {
		for _, italic := range []bool{false, true} {
			key := Key{tc.generic, italic}
			file := Key{tc.file, italic}
			installed := &typography.WebFont{System: true}
			systemFaces.loaded[file] = []FaceRange{{Font: installed}}
			if got := key.SystemFace(); len(got) != 1 || got[0].Font != installed {
				t.Fatalf("%v displaced installed face", key)
			}
			systemFaces.loaded[file] = nil
			got := key.SystemFace()
			want := Key{tc.fallback, italic}.SystemFace()
			if len(got) != len(want) || len(want) == 0 {
				t.Fatalf("%v missing %s fallback", key, tc.fallback)
			}
			for i, f := range got {
				if f.Font != want[i].Font || f.Min != want[i].Min || f.Max != want[i].Max || f.Upright != want[i].Upright || f.Style != want[i].Style || f.Author() {
					t.Fatalf("%v incorrect %s fallback face %d", key, tc.fallback, i)
				}
			}
			if explicit := (Key{tc.named, italic}).SystemFace(); len(explicit) != 0 {
				t.Fatalf("fallback leaked into explicit %s", tc.named)
			}
		}
	}
}

func TestCompleteVariableFamilies(t *testing.T) {
	for _, tc := range []struct {
		name      string
		low, high int
		sample    string
	}{
		{"source code pro", 200, 900, "Aéệ→"},
		{"source sans 3", 200, 900, "AéΩЖệ"},
		{"inter", 100, 900, "AéΩЖệ"},
		{"roboto", 100, 900, "AéΩЖệ"},
		{"open sans", 300, 800, "AéΩЖאבệ"},
		{"lora", 400, 700, "AéЖ"},
		{"libre baskerville", 400, 700, "Aé"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			regular := Key{Family: tc.name}.SystemFace()
			italic := Key{Family: tc.name, Italic: true}.SystemFace()
			if len(regular) != 1 || len(italic) != 1 || regular[0].Font == italic[0].Font || italic[0].Style != ItalicFace {
				t.Fatal("missing distinct upright and italic faces")
			}
			for _, f := range []FaceRange{regular[0], italic[0]} {
				if f.Author() || f.Upright || !f.Complete || f.Min != tc.low || f.Max != tc.high {
					t.Fatal(f)
				}
				if low, high, ok := f.Font.AxisRange("wdth"); (tc.name == "open sans" || tc.name == "roboto") && (!ok || low != 75 || high != 100) {
					t.Fatal("width axis", low, high)
				}
				for _, r := range tc.sample {
					if !f.Font.Has(r) {
						t.Errorf("missing %q", r)
					}
				}
			}
		})
	}
}

func TestBundledAliases(t *testing.T) {
	for _, tc := range []struct {
		name, family string
		weight       int
		italic       bool
	}{
		{"oswaldvariable", "oswald", 0, false}, {"bebasneue-regular", "bebas neue", 400, false}, {"abrilfatface", "abril fatface", 0, false},
		{"roboto-blackitalic", "roboto", 900, true}, {"robotovariable", "roboto", 0, false},
		{"librebaskerville", "libre baskerville", 0, false}, {"librebaskerville-bolditalic", "libre baskerville", 700, true},
		{"loravariable", "lora", 0, false}, {"lora-semibold", "lora", 600, false},
		{"opensans", "open sans", 0, false}, {"open sans web", "open sans", 0, false},
		{"opensans-bold", "open sans", 700, false}, {"opensanssemibolditalic", "open sans", 600, true},
		{"inter-mediumitalic", "inter", 500, true}, {"intervariable", "inter", 0, false}, {"inter var", "inter", 0, false},
		{"atkinsonhyperlegible-bold", "atkinson hyperlegible", 700, false},
		{"plexmono", "ibm plex mono", 0, false}, {"sourcesansprobold", "source sans 3", 700, false},
		{"sourcecodepro", "source code pro", 0, false}, {"sourcecodepro-mediumitalic", "source code pro", 500, true},
		{"source sans pro", "source sans 3", 0, false}, {"sourcesans3-semibolditalic", "source sans 3", 600, true},
		{"sourcesansproitalic", "source sans 3", 400, true}, {"source sans pro web", "source sans 3", 0, false},
	} {
		k := Key{Family: tc.name}
		target, w := k.alias()
		if target.Family != tc.family || target.Italic != tc.italic || w != tc.weight {
			t.Fatal(tc.name, target, w)
		}
		got := k.SystemFace()
		base := target.Bundled()
		if len(base) == 0 {
			if len(got) != 0 {
				t.Fatal("invented face", tc.name)
			}
			continue
		}
		if len(got) == 0 || tc.weight != 0 && (got[0].Min != tc.weight || got[0].Max != tc.weight) {
			t.Fatal(tc.name, got)
		}
		found := false
		for _, b := range base {
			found = found || b.Font == got[0].Font
		}
		if !found {
			t.Fatal("different face", tc.name)
		}
	}
	for _, name := range []string{"open sans condensed", "inter fallback", "interstate", "roboto mono", "roboto condensed", "roboto slab", "opensans-custom", "open-sans-icons"} {
		if len((Key{Family: name}).Bundled()) != 0 {
			t.Errorf("unexpected alias %s", name)
		}
	}
}

func TestSourceCodeProFixedWidth(t *testing.T) {
	faces := typography.Faces{}
	for _, italic := range []bool{false, true} {
		web := Key{Family: "source code pro", Italic: italic}.Bundled()[0].Font
		for _, weight := range []int{400, 500, 600, 700} {
			s := typography.Style{Web: web, WebWeight: weight, Size: 16}
			_, narrow := faces.Measure(s, "iiii")
			_, wide := faces.Measure(s, "WWWW")
			if narrow <= 0 || narrow != wide {
				t.Errorf("italic %t weight %d widths %v and %v", italic, weight, narrow, wide)
			}
		}
	}
}
