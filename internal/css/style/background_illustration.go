package style

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"

	"golang.org/x/net/html"
)

// Illustration describes a single fixed, full-page body::before layer.
type Illustration struct {
	Sheet                *html.Node
	Src                  string
	Width, Right, Bottom Length
	Alpha                uint8
}

func illustration(rules []cascade.Rule, root float64, width int) *Illustration {
	props := map[string]string{}
	var sheet *html.Node
	for _, important := range []bool{false, true} {
		for _, r := range rules {
			for _, d := range r.Declarations {
				if d.Important == important {
					props[d.Name] = d.Value
					if d.Name == "background" {
						sheet = r.Sheet
					}
				}
			}
		}
	}
	if props["position"] != "fixed" || props["inset"] != "0" || (props["content"] != `""` && props["content"] != "''") {
		return nil
	}
	z, err := value.WholeNumber(props["z-index"])
	if err != nil || z >= 0 {
		return nil
	}
	b := &Illustration{Sheet: sheet, Alpha: 255}
	if v, ok := props["opacity"]; ok {
		f, err := value.Number(v)
		if err != nil || !(f > 0) {
			return nil
		}
		b.Alpha = uint8(min(f, 1)*255 + 0.5)
	}
	value := props["background"]
	end := strings.IndexByte(value, ')')
	if end < 0 {
		return nil
	}
	tail, size, _ := strings.Cut(value[end+1:], "/")
	pos := value[:end+1] + tail
	fields := syntax.SplitValues(pos, false)
	if len(fields) < 2 || !strings.HasPrefix(fields[0], "url(") || !strings.HasSuffix(fields[0], ")") || fields[1] != "no-repeat" {
		return nil
	}
	b.Src = strings.Trim(strings.TrimSpace(fields[0][4:len(fields[0])-1]), "'\"")
	if b.Src == "" {
		return nil
	}
	parse := func(v string) (Length, bool) { return length(v, root, root, width) }
	var ok bool
	if size != "" {
		b.Width, ok = parse(strings.TrimSpace(size))
		if !ok {
			return nil
		}
	}
	for i := 2; i < len(fields); i++ {
		edge := fields[i]
		v := "0"
		if i+1 < len(fields) && fields[i+1] != "bottom" && fields[i+1] != "right" {
			i++
			v = fields[i]
		}
		switch edge {
		case "right":
			b.Right, ok = parse(v)
		case "bottom":
			if strings.HasSuffix(v, "vh") {
				v = strings.TrimSuffix(v, "vh") + "%"
			}
			b.Bottom, ok = parse(v)
		default:
			return nil
		}
		if !ok {
			return nil
		}
	}
	return b
}
