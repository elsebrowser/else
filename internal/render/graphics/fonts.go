package graphics

import (
	"context"
	"maps"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/elsebrowser/else/internal/css/fontface"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/memo"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/typography"
	"github.com/elsebrowser/else/internal/render/typography/webfont"

	"golang.org/x/net/html"
)

// Count a face once even when several rules or delayed loads share it.
const maxPageFontBytes = webfont.MaxPageBytes

type substitute struct {
	face style.FaceRange
	load Finish
}

func loadSubstitutes(ctx context.Context, fonts style.Fonts, key style.FontKey, weights map[int]bool, candidates []substitute, slots func() int) bool {
	changed := false
	for _, weight := range slices.Sorted(maps.Keys(weights)) {
		best := math.MaxInt
		for _, face := range fonts[key] {
			// A local preview face must not prevent a deferred author load.
			if face.Author() {
				best = min(best, face.Rank(weight))
			}
		}
		if best == 0 {
			continue
		}
		// Use the same CSS ranking as binding. Only try a worse
		// source if a better source fails to load.
		slices.SortStableFunc(candidates, func(a, b substitute) int { return a.face.Rank(weight) - b.face.Rank(weight) })
		for _, candidate := range candidates {
			rank := candidate.face.Rank(weight)
			if rank >= best || ctx.Err() != nil || slots() <= 0 {
				break
			}
			if candidate.load(ctx) {
				changed = true
				if len(candidate.face.Coverage) == 0 {
					break
				}
				// The other files of this weight have its other characters.
				best = rank + 1
			}
		}
	}
	return changed
}

func (b *decodeBudget) loadFonts(ctx context.Context, r Loader, p *layout.Prepared, declarations []style.FontRule, plan *resourcePlan, later *[]Finish) {
	remaining := &b.fonts
	rules := fontface.Current(declarations, p.Page.Upgrade)
	// Tiled clients can display fallback text and replace it on the next
	// layout. Keep author preloads and ordinary full-page rendering intact.
	progressive := plan.staged && b.display.OnDemand && b.display.Height > 0
	// Keep every requested weight for normal matching. Only speculate on
	// prominent text, so offscreen body faces do not occupy the pool.
	wanted := map[style.FontKey]map[int]bool{}
	// A family without a face of the style that is asked for uses another.
	bundled := map[style.FontKey]*bundledText{}
	declared := map[string]map[style.FaceStyle]bool{}
	for _, rule := range rules {
		if len(rule.Local) > 0 && bundled[rule.Key] == nil {
			bundled[rule.Key] = &bundledText{chars: map[rune]bool{}}
		}
		family := rule.Key.Family
		if declared[family] == nil {
			declared[family] = map[style.FaceStyle]bool{}
		}
		declared[family][rule.Range.Style] = true
		if p.WebFamilies == nil {
			p.WebFamilies = map[string]bool{}
		}
		p.WebFamilies[family] = true
	}
	type request struct {
		families string
		weight   int
		italic   bool
		styles   [3]style.FaceStyle
		language string
	}
	type demand struct {
		early   bool
		bundles []*bundledText
	}
	var seen memo.Cache[request, demand]
	// Reuse the large style value whose address we pass to FontKeys.
	var n *html.Node
	var c style.Computed
	for n, c = range p.Styles {
		if c.Display == style.None {
			continue
		}
		prominent := false
		if plan.staged && c.Size > style.Initial().Size {
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == html.TextNode && strings.TrimSpace(child.Data) != "" {
					prominent = true
					break
				}
			}
		}
		// Expand each family list once per weight and style, and again
		// only if a later element promotes it for early loading.
		for _, c := range []*style.Computed{&c, c.FirstLine, c.OnFirstLine} {
			if c == nil {
				continue
			}
			req := request{c.Families, c.Weight, c.Italic, c.FaceStyles(), typography.FontLanguage(c.Language)}
			if prev, ok := seen[req]; ok && (prev.early || !prominent) {
				for _, b := range prev.bundles {
					b.collect(n)
				}
				continue
			}
			current := demand{early: prominent}
			for key := range c.FontKeys {
				for _, kind := range req.styles {
					if declared[key.Family][kind] {
						key.Italic = kind != style.NormalFace
						break
					}
				}
				if wanted[key] == nil {
					wanted[key] = map[int]bool{}
					if declared[key.Family] != nil {
						if faces := key.Preferred(); len(faces) > 0 {
							bundled[key] = &bundledText{faces: faces, chars: map[rune]bool{}}
						}
					}
				}
				if b := bundled[key]; b != nil {
					current.bundles = append(current.bundles, b)
					b.collect(n)
				}
				wanted[key][c.Weight] = wanted[key][c.Weight] || prominent
			}
			seen.Put(req, current, 256)
		}
	}

	cache := map[*content.Document]*typography.WebFont{}
	p.Fonts = style.Fonts{}
	slots := func() int { return webfont.MaxPageFaces - len(cache) }
	plan.slots = slots
	options := make(map[style.FontKey][]substitute)
	// The first eager task runs after primary transfers have been queued.
	warm := !plan.staged
	var secondary []Finish
	preloads := len(plan.earlyFonts)
	for _, rule := range rules {
		key := rule.Key
		if wanted[key] == nil {
			continue
		}
		if b := bundled[key]; b != nil {
			if local, ok := b.match(rule); ok {
				p.Fonts[key] = append(p.Fonts[key], local)
				continue
			}
		}
		sources := rule.Sources(p.Page.BaseURL, p.Sheets)
		if len(sources) == 0 {
			continue
		}
		low, high, swap, blocking := rule.Range.Min, rule.Range.Max, rule.Swap, rule.Blocking
		fetch := func(ctx context.Context) bool {
			if warm {
				warm = false
				b.warmFonts(ctx, r, plan.eager)
			}
			for _, u := range sources {
				if ctx.Err() != nil || slots() <= 0 || *remaining <= 0 {
					break
				}
				var doc *content.Document
				if u.Scheme == "data" {
					doc = webfont.Inline(u)
				} else {
					doc = r.Load(ctx, u, resource.Font)
				}
				if doc == nil {
					continue
				}
				face, known := cache[doc]
				if !known {
					face = b.session.font(b.origin, doc, remaining)
					cache[doc] = face
				}
				if face != nil {
					plan.fontsChanged = true
					p.Fonts[key] = append(p.Fonts[key], rule.With(face))
					return true
				}
			}
			return false
		}
		// Reserve the limited face budget for weights used on the page
		// before considering substitutes from the same stylesheet.
		exact, early := false, false
		for weight, prominent := range wanted[key] {
			if low <= weight && weight <= high {
				exact = true
				early = early || prominent
			}
		}
		if !exact {
			if len(options[key]) == 0 {
				secondary = append(secondary, func(ctx context.Context) bool {
					return loadSubstitutes(ctx, p.Fonts, key, wanted[key], options[key], slots)
				})
			}
			options[key] = append(options[key], substitute{rule.Range, fetch})
		} else {
			hint := plan.hints[hintKey{resource.Font, sources[0].String()}]
			if sources[0].Scheme != "data" && len(plan.fonts) < slots() && (hint > 0 || hint == 0 && !progressive && early && blocking) {
				plan.earlyFont(sources[0])
			}
			plan.fonts = append(plan.fonts, func() {
				visible := false
				for weight := range plan.view.fonts[key] {
					if low <= weight && weight <= high {
						visible = true
						break
					}
				}
				pr := 0
				if visible {
					pr = 1
				}
				plan.add(task{u: sources[0], kind: resource.Font, priority: pr, apply: fetch}, progressive || swap || plan.view.fonts != nil && !visible)
			})
		}
	}
	// Overlap exact blocking matches with preview layout. The ordinary
	// batch still decides which faces to decode and bind before first paint.
	if loader, ok := r.(prefetchLoader); ok && len(plan.earlyFonts) > preloads {
		loader.Start(ctx, plan.earlyFonts[preloads:])
	}
	if plan.staged {
		*later = append(*later, secondary...)
	}
	plan.afterFonts = func() {
		if !plan.staged {
			for _, load := range secondary {
				load(ctx)
			}
		}
		// Fall back to system faces for families without a matched rule.
		for key := range wanted {
			if len(p.Fonts[key]) == 0 {
				if faces := key.SystemFace(); faces != nil {
					p.Fonts[key] = faces
				}
			}
		}
		p.BindFonts()
		plan.fontsChanged = false
	}
}

// A bundled Latin subset must not suppress a face needed for another script.
type bundledText struct {
	faces []style.FaceRange
	chars map[rune]bool
}

func (b *bundledText) collect(n *html.Node) {
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.TextNode {
			continue
		}
		for _, ch := range child.Data {
			if ch >= 128 && (unicode.IsLetter(ch) || unicode.IsMark(ch) || unicode.IsNumber(ch) || unicode.Is(unicode.Co, ch)) {
				b.chars[ch] = true
			}
		}
	}
}

func (b *bundledText) match(rule fontface.Rule) (style.FaceRange, bool) {
	faces := b.faces
	if len(rule.Local) != 0 {
		faces = rule.Local
	}
	for _, face := range faces {
		matched, ok := rule.WithLocal(face)
		if !ok {
			continue
		}
		// For a complete family, unrelated scripts use the normal fallback
		// chain. A targeted unicode-range may provide extra glyphs.
		if !face.Complete || len(matched.Coverage) > 0 {
			for ch := range b.chars {
				if (len(matched.Coverage) == 0 || matched.Coverage.Contains(ch)) && !face.Font.Has(ch) {
					return style.FaceRange{}, false
				}
			}
		}
		return matched, true
	}
	return style.FaceRange{}, false
}
