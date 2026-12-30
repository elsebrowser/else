package graphics

import (
	"context"
	"image"
	"math"
	"mime"
	"net/url"
	"path"
	"strings"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Share the document's request and pixel budgets, including late image loads.
type videoResources struct {
	loader    Loader
	remaining *int
	attempted map[*html.Node]string
	frames    map[*content.Document]*decoration.VideoFrame
}

func videoSource(n *html.Node, base *url.URL, upgrade weburl.Upgrade, width int) *url.URL {
	if poster, _ := state.Attr(n, "poster"); strings.TrimSpace(poster) != "" || videoFallback(n) != nil {
		return nil
	}
	candidate := func(node *html.Node) *url.URL {
		src, _ := state.Attr(node, "src")
		if strings.TrimSpace(src) == "" {
			return nil
		}
		u := upgrade.Resolve(base, src)
		if u == nil {
			return nil
		}
		typ, _ := state.Attr(node, "type")
		if typ != "" {
			media, _, err := mime.ParseMediaType(typ)
			if err != nil || media != "video/mp4" && media != "video/quicktime" {
				return nil
			}
		} else {
			switch strings.ToLower(path.Ext(u.Path)) {
			case ".mov", ".mp4", ".m4v", "":
			default:
				return nil
			}
		}
		return u
	}
	if _, ok := state.Attr(n, "src"); ok {
		return candidate(n)
	}
	for child := range n.ChildNodes() {
		if child.DataAtom != atom.Source {
			continue
		}
		query, _ := state.Attr(child, "media")
		if media.MatchScheme(query, width, 0, state.PrefersDark(n)) {
			if u := candidate(child); u != nil {
				return u
			}
		}
	}
	return nil
}

// sizeVideos finds the size of each video that its style does not give, so that
// the page need not move when the video is scrolled into view.
func sizeVideos(r Loader, p *layout.Prepared, plan *resourcePlan, visible func(*html.Node) bool) {
	definite := func(l style.Length) bool { return l.Set && !l.Auto && l.Keyword == 0 }
	for n := range p.Page.DOM.Descendants() {
		if n.DataAtom != atom.Video || !visible(n) {
			continue
		}
		c := p.Styles[n]
		preload, _ := state.Attr(n, "preload")
		// A percentage height is automatic unless the parent's is fixed.
		if definite(c.Width) && definite(c.Height) && !c.Height.DependsOnBase() || strings.EqualFold(strings.TrimSpace(preload), "none") {
			continue
		}
		u := videoSource(n, p.Page.BaseURL, p.Page.Upgrade, p.Width)
		if u == nil {
			continue
		}
		plan.add(task{u: u, kind: resource.VideoSize, priority: -3, apply: func(ctx context.Context) bool {
			doc := r.Load(ctx, u, resource.VideoSize)
			if doc == nil || doc.Size.X < 1 || p.Images[n] != nil {
				return false
			}
			p.Images[n] = content.NewBlank(doc.Size)
			return true
		}}, true)
	}
}

type VideoTarget struct {
	node *html.Node
	url  *url.URL
}

// VisibleVideos returns the inclusive scroll range before another video
// enters view. Unlike images, movies have no offscreen prefetch margin.
func (u *PageResources) VisibleVideos(p *layout.Prepared, list *paint.List, d Display) (*[2]int, []VideoTarget) {
	if u == nil || u.videos == nil || list == nil || d.Height <= 0 {
		return nil, nil
	}
	var targets []VideoTarget
	lo, hi := 0, math.MaxInt32
	for _, layer := range []*paint.List{list, list.Fixed} {
		if layer == nil {
			continue
		}
		top := d.Top
		if layer == list.Fixed {
			top = 0
		}
		viewport := image.Rect(0, top, d.Width, top+d.Height)
		for _, cmd := range layer.Commands {
			n := cmd.Node
			if !decoration.IsVideoPlaceholder(cmd.Image) {
				continue
			}
			if _, blank := p.Images[n].(content.Blank); p.Images[n] != nil && !blank {
				continue
			}
			bounds := cmd.Bounds
			if cmd.Clip != nil {
				bounds = bounds.Intersect(*cmd.Clip)
			}
			if bounds.Empty() || bounds.Max.X <= 0 || bounds.Min.X >= d.Width {
				continue
			}
			// An embedded document owns its own URLs and resource policy.
			if _, ok := p.Styles[n]; !ok {
				continue
			}
			target := videoSource(n, p.Page.BaseURL, p.Page.Upgrade, d.Width)
			if target == nil || u.videos.attempted[n] == target.String() {
				continue
			}
			if viewport.Overlaps(bounds) {
				targets = append(targets, VideoTarget{n, target})
			} else if layer == list {
				if bounds.Max.Y <= top {
					lo = max(lo, bounds.Max.Y)
				} else {
					hi = min(hi, bounds.Min.Y-d.Height)
				}
			}
		}
	}
	if lo == 0 && hi == math.MaxInt32 {
		return nil, targets
	}
	return &[2]int{lo, hi}, targets
}

// LoadVideoPreviews runs between immutable layouts on the deferred resource pass.
func (u *PageResources) LoadVideoPreviews(ctx context.Context, p *layout.Prepared, targets []VideoTarget, frame func(context.Context, []byte) image.Image) int {
	if len(targets) == 0 {
		return 0
	}
	v := u.videos
	if local, ok := v.loader.(prefetchLoader); ok {
		defer local.Close()
	}
	if v.frames == nil {
		v.frames = make(map[*content.Document]*decoration.VideoFrame)
		v.attempted = make(map[*html.Node]string)
	}
	loaded := 0
	for _, target := range targets {
		if ctx.Err() != nil {
			break
		}
		// A failed movie must not keep scheduling layouts on every scroll.
		v.attempted[target.node] = target.url.String()
		if preview := v.load(ctx, target.url, frame); preview != nil {
			frame := *preview
			if known, ok := p.Images[target.node].(content.Blank); ok {
				frame.Size = known.Max
			}
			p.Images[target.node] = &frame
			loaded++
		}
	}
	return loaded
}

// Cache by the resolved document so repeated sources and redirect aliases
// consume only one decode and one pixel allocation.
func (v *videoResources) load(ctx context.Context, target *url.URL, frame func(context.Context, []byte) image.Image) *decoration.VideoFrame {
	doc := v.loader.Load(ctx, target, resource.Video)
	if doc == nil {
		return nil
	}
	if preview, seen := v.frames[doc]; seen {
		return preview
	}
	if *v.remaining <= 0 {
		return nil
	}
	var img image.Image
	if doc.Pixels != nil {
		img = doc.Pixels
	} else if frame != nil {
		img = frame(ctx, doc.Body)
	}
	if ctx.Err() != nil {
		return nil
	}
	v.frames[doc] = nil
	if img == nil {
		return nil
	}
	size := img.Bounds().Size()
	if size.X < 1 || size.Y < 1 || size.X > 640 || size.Y > 360 || size.X*size.Y > *v.remaining {
		return nil
	}
	*v.remaining -= size.X * size.Y
	preview := &decoration.VideoFrame{Image: img}
	v.frames[doc] = preview
	return preview
}
