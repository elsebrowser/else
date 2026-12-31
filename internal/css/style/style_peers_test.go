package style

import (
	"reflect"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestStylePeers(t *testing.T) {
	const doc = `<!doctype html><style>
 .item{color:blue;font-size:13px} .red{color:red}
 a:link{text-decoration:underline} span:nth-child(2){font-weight:bold}
 .generated::before{content:"hello"} .dynamic{color:var(--color)}
 .moving{transition:color 1s} .attr{width:attr(data-size px)}
 </style><body>`
	const row = `<div class=item><span>one</span><span>two</span><a href="/x">x</a><p style="margin:5px">hello</p></div>`
	const other = `<div class=red><span>red</span></div><div dir=auto>עברית</div><div dir=auto>test</div>
 <div style="color:green">one</div><div style="color:blue">two</div>
 <table border="1" cellpadding="2"><tr><td>A</td></tr></table><table border="0" cellpadding="7"><tr><td>B</td></tr></table>
 <div class=generated>one</div><div class=generated>two</div><div class=moving></div><div class=moving></div>
 <p class=dynamic style="--color:red"></p><p class=dynamic style="--color:blue"></p>`
	check := func(src string, plan *StylePeers) {
		t.Helper()
		root, err := html.Parse(strings.NewReader(src))
		if err != nil {
			t.Fatal(err)
		}
		compute := func(plan *StylePeers) Map {
			cache := RenderCache{Initial: true, Peers: plan}
			run, _ := cache.Compile(root, nil, 800, 600, nil, &Motion{}, false)
			defer cache.EndProbe()
			m, _ := run(nil)
			return m
		}
		want, got := compute(nil), compute(plan)
		if len(want) != len(got) {
			t.Fatalf("style count %d want %d", len(got), len(want))
		}
		for n := range root.Descendants() {
			if n.Type != html.ElementNode {
				continue
			}
			if !reflect.DeepEqual(want[n], got[n]) {
				t.Fatalf("style mismatch for %s %v", n.Data, n.Attr)
			}
		}
	}
	src := doc + strings.Repeat(row, 5) + other
	var plan StylePeers
	check(src, &plan)
	replay := StylePeers{Data: plan.Data}
	check(src, &replay)
	if plan.Reused < 20 || replay.Reused != plan.Reused {
		t.Fatalf("reused %d on capture and %d on replay", plan.Reused, replay.Reused)
	}
	// Ordinals are hints from another sandbox. Wrong parents, selector
	// matches, attributes and malformed references must not change results.
	check(strings.Replace(src, "class=item", "class=red", 1), &StylePeers{Data: plan.Data})
	check(strings.Replace(src, "margin:5px", "margin:8px", 1), &StylePeers{Data: plan.Data})
	check(src, &StylePeers{Data: plan.Data[:len(plan.Data)/2]})
	check(src, &StylePeers{Data: []byte{255, 255, 255, 255, 127, 0, 1, 1, 1, 1, 1}})
}
