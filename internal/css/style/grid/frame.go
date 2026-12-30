package grid

import (
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

// FrameTracks divides the viewport among fixed, percentage and relative
// frame lengths. Round down before giving the last track the remainder.
func FrameTracks(n *html.Node, key string, extent int) string {
	raw, _ := state.Attr(n, key)
	if raw == "" || extent <= 0 {
		return "minmax(0,1fr)"
	}
	type track struct {
		size     float64
		relative bool
	}
	var tracks []track
	var fixed, weights float64
	for part := range strings.SplitSeq(strings.TrimSuffix(raw, ","), ",") {
		part = strings.TrimSpace(part)
		number, rel := strings.CutSuffix(part, "*")
		number, percent := strings.CutSuffix(number, "%")
		v, _ := value.WholeNumber(strings.TrimSpace(number))
		size := float64(max(0, v))
		if rel {
			size = max(1, size)
			weights += size
		} else {
			if percent {
				size = size * float64(extent) / 100
			}
			fixed += size
		}
		tracks = append(tracks, track{size, rel})
	}
	room := max(0, float64(extent)-fixed)
	var out []string
	left := extent
	for i, t := range tracks {
		px := t.size
		if t.relative {
			px = room * px / weights
		} else if fixed > 0 && (fixed > float64(extent) || weights == 0) {
			px = px / fixed * float64(extent)
		}
		width := min(left, int(px))
		if i == len(tracks)-1 {
			width = left
		}
		left -= width
		out = append(out, strconv.Itoa(width)+"px")
	}
	return strings.Join(out, " ")
}
