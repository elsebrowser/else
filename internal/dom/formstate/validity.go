package formstate

import (
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

// Validity lists what is wrong with a control's value, by the names scripts
// read from its validity. A control barred from validation is no candidate.
func Validity(n *html.Node, budget *int) (problems []string, candidate bool) {
	candidate = willValidate(n, budget)
	if state.Flagged(n, "custom-error") {
		problems = append(problems, "customError")
	}
	if n.Data != "input" && n.Data != "select" && n.Data != "textarea" {
		return problems, candidate
	}
	value := state.ControlValue(n)
	kind := "text"
	if n.Data == "input" {
		kind = inputType(n)
	}
	_, required := state.Attr(n, "required")
	if kind == "radio" {
		if name, _ := state.Attr(n, "name"); name == "" || checked(n) {
			return problems, candidate
		}
		for _, other := range radioGroup(n, budget) {
			if checked(other) {
				required = false
				break
			}
			if _, set := state.Attr(other, "required"); set {
				required = true
			}
		}
	}
	if required && (candidate || !TextField(n)) {
		missing := false
		switch {
		case n.Data == "select":
			missing = true
			for c := range n.Descendants() {
				if c.Data != "option" {
					continue
				}
				_, selected := state.Attr(c, "selected")
				v, has := state.Attr(c, "value")
				if selected && (!has || v != "") {
					missing = false
				}
			}
		case kind == "file":
			missing = !state.Flagged(n, "has-files")
		case kind == "checkbox":
			missing = !checked(n)
		case kind == "radio":
			missing = true
		case kind == "range" || kind == "color" || kind == "submit" || kind == "image":
		default:
			missing = value == ""
			if temporal(kind) || kind == "number" {
				_, ok := scalar(kind, value)
				missing = !ok
			}
		}
		if missing {
			problems = append(problems, "valueMissing")
		}
	}
	if value == "" || n.Data != "input" {
		return problems, candidate
	}
	values := []string{value}
	if kind == "email" {
		if _, multiple := state.Attr(n, "multiple"); multiple {
			values = strings.Split(value, ",")
		}
		for i, address := range values {
			values[i] = strings.Trim(address, " \t\r\n\f")
		}
	}
	switch kind {
	case "text", "tel", "password", "search", "url", "email":
		pattern, set := state.Attr(n, "pattern")
		if set {
			pattern = patternEscapes(pattern)
		}
		if set && validPattern(pattern) {
			if re, err := regexp.Compile("^(?:" + pattern + ")$"); err == nil {
				for _, part := range values {
					if !re.MatchString(part) {
						problems = append(problems, "patternMismatch")
						break
					}
				}
			}
		}
	}
	switch kind {
	case "email":
		for _, address := range values {
			if !emailAddress.MatchString(address) {
				problems = append(problems, "typeMismatch")
				break
			}
		}
	case "url":
		if u, err := url.Parse(strings.TrimSpace(value)); err != nil || u.Scheme == "" {
			problems = append(problems, "typeMismatch")
		}
	case "number", "range", "date", "month", "week", "time", "datetime-local":
		v, ok := scalar(kind, value)
		if !ok {
			break
		}
		attr := func(key string) (float64, bool) { raw, _ := state.Attr(n, key); return scalar(kind, raw) }
		base, _ := attr("value")
		low, hasLow := attr("min")
		high, hasHigh := attr("max")
		if hasLow {
			base = low
		}
		under, over := hasLow && v < low, hasHigh && v > high
		if kind == "time" && hasLow && hasHigh && high < low {
			under, over = under && over, under && over
		}
		if under {
			problems = append(problems, "rangeUnderflow")
		}
		if over {
			problems = append(problems, "rangeOverflow")
		}
		step := 1.0
		if kind == "time" || kind == "datetime-local" {
			step = 60
		}
		if raw, _ := state.Attr(n, "step"); syntax.ASCIILower(raw) == "any" {
			break
		} else if s, err := cssvalue.Number(raw); err == nil && s > 0 {
			step = s
		}
		if steps := (v - base) / step; math.Abs(steps-math.Round(steps)) > 1e-9 {
			problems = append(problems, "stepMismatch")
		}
	}
	return problems, candidate
}

// Controls barred from validation still expose their validity flags.
func willValidate(n *html.Node, budget *int) bool {
	switch n.Data {
	case "input", "textarea":
		kind := inputType(n)
		if kind == "hidden" || kind == "reset" || kind == "button" {
			return false
		}
		if _, readonly := state.Attr(n, "readonly"); readonly {
			return false
		}
	case "select":
	case "button":
		if _, readonly := state.Attr(n, "readonly"); readonly {
			return false
		}
		kind, _ := state.Attr(n, "type")
		if kind = syntax.ASCIILower(kind); kind == "button" || kind == "reset" {
			return false
		}
	default:
		return false
	}
	if disabled, _ := disabledControl(n, budget); disabled {
		return false
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Data == "datalist" {
			return false
		}
	}
	return true
}

const domainLabel = "[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?"

var emailAddress = regexp.MustCompile("^[a-zA-Z0-9.!#$%&'*+/=?^_\x60{|}~-]+@" + domainLabel + "(?:[.]" + domainLabel + ")*$")

// Translate ECMAScript character escapes to the corresponding RE2 escapes.
// Consume backslash pairs together so a literal backslash stays literal.
var patternEscape = regexp.MustCompile(`\\(?:u[0-9a-fA-F]{4}|u\{[0-9a-fA-F]+\}|c[a-zA-Z]|.)`)

func patternEscapes(s string) string {
	return patternEscape.ReplaceAllStringFunc(s, func(match string) string {
		switch {
		case len(match) == 3 && match[1] == 'c':
			return `\x{` + strconv.FormatInt(int64(match[2]&31), 16) + "}"
		case len(match) > 2 && match[1] == 'u':
			return `\x{` + strings.Trim(match[2:], "{}") + "}"
		}
		return match
	})
}

// Validate before wrapping the pattern so an unmatched parenthesis cannot
// close the group. HTML patterns also reserve unescaped punctuation in sets.
func validPattern(pattern string) bool {
	inSet, escaped := false, false
	for _, ch := range pattern {
		switch {
		case escaped:
			escaped = false
		case ch == '\\':
			escaped = true
		case ch == '[':
			inSet = true
		case ch == ']':
			inSet = false
		case inSet && strings.ContainsRune("(){}/|", ch):
			return false
		}
	}
	_, err := regexp.Compile(pattern)
	return err == nil
}

func temporal(kind string) bool {
	switch kind {
	case "date", "month", "week", "time", "datetime-local":
		return true
	}
	return false
}

var clockValue = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9](:[0-5][0-9]([.][0-9]{1,3})?)?$`)

// scalar converts an input or bound into units of its step, relative to
// January 1970 (ISO week 1 for week inputs). Local date-times have no zone.
func scalar(kind, raw string) (float64, bool) {
	if !temporal(kind) {
		v, err := cssvalue.Number(raw)
		return v, err == nil && !strings.HasPrefix(raw, "+") && !strings.HasSuffix(raw, ".") && strings.TrimSpace(raw) == raw
	}
	if kind == "time" {
		if !clockValue.MatchString(raw) {
			return 0, false
		}
		h, _ := strconv.Atoi(raw[:2])
		m, _ := strconv.Atoi(raw[3:5])
		var seconds float64
		if len(raw) > 5 {
			seconds, _ = strconv.ParseFloat(raw[6:], 64)
		}
		return float64(h*3600+m*60) + seconds, true
	}
	if kind == "datetime-local" {
		i := strings.IndexAny(raw, "T ")
		if i < 0 {
			return 0, false
		}
		date, ok := scalar("date", raw[:i])
		clock, valid := scalar("time", raw[i+1:])
		return date*86400 + clock, ok && valid
	}
	year, rest, _ := strings.Cut(raw, "-")
	y, err := strconv.Atoi(year)
	if err != nil || len(year) < 4 || year[0] == '+' || y <= 0 {
		return 0, false
	}
	if kind == "week" {
		if len(rest) != 3 || rest[0] != 'W' || rest[1] == '+' {
			return 0, false
		}
		w, err := strconv.Atoi(rest[1:])
		_, last := time.Date(y, 12, 28, 0, 0, 0, 0, time.UTC).ISOWeek()
		if err != nil || w < 1 || w > last {
			return 0, false
		}
		jan4 := time.Date(y, 1, 4, 0, 0, 0, 0, time.UTC)
		monday := jan4.Unix()/86400 - int64((jan4.Weekday()+6)%7)
		return float64((monday+3)/7) + float64(w-1), true
	}
	month, day, hasDay := strings.Cut(rest, "-")
	m, err := strconv.Atoi(month)
	if len(month) != 2 || month[0] == '+' || err != nil || m < 1 || m > 12 {
		return 0, false
	}
	if kind == "month" {
		return float64(y-1970)*12 + float64(m-1), !hasDay
	}
	d, err := strconv.Atoi(day)
	if len(day) != 2 || day[0] == '+' || err != nil || d < 1 {
		return 0, false
	}
	date := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	return float64(date.Unix() / 86400), date.Day() == d
}

// ranged reports whether a control has a range limit, and whether its
// value is within it.
func ranged(n *html.Node, budget *int) (in, limited bool) {
	if n.Data != "input" {
		return false, false
	}
	switch inputType(n) {
	case "number", "range", "date", "month", "week", "time", "datetime-local":
	default:
		return false, false
	}
	low, _ := state.Attr(n, "min")
	high, _ := state.Attr(n, "max")
	problems, candidate := Validity(n, budget)
	if !candidate || low == "" && high == "" {
		return false, false
	}
	for _, p := range problems {
		if p == "rangeUnderflow" || p == "rangeOverflow" {
			return false, true
		}
	}
	return true, true
}

// valid reports whether :valid or :invalid can match, and which does. A
// form or fieldset is invalid when a control inside it is.
func valid(n *html.Node, budget *int) (ok, candidate bool) {
	if n.Data == "form" || n.Data == "fieldset" {
		for c := range n.Descendants() {
			if *budget--; *budget < 0 {
				break
			}
			if c.Type != html.ElementNode || c.Data == "fieldset" {
				continue
			}
			if problems, candidate := Validity(c, budget); candidate && len(problems) > 0 {
				return false, true
			}
		}
		return true, true
	}
	problems, candidate := Validity(n, budget)
	return len(problems) == 0, candidate
}
