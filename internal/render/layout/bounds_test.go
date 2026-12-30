package layout_test

import (
	"runtime"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/render/raster"
)

// A page may write any number. None may make layout or painting panic, or
// allocate far more than the page it draws.
func TestHostileValues(t *testing.T) {
	long := strings.Repeat("x", 100<<10)
	for name, markup := range map[string]string{
		"wavy line":        `<div style="text-decoration:underline wavy red;text-decoration-thickness:1e9px">hello</div>`,
		"thick wavy line":  `<div style="text-decoration:underline wavy red;text-decoration-thickness:1000px">hello</div>`,
		"negative weight":  `<style>@counter-style c{system:additive;additive-symbols:calc(-1) 'x'} li::before{content:counter(list-item,c)}</style><ol start=5><li>x</ol>`,
		"size adjust":      `<p style="font-size-adjust:600;line-height:0;height:100px;overflow:hidden">a`,
		"infinite adjust":  `<p style="font-size-adjust:inf">a</p><p style="font-size-adjust:1e999">a</p><p style="font-size-adjust:nan">a`,
		"long symbol":      `<style>li{counter-set:list-item 30} li::before{content:counter(list-item, symbols(symbolic '` + long + `'))}</style><ol>` + strings.Repeat("<li>x", 50),
		"column count":     `<div style="column-count:2000000000">` + strings.Repeat("word ", 200) + `</div>`,
		"infinite numbers": `<p style="opacity:nan;line-height:inf;tab-size:infinity;order:0x10;flex-grow:1_0;aspect-ratio:inf/nan;z-index:99999999999999999999">a`,
	} {
		t.Run(name, func(t *testing.T) {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			list := build(t, markup, 400)
			if _, err := raster.Paint(list, list.Bounds, 2); err != nil {
				t.Fatal(err)
			}
			runtime.ReadMemStats(&after)
			if used := (after.TotalAlloc - before.TotalAlloc) >> 20; used > 64 {
				t.Errorf("allocated %d MiB", used)
			}
		})
	}
}
