package box_test

import "testing"

// Where an inline-level box sits on its line, by where a marker with no
// height on the same baseline goes. The wanted places are from Chrome, except
// for empty inlines, whose lines CSS 2 section 9.4.2 says to ignore.
func TestSeatOnTheLine(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want int
	}{
		"icon in a clipped button": {`<button style="width:50px;height:50px;padding:5px;border:0;overflow:hidden"><svg style="display:block" width=9 height=9></svg></button>`, 45},
		"icon in a button":         {`<button style="width:50px;height:50px;padding:5px;border:0"><svg style="display:block" width=9 height=9></svg></button>`, 45},
		"empty button":             {`<button style="width:50px;height:50px;padding:5px;border:0"></button>`, 45},
		"empty flex":               {`<span style="display:inline-flex;height:50px;width:50px;overflow:hidden"></span>`, 50},
		"clipped flex, no text":    {`<span style="display:inline-flex;height:50px;overflow:hidden;align-items:center"><i style="width:20px;height:20px"></i></span>`, 35},
		"icon before text in flex": {`<button style="display:inline-flex;align-items:center;height:50px;padding:5px;border:0;font:inherit"><i style="width:20px;height:20px"></i><span>text</span></button>`, 35},
		"button made flex":         {`<button style="display:inline-flex;height:50px;padding:5px;border:0"><i style="width:20px;height:20px"></i></button>`, 25},
		"reversed flex":            {`<span style="display:inline-flex;flex-direction:row-reverse;height:50px"><i style="height:9px;width:9px"></i><i style="height:24px;width:9px"></i></span>`, 24},
		"clipped block":            {`<span style="display:inline-block;height:50px;overflow:hidden">text</span>`, 50},
		"item out of sight":        {`<span style="display:inline-flex;height:40px;overflow:hidden;align-items:center"><i style="width:9px;height:100px"></i></span>`, 40},
		"layout containment":       {`<button style="contain:layout;height:50px;padding:5px;border:0;font:inherit">text</button>`, 45},
		"paint containment":        {`<span style="display:inline-flex;contain:paint;height:50px"><i style="width:9px;height:20px"></i></span>`, 20},
		"two lines in a button":    {`<button style="height:80px;padding:5px;border:0;font:inherit">one<br>two</button>`, 58},
		"blocks in a button":       {`<button style="height:80px;padding:5px;border:0;font:inherit"><div>one</div><div>two</div></button>`, 58},
		"block after empty inline": {`<span style="display:inline-block;height:50px"><i></i><b style="display:block;height:50px"></b></span>`, 50},
		"text around empty inline": {`<span style="display:inline-block;height:50px">text<b style="display:block"></b><i></i></span>`, 18},
		"column in a block":        {`<span style="display:inline-block"><div style="display:flex;flex-direction:column"><b>one</b><b>two</b></div></span>`, 18},
		"empty inline alone":       {`<span style="display:inline-block;height:50px"><i></i></span>`, 50},
	} {
		_, g := lay(t, `<!doctype html><body style="margin:0;font:16px/1.6 Arial"><div>`+tc.body+`<b id=mark style="display:inline-block;width:1px;height:0"></b></div>`, 300)
		top := g["mark"].Bounds.Max.Y
		if top < tc.want-1 || top > tc.want+1 {
			t.Errorf("%s: baseline at %d, want %d", name, top, tc.want)
		}
	}
}
