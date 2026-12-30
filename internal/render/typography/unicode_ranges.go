package typography

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// UnicodeRanges represents a CSS unicode-range descriptor. An absent or
// invalid descriptor leaves the face unrestricted.
type UnicodeRanges [][2]rune

func ParseUnicodeRanges(value string) UnicodeRanges {
	var ranges UnicodeRanges
	for part := range strings.SplitSeq(strings.ToLower(value), ",") {
		digits, ok := strings.CutPrefix(strings.TrimSpace(part), "u+")
		if !ok {
			return nil
		}
		low, high, pair := strings.Cut(digits, "-")
		if !pair {
			if i := strings.IndexByte(low, '?'); i >= 0 && strings.Trim(low[i:], "?") != "" {
				return nil
			}
			high = strings.ReplaceAll(low, "?", "f")
			low = strings.ReplaceAll(low, "?", "0")
		}
		if len(low) > 6 || len(high) > 6 {
			return nil
		}
		a, e1 := strconv.ParseUint(low, 16, 32)
		b, e2 := strconv.ParseUint(high, 16, 32)
		if e1 != nil || e2 != nil || a > unicode.MaxRune || b > unicode.MaxRune || a > b {
			return nil
		}
		ranges = append(ranges, [2]rune{rune(a), rune(b)})
	}
	// Normalize once so repeated style binding needs only a binary search.
	slices.SortFunc(ranges, func(a, b [2]rune) int { return int(a[0] - b[0]) })
	merged := ranges[:0]
	for _, span := range ranges {
		if n := len(merged); n > 0 && span[0] <= merged[n-1][1]+1 {
			merged[n-1][1] = max(merged[n-1][1], span[1])
		} else {
			merged = append(merged, span)
		}
	}
	return merged
}

func (ranges UnicodeRanges) Contains(r rune) bool {
	i := sort.Search(len(ranges), func(i int) bool { return ranges[i][1] >= r })
	return i < len(ranges) && ranges[i][0] <= r
}

// covers is whether the rule of a font has it draw a character. The private
// ones for ligatures and joined letters stand for letters that it has.
func (w *WebFont) covers(r rune) bool {
	return w == nil || len(w.covered) == 0 || r >= firstForm || w.covered.Contains(r)
}
