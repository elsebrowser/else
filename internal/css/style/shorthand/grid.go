package shorthand

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/style/grid"
	"github.com/elsebrowser/else/internal/css/syntax"
)

func quoted(t syntax.Token) bool    { return t.Text[0] == '"' || t.Text[0] == '\'' }
func bracketed(t syntax.Token) bool { return t.Text[0] == '[' }

// halves splits the tokens at the only slash.
func halves(t []syntax.Token) (before, after []syntax.Token, ok bool) {
	at := -1
	for i := range t {
		if t[i].Text == "/" {
			if at >= 0 {
				return nil, nil, false
			}
			at = i
		}
	}
	if at < 0 {
		return t, nil, false
	}
	return t[:at], t[at+1:], true
}

// tracks reads the value of a property that takes a list of tracks.
func (s *Property) tracks(name string, t []syntax.Token) (string, bool) {
	text, ok, _ := s.read.Standard(name, grammar.TokenText(t))
	return text, ok && len(t) > 0
}

// splitTemplate reads the rows and columns of a grid. The rows can be drawn
// with strings that name areas, each with its height after it.
func splitTemplate(s *Property, t []syntax.Token) ([]string, bool) {
	if len(t) == 1 && t[0].Folded == "none" {
		return s.first(s.Sets[:3]), true
	}
	before, after, two := halves(t)
	drawn := false
	for _, t := range before {
		drawn = drawn || quoted(t)
	}
	columns, ok := "none", true
	if two {
		columns, ok = s.tracks("grid-template-columns", after)
	}
	if !drawn {
		rows, valid := s.tracks("grid-template-rows", before)
		return []string{rows, columns, "none"}, two && ok && valid
	}
	var rows, areas, names []string
	sized := true // the last string has its height
	end := func() {
		if !sized {
			rows = append(rows, "auto")
		}
		if len(names) > 0 {
			rows = append(rows, "["+strings.Join(names, " ")+"]")
		}
		sized, names = true, nil
	}
	for _, t := range before {
		switch {
		case bracketed(t):
			names = append(names, strings.Fields(t.Text[1:len(t.Text)-1])...)
		case quoted(t):
			end()
			areas = append(areas, t.Text)
			sized = false
		case sized || len(names) > 0:
			return nil, false // a height that follows no string
		default:
			rows = append(rows, t.Text)
			sized = true
		}
	}
	end()
	area := grid.TidyAreas(strings.Join(areas, " "))
	height, valid, _ := s.read.Standard("grid-template-rows", strings.Join(rows, " "))
	return []string{height, columns, area}, ok && valid && area != "" && !strings.Contains(columns, "repeat(") && (!two || columns != "none")
}

func joinTemplate(_ *Property, v []string, _ bool) string {
	rows, columns, areas := v[0], v[1], v[2]
	if areas == "none" {
		if rows == "none" && columns == "none" {
			return "none"
		}
		return rows + " / " + columns
	}
	strs, ok := syntax.Tokens(areas)
	heights, valid := syntax.Tokens(rows)
	if !ok || !valid {
		return ""
	}
	var out []string
	for _, t := range heights {
		if bracketed(t) {
			out = append(out, t.Text)
			continue
		}
		if len(strs) == 0 {
			return ""
		}
		out = append(out, strs[0].Text)
		strs = strs[1:]
		if t.Folded != "auto" {
			out = append(out, t.Text)
		}
	}
	if len(strs) > 0 {
		return ""
	}
	if columns != "none" {
		out = append(out, "/", columns)
	}
	return strings.Join(out, " ")
}

// splitGrid reads a template, or one axis of it with auto-flow in place of the
// other, which says how the tracks that items add are sized.
func splitGrid(s *Property, t []syntax.Token) ([]string, bool) {
	// flow takes auto-flow and dense from the start of an axis.
	flow := func(t []syntax.Token) (rest []syntax.Token, dense, ok bool) {
		for len(t) > 0 {
			switch {
			case t[0].Folded == "auto-flow" && !ok:
				ok = true
			case t[0].Folded == "dense" && !dense:
				dense = true
			default:
				return t, dense, ok
			}
			t = t[1:]
		}
		return t, dense, ok
	}
	before, after, two := halves(t)
	down, denseDown, flowsDown := flow(before)
	across, denseAcross, flowsAcross := flow(after)
	if !flowsDown && !flowsAcross {
		v, ok := splitTemplate(s, t)
		return append(v, "auto", "auto", "row"), ok
	}
	if !two || flowsDown && flowsAcross {
		return nil, false
	}
	size := func(name string, t []syntax.Token) (string, bool) {
		if len(t) == 0 {
			return "auto", true
		}
		return s.tracks(name, t)
	}
	if flowsDown {
		added, ok := size("grid-auto-rows", down)
		columns, valid := s.tracks("grid-template-columns", after)
		way := "row"
		if denseDown {
			way = "dense"
		}
		return []string{"none", columns, "none", added, "auto", way}, ok && valid
	}
	added, ok := size("grid-auto-columns", across)
	rows, valid := s.tracks("grid-template-rows", before)
	way := "column"
	if denseAcross {
		way = "column dense"
	}
	return []string{rows, "none", "none", "auto", added, way}, ok && valid
}

func joinGrid(_ *Property, v []string, _ bool) string {
	rows, columns, areas, down, across, way := v[0], v[1], v[2], v[3], v[4], v[5]
	if down == "auto" && across == "auto" && way == "row" {
		return joinTemplate(nil, v[:3], false)
	}
	flow := "auto-flow"
	if strings.Contains(way, "dense") {
		flow += " dense"
	}
	size := func(v string) string {
		if v == "auto" {
			return flow
		}
		return flow + " " + v
	}
	switch column := strings.HasPrefix(way, "column"); {
	case areas != "none":
	case column && columns == "none" && down == "auto":
		return rows + " / " + size(across)
	case !column && rows == "none" && across == "auto":
		return size(down) + " / " + columns
	}
	return ""
}

// splitLanes reads the areas, tracks and direction of a grid-lanes container,
// each in one piece but in any order.
func splitLanes(s *Property, t []syntax.Token) ([]string, bool) {
	const area, track, way = 0, 1, 2
	var parts [3][]syntax.Token
	last := -1
	for _, t := range t {
		kind := track
		switch t.Folded {
		case "normal", "row", "column", "fill-reverse", "track-reverse":
			kind = way
		default:
			if quoted(t) {
				kind = area
			}
		}
		if kind != last && len(parts[kind]) > 0 {
			return nil, false
		}
		parts[kind], last = append(parts[kind], t), kind
	}
	direction, template, areas, ok := "column", "none", "none", len(t) > 0
	if len(parts[way]) > 0 {
		direction, ok = s.tracks("grid-lanes-direction", parts[way])
	}
	if ok && len(parts[track]) > 0 {
		template, ok = s.tracks("grid-template-columns", parts[track])
	}
	rows := strings.HasPrefix(direction, "row")
	if n := len(parts[area]); ok && n > 0 {
		areas = parts[area][0].Text
		if rows {
			// Each name is an area of its own row.
			areas = `"` + strings.Join(strings.Fields(areas[1:len(areas)-1]), `" "`) + `"`
		}
		_, _, valid := grid.ParseAreas(areas)
		ok = n == 1 && valid
	}
	if rows {
		return []string{template, "none", areas, direction}, ok
	}
	return []string{"none", template, areas, direction}, ok
}

func joinLanes(_ *Property, v []string, _ bool) string {
	rows, columns, areas, direction := v[0], v[1], v[2], v[3]
	template := columns
	upright := strings.HasPrefix(direction, "row")
	if upright {
		template = rows
	}
	var out []string
	if areas != "none" {
		t, ok := syntax.Tokens(areas)
		if !ok || !upright && len(t) != 1 {
			return ""
		}
		var names []string
		for _, t := range t {
			inside := strings.Fields(t.Text[1 : len(t.Text)-1])
			if upright && len(inside) != 1 {
				return ""
			}
			names = append(names, inside...)
		}
		out = append(out, `"`+strings.Join(names, " ")+`"`)
	}
	if template != "none" {
		out = append(out, template)
	}
	return strings.Join(append(out, direction), " ")
}
