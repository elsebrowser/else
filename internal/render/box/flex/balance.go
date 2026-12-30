package flex

import "math"

// Lines returns exclusive line ends and the longest line before flexing.
func Lines(sizes []float64, limit, gap unit, balance bool, minimum int) ([]int, unit) {
	var ends []int
	width, longest := 0., 0.
	for i, size := range sizes {
		if balance {
			size = max(0, size)
			sizes[i] = size
		}
		if i > 0 && limit >= 0 && width+size > float64(limit) {
			ends = append(ends, i)
			width = 0
		}
		width += size
		longest = max(longest, width)
		width += float64(gap)
	}
	n := len(sizes)
	ends = append(ends, n)
	lines := min(n, max(minimum, len(ends)))
	if !balance || lines <= 1 {
		return ends, unit(longest)
	}
	ends = balancedEnds(sizes, lines, limit, gap, ends)
	start := 0
	longest = 0
	for _, end := range ends {
		width = float64(gap) * float64(end-start-1)
		for _, size := range sizes[start:end] {
			width += size
		}
		longest = max(longest, width)
		start = end
	}
	return ends, unit(longest)
}

// For a fixed line count the sum of line lengths is constant. Minimizing
// their squared lengths therefore minimizes squared error from the mean.
func balancedEnds(sizes []float64, lines int, limit, gap unit, greedy []int) []int {
	n := len(sizes)
	ends := make([]int, lines)
	equal := true
	for _, v := range sizes {
		if v != sizes[0] {
			equal = false
			break
		}
	}
	if equal || lines == n {
		for i := range ends {
			ends[i] = (i+1)*(n/lines) + min(i+1, n%lines)
		}
		return ends
	}
	// Work backwards so ties can put more items on the earliest line.
	// Each line can start at most n-lines places past its earliest start.
	stride := n - lines + 1
	// Avoid quadratic storage and cubic work on large, irregular lists.
	// Keep the greedy breaks and split the last lines if more are required.
	const budget = 8 << 20
	if stride > budget/lines/stride {
		end := n
		for i := lines - 1; i >= 0; i-- {
			ends[i] = end
			if i < len(greedy) && i > 0 {
				end = min(end-1, greedy[i-1])
			} else {
				end--
			}
		}
		return ends
	}
	next := make([]float64, stride)
	for i := range stride - 1 {
		next[i] = math.Inf(1)
	}
	breaks := make([]int, lines*stride)
	for line := lines - 1; line >= 0; line-- {
		for offset := range stride {
			best := math.Inf(1)
			width := 0.
			for j := offset; j < stride; j++ {
				width += sizes[line+j]
				if limit >= 0 && width > float64(limit) && j > offset {
					break
				}
				if cost := width*width + next[j]; cost <= best {
					best = cost
					breaks[line*stride+offset] = line + j + 1
				}
				width += float64(gap)
			}
			next[offset] = best
		}
	}
	start := 0
	for i := range ends {
		start = breaks[i*stride+start-i]
		ends[i] = start
	}
	return ends
}
