// Package grid parses CSS track lists, named areas and line references.
// The layout engine sizes the tracks once the available space is known.
package grid

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

type Track struct {
	Before, After                                                      string
	Lead, Trail                                                        string // names of the lines before and after it that an automatic repetition doesn't repeat
	AutoFill, AutoFit                                                  bool
	Min, Fixed, Fit                                                    cssvalue.Length
	Fraction                                                           float64
	Flex                                                               bool // sized by its fraction, which can be 0
	Auto, MaxContent, MinContent, MinMaxContent, MinIntrinsic, MinAuto bool
}

// ParseTracks reads a track list and returns its computed text for explicit tracks.
func ParseTracks(value string, explicit bool, em, root float64, viewport int) ([]Track, string) {
	// Keep bracketed aliases together during whitespace tokenisation.
	if strings.Contains(value, "[") {
		var b strings.Builder
		for {
			before, rest, ok := strings.Cut(value, "[")
			b.WriteString(before)
			if !ok {
				break
			}
			names, tail, closed := strings.Cut(rest, "]")
			if !closed {
				return nil, ""
			}
			b.WriteString(" [" + strings.Join(strings.Fields(names), ",") + "] ")
			value = tail
		}
		value = b.String()
	}
	// A closing parenthesis ends a track even without whitespace.
	value = strings.ReplaceAll(value, ")", ") ")
	var pending string
	var tracks []Track
	autoRepeat := false
	var add func(string, bool) bool
	add = func(v string, repeated bool) bool {
		if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
			names := strings.ReplaceAll(v[1:len(v)-1], ",", " ")
			pending = strings.TrimSpace(pending + " " + names)
			return true
		}
		if len(tracks) >= MaxTracks {
			return false
		}
		if strings.HasPrefix(v, "repeat(") && strings.HasSuffix(v, ")") && !repeated && explicit {
			count, body, ok := strings.Cut(v[7:len(v)-1], ",")
			count = strings.TrimSpace(count)
			if count == "auto-fill" || count == "auto-fit" {
				if autoRepeat || !ok {
					return false
				}
				autoRepeat = true
				fields := syntax.SplitValues(body, false)
				if len(fields) == 0 {
					return false
				}
				// Names before the repetition are of one line only.
				first, lead := len(tracks), pending
				if pending = ""; first > 0 {
					tracks[first-1].After = strings.TrimSpace(tracks[first-1].After + " " + lead)
				}
				defer func() {
					if first == 0 && len(tracks) > 0 {
						tracks[0].Lead = lead
					}
				}()
				for _, field := range fields {
					if !add(field, true) {
						return false
					}
					if strings.HasPrefix(field, "[") {
						continue
					}
					t := &tracks[len(tracks)-1]
					t.AutoFill, t.AutoFit = count == "auto-fill", count == "auto-fit"
				}
				if len(tracks) == first {
					return false
				}
				// Names after the last track are repeated with it.
				if t := &tracks[len(tracks)-1]; t.AutoFill || t.AutoFit {
					t.After, pending = pending, ""
				}
				return true
			}
			n, err := cssvalue.WholeNumber(count)
			if !ok || err != nil || n < 1 || n > MaxTracks {
				return false
			}
			fields := syntax.SplitValues(body, false)
			if len(fields) == 0 {
				return false
			}
			for range n {
				for _, field := range fields {
					if !add(field, true) {
						return false
					}
				}
			}
			return true
		}
		t := Track{Before: pending}
		pending = ""
		if strings.HasPrefix(v, "minmax(") && strings.HasSuffix(v, ")") {
			args := syntax.SplitValues(v[7:len(v)-1], true)
			if len(args) != 2 {
				return false
			}
			low, ok := cssvalue.ParseLength(args[0], em, root, viewport)
			t.MinMaxContent = args[0] == "max-content"
			t.MinIntrinsic = args[0] == "min-content"
			t.MinAuto = args[0] == "auto"
			if !ok && !t.MinIntrinsic && !t.MinMaxContent && !t.MinAuto {
				return false
			}
			t.Min = low
			v = args[1]
		}
		switch {
		case strings.HasPrefix(v, "fit-content(") && strings.HasSuffix(v, ")"):
			limit, ok := cssvalue.ParseLength(v[12:len(v)-1], em, root, viewport)
			if !ok {
				return false
			}
			t.Fit = limit
		case v == "min-content":
			t.MinContent = true
		case v == "max-content":
			t.MaxContent = true
		case v == "auto":
			t.Auto = true
		case strings.HasSuffix(v, "fr"):
			f, ok := cssvalue.Factor(strings.TrimSuffix(v, "fr"))
			if !ok {
				return false
			}
			t.Fraction, t.Flex = f, true
		default:
			d, ok := cssvalue.ParseLength(v, em, root, viewport)
			if !ok {
				return false
			}
			t.Fixed = d
		}
		tracks = append(tracks, t)
		return true
	}
	for _, v := range syntax.SplitValues(value, false) {
		if !add(v, false) {
			return nil, ""
		}
	}
	// Tracks sized by their content can't be beside a repetition that fills the
	// container.
	if autoRepeat && slices.ContainsFunc(tracks, func(t Track) bool {
		return !t.AutoFill && !t.AutoFit && !t.Min.Set && !t.Fixed.Set
	}) {
		return nil, ""
	}
	if n := len(tracks); n > 0 {
		if t := &tracks[n-1]; t.AutoFill || t.AutoFit {
			t.Trail = pending
		} else {
			t.After = strings.TrimSpace(t.After + " " + pending)
		}
		if explicit {
			return tracks, trackText(value, em, root, viewport)
		}
	}
	return tracks, ""
}

// TidyTracks writes nothing for a subgrid whose line names are not valid.
func TidyTracks(v string) string {
	if names, ok := strings.CutPrefix(v, "subgrid"); ok {
		if _, valid := ParseSubgrid(names); !valid || names != "" && names[0] != ' ' {
			return ""
		}
	}
	return v
}

// trackText writes a track list as scripts read it where no grid was laid
// out, with its lengths worked out and its names and repeats as written.
func trackText(value string, em, root float64, viewport int) string {
	one := func(v string) string {
		v = strings.TrimSpace(v)
		if d, ok := cssvalue.ParseLength(v, em, root, viewport); ok {
			return d.CSS()
		}
		return v
	}
	var out []string
	for _, v := range syntax.SplitValues(value, false) {
		switch {
		case strings.HasPrefix(v, "["):
			v = "[" + strings.ReplaceAll(v[1:len(v)-1], ",", " ") + "]"
		case strings.HasPrefix(v, "repeat("):
			count, body, _ := strings.Cut(v[7:len(v)-1], ",")
			v = "repeat(" + strings.TrimSpace(count) + ", " + trackText(body, em, root, viewport) + ")"
		case strings.HasPrefix(v, "minmax("):
			args := syntax.SplitValues(v[7:len(v)-1], true)
			v = "minmax(" + one(args[0]) + ", " + one(args[1]) + ")"
		case strings.HasPrefix(v, "fit-content("):
			v = "fit-content(" + one(v[12:len(v)-1]) + ")"
		default:
			v = one(v)
		}
		out = append(out, v)
	}
	return strings.Join(out, " ")
}
