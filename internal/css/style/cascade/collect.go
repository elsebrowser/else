package cascade

import (
	"net/url"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/variable"
	"github.com/elsebrowser/else/internal/css/syntax"

	"golang.org/x/net/html"
)

// Context identifies the element and stylesheet environment for one cascade.
type Context struct {
	Element    *html.Node
	Part       string
	Scopes     map[*html.Node]*html.Node
	SheetURLs  map[*html.Node]*url.URL
	Registered map[string]*variable.Registration
}

// Collector reuses custom property sets across elements in one stylesheet pass.
type Collector struct {
	shared map[*parser.Declaration]*variable.Shared
}

// Collect cascades custom properties first so substitutions can see
// their winning values regardless of where the reference appeared.
func (a *Collector) Collect(ctx Context, groups []Rule, ordered []Declaration, scope func() *variable.Scope) ([]Declaration, map[*parser.Declaration]*html.Node, map[string]bool) {
	var protected map[string]bool
	var origins map[*parser.Declaration]*html.Node
	var rollbacks map[string]bool
	var pendingRollback bool
	for _, important := range []bool{false, true} {
		OrderLayers(groups, important, false)
		for _, decl := range groups {
			// A shared variable-only rule needs no per-declaration work
			// unless we must merge values or record their base URLs.
			if decl.Sheet != nil && ctx.SheetURLs == nil && len(decl.Declarations) > 0 {
				if vars := a.shared[&decl.Declarations[0]]; vars != nil && vars.Plain {
					if important {
						continue
					}
					if local := scope(); local.Shared == nil && local.Values == nil {
						local.Shared = vars
						continue
					}
				}
			}
			var shared bool // the variables of this rule
			for _, d := range decl.Declarations {
				if d.Important != important || !PseudoProperty(ctx.Part, d.Name) {
					continue
				}
				if strings.Contains(d.Name, "\\") {
					d.Name = variable.Name(d.Name)
				}
				if strings.HasPrefix(d.Name, "--") {
					if strings.Contains(syntax.ASCIILower(d.Value), "revert-") {
						if rollbacks == nil {
							rollbacks = make(map[string]bool)
						}
						rollbacks[d.Name] = true
					}
					local := scope()
					if ctx.SheetURLs != nil {
						local.SetBase(variable.Name(d.Name), ctx.SheetURLs[decl.Sheet])
					}
					// Whatever comes after the first rule overrides it.
					if !shared && !important && decl.Sheet != nil && local.Shared == nil && local.Values == nil {
						local.Shared, shared = a.share(decl.Declarations, ctx.Registered), true
					}
					if shared {
						continue
					}
					if local.Values == nil {
						local.Values = make(map[string]string)
					}
					local.Values[variable.Name(d.Name)] = d.Value
					if important {
						if protected == nil {
							protected = map[string]bool{}
						}
						protected[variable.Name(d.Name)] = true
					}
				} else if strings.EqualFold(d.Value, "revert-rule") || strings.EqualFold(d.Value, "revert-layer") {
					ordered = rollback(ordered, decl.Declared(d), syntax.ASCIILower(d.Value))
				} else {
					// A reference that fails, or leaves an invalid value,
					// computes to unset and not to an earlier declaration.
					if parser.Substitutes(d.Value) {
						scope()
						if ctx.Scopes != nil && strings.Contains(syntax.ASCIILower(decl.SelectorText), "::part(") {
							host := ctx.Element
							for root := ctx.Scopes[host]; root != nil && root != ctx.Scopes[decl.Sheet] && root.Parent != nil; root = ctx.Scopes[host] {
								host = root.Parent
							}
							if origins == nil {
								origins = make(map[*parser.Declaration]*html.Node)
							}
							origins[&decl.Declarations[0]] = host
						}
						pendingRollback = pendingRollback || strings.Contains(syntax.ASCIILower(d.Value), "revert-")
						ordered = append(ordered, decl.Declared(parser.Declaration{Name: d.Name, Value: "unset", Important: d.Important}))
					}
					ordered = append(ordered, decl.Declared(d))
				}
			}
		}
	}
	if len(rollbacks) != 0 {
		rollbackVariables(scope(), groups, rollbacks)
	}
	if pendingRollback {
		kept := ordered[:0]
		for _, d := range ordered {
			if parser.Substitutes(d.Value) && strings.Contains(syntax.ASCIILower(d.Value), "revert-") {
				if keyword := syntax.ASCIILower(strings.TrimSpace(scope().Expand(d.Value))); keyword == "revert-rule" || keyword == "revert-layer" {
					kept = rollback(kept, d, keyword)
					continue
				}
			}
			kept = append(kept, d)
		}
		ordered = kept
	}
	return ordered, origins, protected
}

func (a *Collector) share(declarations []parser.Declaration, registered map[string]*variable.Registration) *variable.Shared {
	key := &declarations[0]
	if s := a.shared[key]; s != nil {
		return s
	}
	s := variable.Share(declarations, registered)
	if a.shared == nil {
		a.shared = map[*parser.Declaration]*variable.Shared{}
	}
	a.shared[key] = s
	return s
}

func rollback(previous []Declaration, d Declaration, keyword string) []Declaration {
	return slices.DeleteFunc(previous, func(o Declaration) bool {
		if o.Name != d.Name {
			return false
		}
		if keyword == "revert-rule" {
			return o.Rule == d.Rule
		}
		return userSheet(o.Sheet) == userSheet(d.Sheet) && o.Layer == d.Layer && o.Important == d.Important && (o.Sheet == nil) == (d.Sheet == nil)
	})
}

// Only a rollback needs more than the winning custom declaration. Replay
// those names once the other variables used by their fallbacks are known.
func rollbackVariables(v *variable.Scope, groups []Rule, names map[string]bool) {
	var kept []Declaration
	for _, important := range []bool{false, true} {
		OrderLayers(groups, important, false)
		for _, group := range groups {
			for _, d := range group.Declarations {
				if d.Important != important || !names[variable.Name(d.Name)] {
					continue
				}
				d.Name = variable.Name(d.Name)
				item := group.Declared(d)
				keyword := syntax.ASCIILower(strings.TrimSpace(v.Expand(d.Value)))
				if keyword == "revert-layer" || keyword == "revert-rule" {
					kept = rollback(kept, item, keyword)
				} else {
					kept = append(kept, item)
				}
			}
		}
	}
	for name := range names {
		v.Set(name, "unset", false)
	}
	for _, d := range kept {
		v.Set(d.Name, d.Value, false)
	}
}
