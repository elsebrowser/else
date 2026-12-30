package svg

import (
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/svg/pathdata"
)

func numbers(s string, limit int) ([]float64, bool) {
	return value.PathNumbers(s, limit, false)
}

func (p pen) path(z pathdata.Sink, d string, budget *int) bool {
	_, stroke := z.(*strokePath)
	pen := pathdata.Pen{Point: p.point, Scale: p.magnitude()}
	return pen.Draw(z, d, budget, stroke)
}
