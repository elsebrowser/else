package font

import (
	"encoding/binary"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
)

var systemFaces struct {
	sync.Mutex
	loaded map[Key][]FaceRange // by the name of a file below
}

// Preferred returns faces eligible to replace a web font. Only use an
// installed family by an explicit name, never a generic fallback.
func (key Key) Preferred() []FaceRange {
	if faces := key.Bundled(); len(faces) != 0 {
		return faces
	}
	switch key.Family {
	case "sans-serif", "serif", "monospace":
		return nil
	}
	return key.installed()
}

// SystemFace returns bundled or installed faces for a family. Only known names
// have any, so a file is never opened by a name that a page made up.
func (key Key) SystemFace() []FaceRange {
	if f := typography.SystemFont(key.Family, key.Italic); f != nil {
		return []FaceRange{{Min: 1, Max: 1000, Font: f}}
	}
	if faces := key.Bundled(); len(faces) != 0 {
		return faces
	}
	regular, bold := typography.LocalFamily(key.Family)
	if regular != nil && bold != nil {
		return key.pair(regular, bold)
	}
	return key.installed()
}

func (key Key) installed() []FaceRange {
	key, _ = key.alias()
	name, load := "", systemCollection
	switch key.Family {
	case "helvetica", "sans-serif":
		name = "Helvetica"
	case "helvetica neue":
		name = "Helvetica Neue"
	case "times", "serif":
		name = "Times"
	case "menlo", "monospace":
		name = "Menlo"
	case "courier":
		name = "Courier"
	case "verdana":
		name, load = "Verdana", systemFiles
	case "arial":
		name, load = "Arial", systemFiles
	case "times new roman":
		name, load = "Times New Roman", systemFiles
	case "courier new":
		name, load = "Courier New", systemFiles
	case "georgia":
		name, load = "Georgia", systemFiles
	case "trebuchet ms":
		name, load = "Trebuchet MS", systemFiles
	default:
		return nil
	}
	// A generic and its explicit family can name the same file.
	file := Key{name, key.Italic}
	systemFaces.Lock()
	faces, ok := systemFaces.loaded[file]
	if !ok {
		if systemFaces.loaded == nil {
			systemFaces.loaded = map[Key][]FaceRange{}
		}
		faces = slices.Clip(load(name, key.Italic)) // the caller may add to them
		if key.Italic {
			for i := range faces {
				faces[i].Style = ItalicFace
			}
		}
		systemFaces.loaded[file] = faces
	}
	systemFaces.Unlock()

	// Cache only the installed faces above. Missing explicit names like
	// Helvetica must still let the page try the next family in its list.
	if len(faces) == 0 {
		switch key.Family {
		case "sans-serif":
			return key.complete(inter, interItalic)
		case "serif":
			return Key{Family: "tinos", Italic: key.Italic}.bundled()
		}
	}
	return faces
}

// systemFiles loads a family that has a file for each of its styles.
func systemFiles(family string, italic bool) (faces []FaceRange) {
	for _, weight := range []int{400, 700} {
		name := "/System/Library/Fonts/Supplemental/" + family
		if weight == 700 {
			name += " Bold"
		}
		if italic {
			name += " Italic"
		}
		data := typography.SystemFile(name + ".ttf")
		if len(data) == 0 {
			continue
		}
		if f, err := opentype.Parse(data); err == nil {
			face := typography.NewStaticFont(f, data, 0)
			face.System = true
			faces = append(faces, FaceRange{Min: weight, Max: weight, Font: face})
		}
	}
	return faces
}

// systemCollection loads a family that has one file for all its styles.
func systemCollection(name string, italic bool) (faces []FaceRange) {
	path := "/System/Library/Fonts/" + strings.ReplaceAll(name, " ", "") + ".ttc"
	var data []byte
	if name == "Helvetica Neue" {
		data, _ = os.ReadFile(path) // a copy, to change
		normalizeSystemCMaps(data)
	} else {
		data = typography.SystemFile(path)
	}
	if len(data) == 0 {
		return nil
	}
	collection, err := opentype.ParseCollection(data)
	if err != nil {
		return nil
	}
	for i := 0; i < collection.NumFonts(); i++ {
		f, err := collection.Font(i)
		if err != nil {
			continue
		}
		family, _ := f.Name(nil, sfnt.NameIDFamily)
		sub, _ := f.Name(nil, sfnt.NameIDSubfamily)
		if family != name || (strings.Contains(sub, "Italic") || strings.Contains(sub, "Oblique")) != italic {
			continue
		}
		weight := 400
		if name == "Helvetica Neue" {
			switch strings.TrimSuffix(sub, " Italic") {
			case "Regular", "Italic", "Bold", "Light":
			case "Medium":
				weight = 500
			default:
				continue
			}
		}
		if strings.Contains(sub, "Light") {
			weight = 300
		}
		if strings.Contains(sub, "Bold") {
			weight = 700
		}
		face := typography.NewStaticFont(f, data, i)
		face.System, face.Tall = true, name == "Helvetica" || name == "Times" || name == "Courier"
		faces = append(faces, FaceRange{Min: weight, Max: weight, Font: face})
	}
	return faces
}

// Some macOS Helvetica Neue faces label their format-4 Unicode cmap with
// the legacy encoding ID 1. x/image accepts ID 3 for this BMP mapping.
// Only relabel a single format-4 record in the private system file buffer.
func normalizeSystemCMaps(data []byte) {
	be := binary.BigEndian
	if len(data) < 12 || string(data[:4]) != "ttcf" {
		return
	}
	count := int(be.Uint32(data[8:]))
	if count < 1 || count > 64 || count > (len(data)-12)/4 {
		return
	}
	for i := range count {
		base := int(be.Uint32(data[12+4*i:]))
		if base < 0 || base > len(data)-12 {
			return
		}
		n := int(be.Uint16(data[base+4:]))
		if n > 256 || n > (len(data)-base-12)/16 {
			return
		}
		for j := range n {
			record := data[base+12+16*j:]
			if string(record[:4]) != "cmap" {
				continue
			}
			offset := int(be.Uint32(record[8:]))
			size := int(be.Uint32(record[12:]))
			if offset < 0 || size < 14 || offset > len(data)-size {
				return
			}
			cmap := data[offset : offset+size]
			if be.Uint32(cmap) != 1 || be.Uint32(cmap[4:]) != 1 {
				continue
			}
			pos := int(be.Uint32(cmap[8:]))
			if pos >= 12 && pos <= size-2 && be.Uint16(cmap[pos:]) == 4 {
				be.PutUint16(cmap[6:], 3)
			}
		}
	}
}
