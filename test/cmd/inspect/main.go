// Command inspect replays a recorded page and prints the boxes and styles of
// the elements whose own text or class contains a query, with their ancestors.
// Usage: inspect ZIP URL WIDTHxHEIGHT QUERY [depth] [css]
package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/network/snapshot"
	"github.com/elsebrowser/else/internal/render/graphics"

	"golang.org/x/net/html"
)

func attr(n *html.Node, k string) string { v, _ := state.Attr(n, k); return v }

func main() {
	data, err := os.ReadFile(os.Args[1])
	check(err)
	s, err := snapshot.Replay(data)
	check(err)
	c := client.New()
	c.WrapTransport = s.Wrap
	c.DisableDomainBlocking = true
	var w, h int
	fmt.Sscanf(os.Args[3], "%dx%d", &w, &h)
	session := session.New(c)
	session.SetViewport(w, h)
	ctx := context.Background()
	check(session.Open(ctx, os.Args[2]))
	page := session.Page()
	prepared, _, _, err := graphics.PrepareStaged(ctx, c, page, graphics.Display{Width: w, Height: h, Density: 1}, false)
	check(err)
	prepared.EnsureViewport(w, h)
	geo, err := prepared.Measure(w, h)
	check(err)
	boxes := map[*html.Node]string{}
	for n, g := range geo {
		boxes[n] = fmt.Sprint(g.Bounds)
	}
	list, err := prepared.InspectLayout(w, h, 1)
	check(err)
	for i := range list.Commands {
		cmd := &list.Commands[i]
		if cmd.Text != "" && cmd.Node != nil {
			boxes[cmd.Node] += fmt.Sprintf("text%v%q dot=%.3f %+v ", cmd.Bounds, cmd.Text, float64(cmd.Dot.X)/64, cmd.Style)
		}
	}
	type edge struct{ Padding, Border, Margin string }
	edges := map[*html.Node]edge{}
	if os.Getenv("METRICS") != "" {
		for n, m := range prepared.ContainerMetrics(w, prepared.Styles) {
			if strings.Contains(attr(n, "class"), os.Getenv("METRICS")) {
				fmt.Printf("container %.60s %+v box=%s\n", attr(n, "class"), m, boxes[n])
			}
		}
	}
	query := os.Args[4]
	depth := 6
	if len(os.Args) > 5 {
		depth, _ = strconv.Atoi(os.Args[5])
	}
	css := len(os.Args) > 6
	limit := 2
	if len(os.Args) > 7 {
		limit, _ = strconv.Atoi(os.Args[7])
	}
	found := 0
	for n := range page.DOM.Descendants() {
		match := false
		if n.Type == html.TextNode && strings.Contains(n.Data, query) && len(n.Data) < 2000 && n.Parent.Data != "script" && n.Parent.Data != "style" {
			match = true
		}
		if n.Type == html.ElementNode && strings.HasPrefix(query, ".") && strings.Contains(" "+attr(n, "class")+" ", " "+query[1:]+" ") {
			match = true
		}
		if !match {
			continue
		}
		found++
		if found > limit {
			break
		}
		fmt.Println("=== match", found)
		if os.Getenv("TREE") != "" {
			var walk func(*html.Node, int)
			walk = func(p *html.Node, d int) {
				if p.Type == html.TextNode {
					if t := strings.TrimSpace(p.Data); t != "" {
						fmt.Printf("%*s#text %.40q %s\n", 2*d, "", t, boxes[p])
					}
					return
				}
				if p.Type != html.ElementNode {
					return
				}
				e := edges[p]
				cs := prepared.Styles[p]
				fmt.Printf("%*s<%s class=%.60q> box=%s pad=%v margin=%v\n", 2*d, "", p.Data, attr(p, "class"), boxes[p], e.Padding, e.Margin)
				for _, line := range strings.Split(strings.TrimSpace(cs.CSS()), "\n") {
					for _, k := range []string{"display", "width", "min-width", "max-width", "flex", "white-space", "overflow:", "float", "gap", "column-gap", "justify", "align", "grid", "margin"} {
						if strings.HasPrefix(line, k) && !strings.HasSuffix(line, ": auto;") && !strings.HasSuffix(line, ": none;") && line != "flex-grow: 0;" && line != "flex-shrink: 1;" && line != "white-space: normal;" && line != "margin: 0px 0px 0px 0px;" {
							fmt.Printf("%*s    %s\n", 2*d, "", line)
							break
						}
					}
				}
				for c := range p.ChildNodes() {
					walk(c, d+1)
				}
			}
			walk(n, 0)
			continue
		}
		var chain []*html.Node
		for p := n; p != nil && len(chain) < depth; p = p.Parent {
			chain = append(chain, p)
		}
		for i := len(chain) - 1; i >= 0; i-- {
			p := chain[i]
			if p.Type == html.TextNode {
				fmt.Printf("%*s#text %q %s\n", 2*(len(chain)-1-i), "", strings.TrimSpace(p.Data), boxes[p])
				continue
			}
			e := edges[p]
			fmt.Printf("%*s<%s class=%q> box=%s pad=%v border=%v margin=%v\n", 2*(len(chain)-1-i), "", p.Data, attr(p, "class"), boxes[p], e.Padding, e.Border, e.Margin)
			if css {
				for _, line := range strings.Split(strings.TrimSpace(prepared.Styles[p].CSS()), "\n") {
					for _, k := range []string{"display", "width", "min-width", "max-width", "flex", "white-space", "overflow:", "text-overflow", "float", "gap", "column-gap", "justify", "align", "grid", "font-size", "font-weight"} {
						if strings.HasPrefix(line, k) {
							fmt.Printf("%*s    %s\n", 2*(len(chain)-1-i), "", line)
							break
						}
					}
				}
			}
		}
	}
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
