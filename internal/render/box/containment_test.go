package box_test

import (
	"image"
	"testing"
)

func TestSizeContainment(t *testing.T) {
	const in = `<p id=in style="margin:0;width:50px;height:40px"></p>`
	for style, want := range map[string]image.Point{
		"float:left":              {50, 40},
		"float:left;contain:size": {0, 0},
		"float:left;contain:size;contain-intrinsic-size:30px 20px":        {30, 20},
		"float:left;contain:strict;contain-intrinsic-size:auto 30px":      {30, 30},
		"float:left;contain:inline-size":                                  {0, 40},
		"float:left;container-type:inline-size":                           {0, 40},
		"container-type:size":                                             {100, 0},
		"contain-intrinsic-size:30px":                                     {100, 40},
		"content-visibility:hidden":                                       {100, 0},
		"content-visibility:hidden;contain-intrinsic-block-size:25px":     {100, 25},
		"content-visibility:auto;contain-intrinsic-size:1000px":           {100, 40},
		"display:grid;contain:size;grid-template-rows:12px":               {100, 12},
		"display:inline-grid;contain:size;grid-template:12px / 15px 15px": {30, 12},
		"display:flex;contain:size;min-height:9px":                        {100, 9},
		"display:table;contain:size":                                      {50, 40},
		"display:inline-block;contain:content":                            {50, 40},
	} {
		_, g := lay(t, `<body style="margin:0"><div id=box style="`+style+`">`+in+`</div>`, 100)
		if got := g["box"].Bounds.Size(); got != want {
			t.Errorf("%s: %v, want %v", style, got, want)
		}
	}
}

// Size containment lays out a subgrid with nothing in it, which still has the
// tracks of the grid around it.
func TestContainedSubgrid(t *testing.T) {
	_, at := lay(t, `<style>.g{display:grid;grid-template-rows:20px 100px;width:100px}.s{display:grid;grid-template-rows:subgrid;grid-row:1/3;contain:size}</style>
<div class=g><div class=s id=s><div id=k style="grid-row:2"></div></div></div>`, 200)
	if s, k := at["s"], at["k"]; s.Bounds.Dy() != 120 || k.Bounds.Dy() != 100 {
		t.Errorf("subgrid %v, item %v", s, k)
	}
}
