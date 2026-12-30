package style

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

// A contentItem is text, or the address of a picture.
type contentItem struct {
	text, picture string
	density       float64
}

// generated reads the value of content for a pseudo-element of n. Text that is
// next to other text joins it. Any attr() is a string by now.
func (a *resolver) generated(n *html.Node, flow *Computed, value string, budget int) ([]contentItem, bool) {
	quotes := flow.Quotes
	var items []contentItem
	value = Closed(value) // a sheet can end inside a string
	add := func(text string) bool {
		if budget -= len(text); budget < 0 {
			return false
		}
		if last := len(items) - 1; last >= 0 && items[last].picture == "" {
			items[last].text += text
		} else if text != "" {
			items = append(items, contentItem{text: text})
		}
		return true
	}
	if value == "" || value[0] == '/' {
		return nil, false
	}
	for value != "" && value[0] != '/' { // which precedes what a screen reader says instead
		if value[0] == '"' || value[0] == '\'' {
			text, tail, ok := syntax.Quoted(value)
			if !ok || !add(text) {
				return nil, false
			}
			value = strings.TrimSpace(tail)
			continue
		}
		name, tail := syntax.IdentPrefix(value)
		name = syntax.ASCIILower(name)
		if strings.HasPrefix(tail, "(") {
			args, rest, ok := syntax.FunctionArgs(tail)
			text := ""
			switch name {
			case "counter", "counters":
				if ok {
					text, ok = a.counterText(args, name == "counters", n, flow)
				}
				ok = ok && add(text)
			case "image-set", "-webkit-image-set":
				_, chosen, valid := imageSet(name+"("+args+")", flow)
				ok = valid
				if chosen.Src != "" {
					items = append(items, contentItem{picture: chosen.Src, density: chosen.Density})
				}
			case "url":
				if text, ok = syntax.Address("url(" + args + ")"); ok && text != "" {
					items = append(items, contentItem{picture: text})
				}
			default:
				ok = false
			}
			if !ok {
				return nil, false
			}
			value = strings.TrimSpace(rest)
			continue
		}
		mark, ok := a.quote(n, quotes, name)
		if !ok || !add(mark) {
			return nil, false
		}
		value = strings.TrimSpace(tail)
	}
	return items, true
}

// quote returns the mark for open-quote or close-quote, or no text for those
// that only change the depth.
func (a *resolver) quote(n *html.Node, quotes, name string) (string, bool) {
	name, silent := strings.CutPrefix(name, "no-")
	side := 0
	switch name {
	case "open-quote":
	case "close-quote":
		if a.quoted == 0 {
			return "", true
		}
		a.quoted--
		side = 1
	default:
		return "", false
	}
	depth := a.quoted
	if side == 0 {
		a.quoted++
	}
	if silent || syntax.ASCIILower(quotes) == "none" {
		return "", true
	}
	pairs, ok := quotePairs(quotes)
	if !ok {
		pairs = languageQuotes(state.Language(state.TreeParent(n), &a.budget))
	}
	return pairs[min(depth, len(pairs)-1)][side], true
}

// quotePairs reads the strings of the quotes property.
func quotePairs(value string) ([][2]string, bool) {
	var pairs [][2]string
	for value = strings.TrimSpace(value); value != ""; {
		var pair [2]string
		for i := range pair {
			if value == "" || value[0] != '"' && value[0] != '\'' {
				return nil, false
			}
			text, tail, ok := syntax.Quoted(value)
			if !ok {
				return nil, false
			}
			pair[i], value = text, strings.TrimSpace(tail)
		}
		pairs = append(pairs, pair)
	}
	return pairs, pairs != nil
}

// languageQuotes returns the usual marks of a language, from the CLDR.
func languageQuotes(tag string) [][2]string {
	primary, rest, _ := strings.Cut(syntax.ASCIILower(tag), "-")
	subtag, _, _ := strings.Cut(rest, "-")
	if primary == "fr" && subtag == "ch" {
		return [][2]string{{"«", "»"}, {"‹", "›"}}
	}
	if primary == "zh" && (subtag == "hant" || subtag == "tw" || subtag == "hk" || subtag == "mo") {
		primary = "ja"
	}
	switch primary {
	case "am", "fa":
		return [][2]string{{"«", "»"}, {"‹", "›"}}
	case "ar":
		return [][2]string{{"”", "“"}, {"’", "‘"}}
	case "nl":
		return [][2]string{{"‘", "’"}}
	case "hu":
		return [][2]string{{"„", "”"}, {"»", "«"}}
	case "de", "cs", "sk", "sl", "bg", "lt", "is", "et", "ka":
		return [][2]string{{"„", "“"}, {"‚", "‘"}}
	case "fr", "it", "es", "pt", "ca", "el", "nb", "nn", "no", "sq", "hy", "be", "ru", "uk":
		switch primary {
		case "ru", "uk", "be":
			return [][2]string{{"«", "»"}, {"„", "“"}}
		case "nb", "nn", "no":
			return [][2]string{{"«", "»"}, {"‘", "’"}}
		case "fr", "hy":
			return [][2]string{{"«", "»"}}
		}
		return [][2]string{{"«", "»"}, {"“", "”"}}
	case "ja":
		return [][2]string{{"「", "」"}, {"『", "』"}}
	case "pl", "ro", "hr", "sr":
		return [][2]string{{"„", "”"}, {"«", "»"}}
	case "sv", "fi", "he":
		return [][2]string{{"”", "”"}, {"’", "’"}}
	}
	return [][2]string{{"“", "”"}, {"‘", "’"}}
}
