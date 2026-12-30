package typography

import (
	ot "github.com/elsebrowser/else/internal/render/typography/opentype"
)

// OpenType BASE coordinates relative to the font origin, in ems.
// Keep the default script for each axis; use Latin when DFLT is absent.
// https://learn.microsoft.com/en-us/typography/opentype/spec/base
type baselineSet [2]map[string]float64

func readBaselines(table ot.Table, em int) *baselineSet {
	if table.U16(0) != 1 || em <= 0 {
		return nil
	}
	var result baselineSet
	for i := range result {
		axis := table.At(table.U16(4 + 2*i))
		tags, scripts := axis.At(axis.U16(0)), axis.At(axis.U16(2))
		var script ot.Table
		for j := 0; j < scripts.U16(0); j++ {
			pos := 2 + 6*j
			if pos+6 > len(scripts) {
				break
			}
			tag := string(scripts[pos : pos+4])
			if tag == "DFLT" || tag == "latn" {
				script = scripts.At(scripts.U16(pos + 4))
				if tag == "DFLT" {
					break
				}
			}
		}
		values := script.At(script.U16(0))
		coords := map[string]float64{}
		for j := 0; j < min(tags.U16(0), values.U16(2)); j++ {
			pos := 2 + 4*j
			if pos+4 > len(tags) {
				break
			}
			tag := string(tags[pos : pos+4])
			switch tag {
			case "romn", "ideo", "idtp", "icfb", "icft", "hang", "math":
				c := values.At(values.U16(4 + 2*j))
				if len(c) >= 4 && c.U16(0) >= 1 && c.U16(0) <= 3 {
					coords[tag] = float64(int16(c.U16(2))) / float64(em)
				}
			}
		}
		result[i] = coords
	}
	return &result
}

// Baseline returns a signed distance above the alphabetic baseline.
func (s Style) Baseline(tag string, vertical bool) (float64, bool) {
	v, ok := s.BaselinePosition(tag, vertical)
	zero, _ := s.BaselinePosition("romn", vertical)
	return v - zero, ok
}

// BaselinePosition measures a BASE coordinate from the glyph origin.
func (s Style) BaselinePosition(tag string, vertical bool) (float64, bool) {
	if s.Web == nil || s.Web.baselines == nil {
		return 0, false
	}
	axis := 0
	if vertical {
		axis = 1
	}
	v, ok := s.Web.baselines[axis][tag]
	return v * s.Size, ok
}
