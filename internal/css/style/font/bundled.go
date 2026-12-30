package font

import (
	"bytes"
	"compress/gzip"
	"embed"
	"io"
	"strings"
	"sync"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/render/typography"
	"github.com/elsebrowser/else/internal/render/typography/webfont"
)

// Decode named faces and generic fallbacks once per process.
//
//go:embed bundled/*
var bundledFiles embed.FS

var (
	sourceCodePro          = bundledFace("source-code-pro.woff2")
	sourceCodeProItalic    = bundledFace("source-code-pro-italic.woff2")
	sourceSans3            = bundledFace("source-sans-3.woff2")
	sourceSans3Italic      = bundledFace("source-sans-3-italic.woff2")
	oswald                 = bundledFace("oswald.woff2")
	bebasNeue              = bundledFace("bebas-neue.woff2")
	abrilFatface           = bundledFace("abril-fatface.ttf.gz")
	roboto                 = bundledFace("roboto.woff2")
	robotoItalic           = bundledFace("roboto-italic.woff2")
	lora                   = bundledFace("lora.woff2")
	loraItalic             = bundledFace("lora-italic.woff2")
	libreBaskerville       = bundledFace("libre-baskerville.woff2")
	libreBaskervilleItalic = bundledFace("libre-baskerville-italic.woff2")
	openSans               = bundledFace("open-sans.woff2")
	openSansItalic         = bundledFace("open-sans-italic.woff2")
	raleway                = bundledFace("raleway.ttf.gz")
	inter                  = bundledFace("inter.woff2")
	interItalic            = bundledFace("inter-italic.woff2")
	tinos                  = bundledFace("tinos-latin-400-normal.woff2")
	tinosBold              = bundledFace("tinos-latin-700-normal.woff2")
	atkinson               = bundledFace("atkinson-hyperlegible-latin-400-normal.woff2")
	atkinsonBold           = bundledFace("atkinson-hyperlegible-latin-700-normal.woff2")
)

func bundledFace(name string) func() *typography.WebFont {
	return sync.OnceValue(func() *typography.WebFont {
		data, err := bundledFiles.ReadFile("bundled/" + name)
		if err != nil {
			return nil
		}
		media := "font/woff2"
		if strings.HasSuffix(name, ".ttf.gz") {
			// Preserve the complete upstream font, including its reserved name.
			r, err := gzip.NewReader(bytes.NewReader(data))
			if err != nil {
				return nil
			}
			defer r.Close()
			data, err = io.ReadAll(r)
			if err != nil {
				return nil
			}
			media = "font/ttf"
		}
		remaining := webfont.MaxDecodedBytes
		return webfont.Parse(&content.Document{Body: data, MediaType: media}, &remaining)
	})
}

func (key Key) variable(face *typography.WebFont) []FaceRange {
	if face != nil {
		if low, high, ok := face.AxisRange("wght"); ok {
			return []FaceRange{{Min: int(low), Max: int(high), Font: face, Upright: key.Italic, local: true}}
		}
	}
	return nil
}

// Bundled returns only faces shipped with Else, never installed system fonts.
func (key Key) Bundled() []FaceRange {
	key, weight := key.alias()
	faces := key.bundled()
	if weight != 0 {
		for _, f := range faces {
			if f.Min <= weight && weight <= f.Max {
				f.Min, f.Max = weight, weight
				return []FaceRange{f}
			}
		}
		return nil
	}
	return faces
}

// Resolve only known names at lookup time. CSS rules, unicode ranges and
// fallback order remain keyed by the spelling the page used.
func (key Key) alias() (Key, int) {
	switch key.Family {
	case "helveticaneue":
		key.Family = "helvetica neue"
	case "sourcecodepro", "source-code-pro", "source code pro variable", "sourcecodevf":
		key.Family = "source code pro"
	case "librebaskerville", "libre-baskerville", "libre baskerville variable":
		key.Family = "libre baskerville"
	case "bebasneue", "bebas-neue":
		key.Family = "bebas neue"
	case "abrilfatface", "abril-fatface":
		key.Family = "abril fatface"
	case "oswald variable", "oswaldvariable":
		key.Family = "oswald"
	case "roboto variable", "robotovariable", "roboto web":
		key.Family = "roboto"
	case "lora variable", "loravariable":
		key.Family = "lora"
	case "inter var", "inter variable", "intervariable", "inter web":
		key.Family = "inter"
	case "opensans", "open-sans", "open sans web", "open sans variable", "opensansvariable":
		key.Family = "open sans"
	case "atkinsonhyperlegible", "atkinson-hyperlegible":
		key.Family = "atkinson hyperlegible"
	case "plexmono", "ibmplexmono":
		key.Family = "ibm plex mono"
	case "source sans pro", "source sans pro web", "sourcesanspro", "source-sans-pro", "source sans variable",
		"sourcesans3", "source-sans-3", "source sans 3 variable", "sourcesans3vf":
		key.Family = "source sans 3"
	default:
		// PostScript names and families that name a single style.
		for prefix, family := range facePrefixes {
			suffix, ok := strings.CutPrefix(key.Family, prefix)
			if !ok {
				continue
			}
			suffix = strings.TrimPrefix(suffix, "-")
			style, italic := strings.CutSuffix(suffix, "italic")
			weight, known := faceWeights[style]
			if italic && style == "" {
				weight, known = 400, true
			}
			if !known {
				continue
			}
			key.Family, key.Italic = family, key.Italic || italic
			return key, weight
		}
	}
	return key, 0
}

var facePrefixes = map[string]string{
	"bebasneue": "bebas neue", "abrilfatface": "abril fatface", "oswald": "oswald",
	"roboto": "roboto", "lora": "lora", "librebaskerville": "libre baskerville",
	"opensans": "open sans", "inter": "inter",
	"sourcecodepro": "source code pro",
	"sourcesanspro": "source sans 3", "sourcesans3": "source sans 3",
	"raleway": "raleway", "tinos": "tinos", "atkinsonhyperlegible": "atkinson hyperlegible",
}
var faceWeights = map[string]int{"thin": 100, "extralight": 200, "black": 900, "light": 300, "regular": 400, "medium": 500, "semibold": 600, "bold": 700, "extrabold": 800}

// Decode just the requested style. Families without a true italic use
// the upright outlines and leave synthesis to the usual CSS rules.
func (key Key) complete(regular, italic func() *typography.WebFont) []FaceRange {
	useItalic := key.Italic && italic != nil
	if useItalic {
		regular = italic
	}
	web := regular()
	if web == nil {
		return nil
	}
	faces := key.variable(web)
	if len(faces) == 0 {
		faces = []FaceRange{{Min: 400, Max: 400, Font: web, Upright: key.Italic, local: true}}
	}
	for i := range faces {
		faces[i].Complete = true
		if useItalic {
			faces[i].Style, faces[i].Upright = ItalicFace, false
		}
	}
	return faces
}

func (key Key) bundled() []FaceRange {
	switch key.Family {
	case "source code pro":
		return key.complete(sourceCodePro, sourceCodeProItalic)
	case "source sans 3":
		return key.complete(sourceSans3, sourceSans3Italic)
	case "oswald":
		return key.complete(oswald, nil)
	case "bebas neue":
		return key.complete(bebasNeue, nil)
	case "abril fatface":
		return key.complete(abrilFatface, nil)
	case "roboto":
		return key.complete(roboto, robotoItalic)
	case "open sans":
		return key.complete(openSans, openSansItalic)
	case "lora":
		return key.complete(lora, loraItalic)
	case "libre baskerville":
		return key.complete(libreBaskerville, libreBaskervilleItalic)
	case "raleway":
		return key.complete(raleway, nil)
	case "inter":
		return key.complete(inter, interItalic)
	case "tinos":
		if a, b := tinos(), tinosBold(); a != nil && b != nil {
			return key.pair(a, b)
		}
	case "atkinson hyperlegible":
		if a, b := atkinson(), atkinsonBold(); a != nil && b != nil {
			return key.pair(a, b)
		}
	}
	return nil
}

func (key Key) pair(regular, bold *typography.WebFont) []FaceRange {
	return []FaceRange{{Min: 400, Max: 400, Upright: key.Italic, Font: regular, local: true}, {Min: 700, Max: 700, Upright: key.Italic, Font: bold, local: true}}
}
