package engine

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/lib/weburl"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// sheetRules lists the rules of a sheet or of another rule for scripts. A
// style rule has its selector in the form scripts read back, and none when it
// is invalid. The rules may be inside a "style" rule or a "scope", which can
// also hold declarations, inside another "group", or inside "keyframes".
// The namespaces that the sheet declares follow on the next lines, each a
// prefix and an address.
func sheetRules(src, inside string) []any {
	lines := strings.Split(inside, "\n")
	inside = lines[0]
	declared := map[string]string{}
	for _, line := range lines[1:] {
		prefix, address, _ := strings.Cut(line, " ")
		declared[prefix] = address
	}
	rules := []any{}
	blocks := parser.Blocks(src)
	nested := inside == "style" || inside == "scope"
	if nested {
		blocks = parser.NestedBlocks(src)
	}
	// Imports come first and then namespaces, and a named layer can come
	// before either but not between two imports.
	imports, namespaces, layered := true, true, false
	for _, b := range blocks {
		rule := map[string]any{"selector": "", "valid": false, "text": b.Prelude}
		switch {
		case inside == "page":
			if b.Braces && isMarginRule(strings.ToLower(b.Prelude)) {
				rule["at"], rule["name"], rule["style"], rule["valid"] = "margin", strings.ToLower(b.Prelude[1:]), style.ReadStyle(b.Body).String(), true
			}
		case inside == "keyframes":
			key, ok := style.KeyframeSelector(b.Prelude)
			rule["at"], rule["key"], rule["valid"] = "keyframe", key, ok && b.Braces
			rule["style"] = style.ReadRule("@keyframes", b.Body).String()
		case b.Prelude == "" && !b.Braces:
			s := style.ReadStyle(b.Body)
			rule["nested"], rule["declarations"], rule["style"], rule["valid"] = true, styleRows(s), s.String(), len(s) > 0
		case strings.HasPrefix(b.Prelude, "@"):
			atRule(rule, b, inside)
			switch rule["at"] {
			case "@import":
				rule["valid"] = rule["valid"] == true && imports
				if rule["valid"] == true && layered {
					rule["valid"] = false
				}
			case "@namespace":
				if rule["valid"] = rule["valid"] == true && namespaces; rule["valid"] == true {
					imports = false
					declared[rule["prefix"].(string)] = rule["uri"].(string)
				}
			case "@layer":
				if rule["valid"] == true && b.Braces {
					imports, namespaces = false, false
				} else if rule["valid"] == true && len(rules) > 0 {
					last, _ := rules[len(rules)-1].(map[string]any)
					layered = layered || last["at"] == "@import"
				}
			default:
				if rule["valid"] == true {
					imports, namespaces = false, false
				}
			}
		default:
			text, ok := selector.Text(b.Prelude, declared)
			if nested {
				text, ok = selector.NestedText(b.Prelude, inside == "scope", declared)
			}
			if !ok || !b.Braces {
				break
			}
			imports, namespaces = false, false
			rule["valid"], rule["selector"] = true, text
			rule["style"], rule["body"] = splitStyle(b.Body)
			if strings.Contains(b.Body, "var(") && !strings.Contains(b.Body, "{") {
				rule["sourceStyle"] = b.Body
			}
		}
		rules = append(rules, rule)
	}
	return rules
}

// splitStyle separates the declarations that begin a style rule from the
// rest, which scripts see as rules of their own.
func splitStyle(body string) (declarations, rest string) {
	if !strings.Contains(body, "{") {
		return style.ReadStyle(body).String(), ""
	}
	blocks := parser.NestedBlocks(body)
	// What cannot be read as a rule is no rule at all, and the declarations
	// after it still belong with those before it.
	var lead strings.Builder
	for len(blocks) > 0 {
		b := blocks[0]
		if b.Prelude == "" && !b.Braces {
			lead.WriteString(b.Body)
		} else if _, ok := selector.NestedText(b.Prelude, false, nil); !b.Braces || ok || strings.HasPrefix(b.Prelude, "@") {
			break
		}
		blocks = blocks[1:]
	}
	declarations = style.ReadStyle(lead.String()).String()
	var out strings.Builder
	for _, b := range blocks {
		if b.Braces {
			out.WriteString(b.Prelude + " {" + b.Body + "}\n")
		} else {
			out.WriteString(b.Body + "\n")
		}
	}
	return declarations, out.String()
}

func styleRows(s style.Style) []any {
	rows := []any{}
	for _, d := range s {
		rows = append(rows, []any{style.PlainName(d.Name), d.Value, d.Important})
	}
	return rows
}

// atRule reads the parts of an at-rule that scripts see. One that is not
// known, or not allowed where it is, is not valid.
func atRule(rule map[string]any, b parser.Block, inside string) {
	end := strings.IndexFunc(b.Prelude[1:], func(r rune) bool { return r != '-' && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') })
	name, rest := b.Prelude, ""
	if end >= 0 {
		name, rest = b.Prelude[:end+1], strings.TrimSpace(b.Prelude[end+1:])
	}
	name = strings.ToLower(name)
	if name == "@-webkit-keyframes" {
		name = "@keyframes"
	}
	nested := inside == "style" || inside == "scope"
	rule["at"] = name
	var ok bool
	var text string
	switch name {
	case "@supports-condition":
		text, ok = style.CustomName(rest)
		ok = ok && b.Braces && len(text) > 2
		rule["name"], rule["prelude"], rule["body"] = text, "@supports-condition "+style.Identifier(text), b.Body
	case "@media", "@supports", "@container", "@scope":
		rule["prelude"], rule["body"], ok = b.Prelude, b.Body, b.Braces
		switch name {
		case "@media":
			rule["media"] = list(media.Text(rest))
			rule["prelude"] = "@media " + strings.Join(media.Text(rest), ", ")
		case "@scope":
			var start, end string
			start, end, ok = selector.ScopeText(b.Prelude)
			prelude := name
			if start != "" {
				prelude += " (" + start + ")"
			}
			if end != "" {
				prelude += " to (" + end + ")"
			}
			rule["start"], rule["end"], rule["prelude"] = start, end, prelude
		default:
			if name == "@supports" && strings.HasPrefix(rest, "at-rule(") {
				if body, tail, valid := syntax.FunctionArgs(rest[7:]); valid && strings.HasPrefix(body, "@") {
					if ident, extra := syntax.Identifier(body[1:]); ident != "" && extra == "" {
						rest = "at-rule(@" + style.Identifier(ident) + ")" + tail
					}
				}
			}
			rule["condition"], rule["prelude"] = rest, strings.TrimSpace(name+" "+rest)
			if name == "@container" {
				conditions, text := containerConditions(rest)
				if len(conditions) > 0 {
					first := conditions[0].([]any)
					rule["name"], rule["query"] = first[0], first[1]
				}
				rule["conditions"] = conditions
				rule["condition"] = text
				rule["prelude"] = "@container " + text
				ok = ok && len(conditions) > 0
			}
		}
		rule["valid"] = ok
		return
	case "@starting-style":
		rule["prelude"], rule["body"], rule["valid"] = name, b.Body, b.Braces && rest == ""
		return
	case "@layer":
		names, valid := sheet.LayerNames(rest)
		rule["names"], rule["valid"] = list(names), valid && (!b.Braces && len(names) > 0 && !nested || b.Braces && len(names) < 2)
		if b.Braces {
			rule["prelude"], rule["body"] = strings.TrimSpace(name+" "+strings.Join(names, ", ")), b.Body
		}
		return
	case "@import":
		in, valid := sheet.ReadImport(rest)
		ok = valid && !b.Braces
		rule["href"], rule["media"], rule["layer"], rule["supports"], rule["load"] = in.Address, list(in.Media), nil, nil, true
		if in.Layer != nil {
			rule["layer"] = *in.Layer
		}
		if in.Supports != nil {
			rule["supports"], rule["load"] = *in.Supports, parser.Supports(*in.Supports)
		}
	case "@namespace":
		rule["prefix"], rule["uri"], ok = sheet.ReadNamespace(rest)
		ok = ok && !b.Braces
	case "@position-try":
		text, ok = style.CustomName(rest)
		ok = ok && b.Braces && len(text) > 2
		rule["name"], rule["style"] = style.Identifier(text), style.ReadRule(name, b.Body).String()
	case "@font-face":
		ok = b.Braces && rest == ""
		rule["style"] = style.ReadRule(name, b.Body).String()
	case "@page":
		text, ok = style.PageSelector(rest)
		ok = ok && b.Braces
		decls, boxes := pageBody(b.Body)
		rule["name"], rule["style"], rule["body"] = text, style.ReadRule(name, decls).String(), boxes
	case "@keyframes":
		rule["name"], rule["written"], ok = style.KeyframesName(rest)
		ok = ok && b.Braces
		rule["body"] = b.Body
	case "@font-palette-values":
		rule["name"], ok = style.CustomName(rest)
		ok = ok && b.Braces
		rule["style"] = style.ReadRule(name, b.Body).String()
	case "@font-feature-values":
		rule["name"], ok = style.FeatureFamilies(rest)
		ok = ok && b.Braces
		blocks, display := style.ReadFeatureValues(b.Body)
		values := map[string]any{}
		for kind, list := range blocks {
			rows := []any{}
			for _, v := range list {
				numbers := []any{}
				for _, n := range v.Values {
					numbers = append(numbers, n)
				}
				rows = append(rows, []any{v.Name, numbers})
			}
			values[kind] = rows
		}
		rule["blocks"], rule["display"] = values, display
	case "@view-transition":
		ok = b.Braces && rest == ""
		if ok {
			parsed := navigationRule(parser.Declarations(b.Body))
			rule["navigation"], rule["types"], rule["none"] = parsed["navigation"], parsed["types"], parsed["none"]
		}
	case "@property":
		text, ok = style.CustomName(rest)
		ok = ok && len(text) > 2
		ds := parser.PropertyDescriptors(b.Body)
		if !b.Braces {
			text, ds, ok = parser.PropertyStatement(rest)
		}
		rule["name"], rule["syntax"], rule["inherits"], rule["initial"] = text, "*", true, nil
		for _, d := range ds {
			switch syntax, quoted := style.QuotedText(d.Value); {
			case d.Important:
				continue
			case d.Name == "syntax" && quoted && style.ValidPropertySyntax(syntax):
				rule["syntax"] = syntax
			case !b.Braces && d.Name == "syntax":
				ok = false
			case d.Name == "inherits" && (strings.EqualFold(d.Value, "true") || strings.EqualFold(d.Value, "false")):
				rule["inherits"] = !strings.EqualFold(d.Value, "false")
			case d.Name == "initial-value":
				rule["initial"] = d.Value
			}
		}
		if initial, has := rule["initial"].(string); has {
			ok = ok && !parser.Substitutes(initial) && style.CheckRegistration(parser.Registration{Syntax: rule["syntax"].(string), Initial: initial}) && (initial != "" || strings.TrimSpace(rule["syntax"].(string)) == "*")
		}
	case "@counter-style":
		text, ok = style.CounterStyleName(rest)
		ok = ok && b.Braces
		rule["name"], rule["style"] = text, style.ReadRule(name, b.Body).String()
	default:
		return
	}
	// Only a sheet can import or declare a namespace, and a style rule can
	// hold only the groups above.
	statement := name == "@import" || name == "@namespace"
	rule["misplaced"] = ok && (nested || inside != "" && statement)
	rule["valid"] = ok && rule["misplaced"] == false
}

func isMarginRule(name string) bool {
	switch name {
	case "@top-left-corner", "@top-left", "@top-center", "@top-right", "@top-right-corner",
		"@right-top", "@right-middle", "@right-bottom", "@bottom-right-corner", "@bottom-right", "@bottom-center", "@bottom-left", "@bottom-left-corner", "@left-bottom", "@left-middle", "@left-top":
		return true
	}
	return false
}

// Page descriptors can precede, separate or follow the margin rules.
func pageBody(body string) (string, string) {
	var decls, boxes strings.Builder
	for _, b := range parser.NestedBlocks(body) {
		if !b.Braces {
			decls.WriteString(b.Body)
			decls.WriteByte(';')
		} else if isMarginRule(strings.ToLower(b.Prelude)) {
			boxes.WriteString(b.Prelude + " {" + b.Body + "}\n")
		}
	}
	return decls.String(), boxes.String()
}

// Check the current link before requesting a sheet and again after the
// asynchronous fetch, when the link may have moved or changed.
func (d *dom) linkedStyle(n *html.Node, address, text string, commit bool) bool {
	href, ok := sheet.LinkedSheet(n)
	if !ok || d.root(n) != d.nodes[1] {
		return false
	}
	u := d.upgrade.Resolve(d.base, href)
	page, err := url.Parse(d.window.URL)
	if err != nil || u == nil || u.String() != address || !weburl.SameOrigin(page, u) ||
		!csp.Parse(d.window.Policies).Load(page, u, "style-src-elem", "style-src", "default-src") {
		return false
	}
	if !commit {
		return true
	}
	if d.linkedBytes+len(text) > parser.MaxBytes {
		return false
	}
	d.linkedBytes += len(text)
	if d.window.Sheets == nil {
		d.window.Sheets = make(map[string]*content.Document)
	}
	d.window.Sheets[address] = &content.Document{URL: u, Body: []byte(text)}
	d.edited[address] = text
	d.changed()
	return true
}

// Return the resolved address, availability and permission to read rules.
// A load event or href lookup shouldn't copy an entire sheet into the VM.
func (d *dom) linked(href, base string) any {
	if doc := sheet.Inline(href); doc != nil {
		return []any{strings.TrimSpace(href), true, true}
	}
	from := d.base
	if base != "" {
		from, _ = url.Parse(base)
	}
	u := d.upgrade.Resolve(from, href)
	if u == nil {
		return nil
	}
	doc := d.window.Sheets[u.String()]
	if doc == nil {
		return []any{u.String(), false, false}
	}
	return []any{u.String(), true, d.readable(doc)}
}

// readable reports whether the page's script may read a linked sheet, which
// it may not if the sheet is from another origin.
func (d *dom) readable(doc *content.Document) bool {
	page, err := url.Parse(d.window.URL)
	return err == nil && (doc.URL == nil || weburl.SameOrigin(page, doc.URL))
}

var addresses = regexp.MustCompile(`(?i)url\(\s*(?:"([^"\\]*)"|'([^'\\]*)'|([^"'()\\\s]*))\s*\)`)

// absolute resolves the addresses in the text of a sheet.
func absolute(text string, base *url.URL) string {
	return addresses.ReplaceAllStringFunc(text, func(s string) string {
		m := addresses.FindStringSubmatch(s)
		path := m[1] + m[2] + m[3]
		if at := weburl.Resolve(base, path); at != nil && path != "" && path[0] != '#' {
			return `url("` + at.String() + `")`
		}
		return s
	})
}

// inlineEdited puts the text of a linked sheet that scripts changed in the
// page, which is all that outlives them.
func (d *dom) inlineEdited(root *html.Node) {
	if len(d.edited) == 0 {
		return
	}
	for n := range root.Descendants() {
		href, ok := sheet.LinkedSheet(n)
		if !ok {
			continue
		}
		u := d.upgrade.Resolve(d.base, href)
		if u == nil {
			continue
		}
		text, ok := d.edited[u.String()]
		if !ok {
			continue
		}
		text = absolute(text, u)
		n.Data, n.DataAtom = "style", atom.Style
		n.AppendChild(&html.Node{Type: html.TextNode, Data: text})
	}
}

func navigationRule(declarations []parser.Declaration) map[string]any {
	navigation := ""
	none := false
	var types []string
	for _, d := range declarations {
		if d.Important {
			continue
		}
		switch d.Name {
		case "navigation":
			if v := strings.ToLower(d.Value); v == "auto" || v == "none" {
				navigation = v
			}
		case "types":
			if strings.EqualFold(d.Value, "none") {
				types, none = nil, true
				continue
			}
			var list []string
			for text := strings.TrimSpace(d.Value); text != ""; {
				ident, rest := syntax.Identifier(text)
				text = strings.TrimSpace(rest)
				if rest != "" && text == rest || ident == "" || syntax.WideKeyword(strings.ToLower(ident)) ||
					strings.EqualFold(ident, "default") || strings.HasPrefix(ident, "-ua-") || strings.EqualFold(ident, "none") {
					list = nil
					break
				}
				list = append(list, ident)
			}
			if len(list) > 0 {
				types, none = list, false
			}
		}
	}
	return map[string]any{"navigation": navigation, "types": list(types), "none": none}
}

func containerConditions(rest string) ([]any, string) {
	var conditions []any
	var text []string
	for _, option := range syntax.SplitTop(rest, ',') {
		name, query, ok := style.ContainerText(option)
		if !ok {
			return nil, ""
		}
		conditions = append(conditions, []any{name, query})
		if name != "" {
			name = style.Identifier(name)
		}
		text = append(text, strings.TrimSpace(name+" "+query))
	}
	return conditions, strings.Join(text, ", ")
}
