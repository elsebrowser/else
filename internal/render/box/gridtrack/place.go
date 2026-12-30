package gridtrack

import "iter"

// Cell describes the tracks occupied by an item. A negative line is automatic.
type Cell struct{ X, Y, Cols, Rows int }

// Place finds cells for the items that did not name them: first those that
// know both lines, then those that know their row, then the rest in order.
func Place(cells iter.Seq[*Cell], columns int, dense bool) {
	var taken [][][2]int // the columns in use in each row, from one to before another
	fits := func(c *Cell) bool {
		for y := c.Y; y < min(c.Y+c.Rows, len(taken)); y++ {
			for _, t := range taken[y] {
				if c.X < t[1] && c.X+c.Cols > t[0] {
					return false
				}
			}
		}
		return true
	}
	take := func(c *Cell) {
		for len(taken) < c.Y+c.Rows {
			taken = append(taken, nil)
		}
		for y := range c.Rows {
			taken[c.Y+y] = append(taken[c.Y+y], [2]int{c.X, c.X + c.Cols})
		}
	}
	var rowed, free []*Cell
	for c := range cells {
		switch {
		case c.Y < 0:
			free = append(free, c)
		case c.X < 0:
			rowed = append(rowed, c)
		default:
			take(c)
		}
	}
	// One with a row goes after those that this step started in the row.
	past := map[int]int{}
	for _, c := range rowed {
		if c.X = past[c.Y]; dense {
			c.X = 0
		}
		for !fits(c) {
			c.X++
		}
		take(c)
		past[c.Y] = c.X + c.Cols
		columns = max(columns, c.X+c.Cols)
	}
	x, y := 0, 0
	for _, c := range free {
		if dense {
			x, y = 0, 0
		}
		if c.X >= 0 {
			if c.X < x {
				y++
			}
			for c.Y = y; !fits(c); c.Y++ {
			}
		} else {
			for c.X, c.Y = x, y; c.X+c.Cols > columns || !fits(c); {
				if c.X++; c.X+c.Cols > columns {
					c.X, c.Y = 0, c.Y+1
				}
			}
		}
		take(c)
		x, y = c.X+c.Cols, c.Y
	}
}
