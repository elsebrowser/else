package graphics

import (
	"context"
	"image"
	"net/url"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/srcset"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/resource"

	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type hintKey struct {
	kind    resource.ResourceKind
	address string
}

func priority(n *html.Node) int {
	value, _ := state.Attr(n, "fetchpriority")
	switch strings.ToLower(value) {
	case "high":
		return 4
	case "low":
		return -1
	}
	return 0
}

// Leave transfer capacity for images and stylesheets.
const maxEarlyFonts = 3

func preloadFont(n *html.Node) bool {
	for a := n.Parent; a != nil; a = a.Parent {
		if a.DataAtom == atom.Template || a.DataAtom == atom.Noscript {
			return false
		}
	}
	if _, disabled := state.Attr(n, "disabled"); disabled {
		return false
	}
	cors, _ := state.Attr(n, "crossorigin")
	if strings.EqualFold(cors, "use-credentials") {
		return false
	}
	kind, _ := state.Attr(n, "type")
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "", "font/woff2", "font/woff", "font/ttf", "font/otf":
		return true
	}
	return false
}

func (plan *resourcePlan) earlyFont(u *url.URL) {
	if len(plan.earlyFonts) >= maxEarlyFonts {
		return
	}
	for _, f := range plan.earlyFonts {
		if f.URL.String() == u.String() {
			return
		}
	}
	plan.earlyFonts = append(plan.earlyFonts, resource.Transfer{Kind: resource.Font, URL: u})
}

func (plan *resourcePlan) discover(ctx context.Context, r Loader, p *document.Page, d Display) {
	hints := map[hintKey]int{}
	plan.hints = hints
	batch, ok := r.(batchLoader)
	if !ok || p.DOM == nil {
		return
	}
	var sheets []resource.Transfer
	// Retain font hints until CSS matching can rule out bundled faces.
	selection := sheet.Selection{Dark: state.PrefersDark(p.DOM)}
	for _, n := range p.ResourceLinks {
		if n.DataAtom != atom.Link || n.Namespace != "" {
			continue
		}
		if path, ok := selection.LinkedSheet(n); ok {
			if u := p.Upgrade.Resolve(p.BaseURL, path); u != nil {
				if _, known := p.ScriptSheets[u.String()]; !known {
					sheets = append(sheets, resource.Transfer{Kind: resource.Sheet, URL: u})
					if pr := priority(n); pr != 0 {
						hints[hintKey{resource.Sheet, u.String()}] = pr
					}
				}
			}
		}
		rel, _ := state.Attr(n, "rel")
		if !slices.Contains(strings.Fields(strings.ToLower(rel)), "preload") {
			continue
		}
		query, _ := state.Attr(n, "media")
		if !media.MatchScheme(query, d.Width, 0, selection.Dark) {
			continue
		}
		path, _ := state.Attr(n, "href")
		as, _ := state.Attr(n, "as")
		var kind resource.ResourceKind
		switch strings.ToLower(as) {
		case "image":
			kind = resource.Image
			if set, ok := state.Attr(n, "imagesrcset"); ok {
				sizes, _ := state.Attr(n, "imagesizes")
				path = srcset.Select(set, sizes, path, d.Width, d.Height, 0, d.Density).URL
			}
		case "font":
			if !preloadFont(n) {
				continue
			}
			kind = resource.Font
		case "style":
			kind = resource.Sheet
		default:
			continue
		}
		if strings.TrimSpace(path) == "" {
			continue
		}
		if u := p.Upgrade.Resolve(p.BaseURL, path); u != nil {
			pr := priority(n)
			if pr == 0 {
				pr = 3
			}
			key := hintKey{kind, u.String()}
			hints[key] = pr
		}
	}
	slices.SortStableFunc(sheets, func(a, b resource.Transfer) int {
		return hints[hintKey{b.Kind, b.URL.String()}] - hints[hintKey{a.Kind, a.URL.String()}]
	})
	resources, local := r.(prefetchLoader)
	// Start only fills the free slots. For longer lists let Prefetch refill
	// them as sheets arrive, before resolving imports in document order.
	if !local || len(sheets) > resource.MaxConcurrentResources {
		batch.Prefetch(ctx, sheets)
		sheets = nil
	}
	// The validated DOM supplies the final base and picture source order.
	// Leave normal and lazy images to viewport scheduling. A single explicit
	// lead candidate can overlap stylesheet fetches and style computation.
	if lead := earlyImage(p, d, hints); lead != nil {
		sheets = append(sheets, resource.Transfer{Kind: resource.Image, URL: lead, Pixels: MaxPagePixels})
	}
	if local {
		resources.Start(ctx, sheets)
	} else if early, ok := r.(interface {
		Preload(context.Context, []resource.Transfer)
	}); ok {
		early.Preload(ctx, sheets)
	}
}

func earlyImage(p *document.Page, d Display, hints map[hintKey]int) *url.URL {
	var best *url.URL
	score := 0
	for _, ref := range p.Images {
		n := ref.Node
		if n.DataAtom != atom.Img {
			continue
		}
		loading, _ := state.Attr(n, "loading")
		pr := priority(n)
		if pr < 0 {
			continue
		}
		// An eager image can be far outside an on-demand viewport. Leave
		// its position to preview layout unless the page also gave it priority.
		if !d.OnDemand && strings.EqualFold(loading, "eager") && pr == 0 {
			pr = 1
		}
		if strings.EqualFold(loading, "lazy") {
			pr = 0
		}
		if pr <= score && len(hints) == 0 {
			continue
		}
		candidate := srcset.Source(n, ref.Src, d.Width, d.Height, d.Density)
		if candidate.URL == "" {
			continue
		}
		u := p.Upgrade.Resolve(p.BaseURL, candidate.URL)
		if u == nil {
			continue
		}
		if hint, ok := hints[hintKey{resource.Image, u.String()}]; ok {
			pr = hint
		}
		if pr <= score {
			continue
		}
		hidden := false
		for a := n; a != nil; a = a.Parent {
			if _, ok := state.Attr(a, "hidden"); ok || a.DataAtom == atom.Template || a.DataAtom == atom.Noscript || a.DataAtom == atom.Video {
				hidden = true
				break
			}
		}
		if !hidden {
			best, score = u, pr
		}
		if score >= 4 {
			break
		}
	}
	return best
}

type viewport struct {
	distant distantImages
	images  map[*html.Node]bool
	fonts   map[style.FontKey]map[int]bool
}

// For a couple of small icons or repeated spacers, load them eagerly
// instead of laying out the whole document to find offscreen images.
// Declared dimensions are a hint. The normal decode budgets still apply.
func smallImageSet(p *layout.Prepared) bool {
	icons := 0
	fixed := func(l style.Length) bool {
		return l.Set && !l.Auto && l.Keyword == 0 && !l.DependsOnBase() && !l.Characters
	}
	sources := make(map[string]bool)
	for _, ref := range p.Page.Images {
		n := ref.Node
		if n.DataAtom != atom.Img || n.Parent != nil && (n.Parent.DataAtom == atom.Picture || n.Parent.DataAtom == atom.Video) {
			return false
		}
		c, ok := p.Styles[n]
		if !ok || c.Display == style.None {
			continue
		}
		if c.Picture.Src != "" || !fixed(c.Width) || !fixed(c.Height) || c.MinWidth.Set || c.MinHeight.Set {
			return false
		}
		if _, ok := state.Attr(n, "srcset"); ok {
			return false
		}
		if mode, _ := state.Attr(n, "loading"); strings.EqualFold(mode, "lazy") {
			return false
		}
		w, h := c.Width.CSSPixels(0), c.Height.CSSPixels(0)
		// One-pixel spacers can occur in every row. Repeating one
		// small source doesn't require a preview of the entire table.
		if sources[ref.Src] && h == 1 && w <= 1024 {
			continue
		}
		icons++
		if icons > 32 || w > 96 || h > 96 || w*h > 1024 {
			return false
		}
		sources[ref.Src] = true
		if len(sources) > 2 {
			return false
		}
	}
	return true
}

// Run layout on a copy. Placeholder bounds let explicit CSS and HTML
// dimensions reserve space before any network images have arrived.
func preview(p layout.Prepared, d Display) viewport {
	if d.Height <= 0 || p.Page.DOM == nil {
		return viewport{}
	}
	p.ImageBoxes = d.OnDemand
	p.Images = map[*html.Node]image.Image{}
	placeholder := image.NewRGBA(image.Rect(0, 0, 300, 150))
	for _, ref := range p.Page.Images {
		p.Images[ref.Node] = placeholder
	}
	list, err := p.LayoutViewport(d.Width, d.Height, 1)
	if err != nil {
		return viewport{}
	}
	v := viewport{images: map[*html.Node]bool{}, fonts: map[style.FontKey]map[int]bool{}}
	if d.OnDemand {
		v.distant = make(distantImages)
		// Clipped or transparent images can have a box but no paint command.
		for _, box := range list.Boxes {
			n := box.Node
			if n != nil && (n.DataAtom == atom.Img || n.DataAtom == atom.Video) {
				v.distant[n] = v.distant[n].Union(box.Transformed())
			}
		}
	}
	for _, layer := range []*paint.List{list, list.Fixed} {
		if layer == nil {
			continue
		}
		top := d.Top
		if layer == list.Fixed {
			top = 0
		}
		visible := image.Rect(0, top, d.Width, top+d.Height)
		for _, cmd := range layer.Commands {
			n := cmd.Node
			if d.OnDemand && layer == list && n != nil && cmd.Image != nil && (n.DataAtom == atom.Img || n.DataAtom == atom.Video) {
				v.distant[n] = v.distant[n].Union(cmd.Bounds)
			}
			if n == nil || !visible.Overlaps(cmd.Bounds) {
				continue
			}
			if cmd.Image != nil {
				v.images[n] = true
			}
			if cmd.Text == "" {
				continue
			}
			if n.Type == html.TextNode {
				n = n.Parent
			}
			c := p.Styles[n]
			for key := range c.FontKeys {
				if v.fonts[key] == nil {
					v.fonts[key] = map[int]bool{}
				}
				v.fonts[key][c.Weight] = true
			}
		}
	}
	return v
}
