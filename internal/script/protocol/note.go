package protocol

import (
	"slices"
	"strings"
	"unicode"
)

// Ready is what a supervised worker sends first, as a line with a JSON string.
// macOS can take a second to start a program that it hasn't run before, and
// that isn't the time of the page's scripts.
const Ready = "ready"

// Note is something for a page's developer: an error in a script, or what one
// wrote to its console. The supervised worker sends it as a line with a JSON
// string on its own, ahead of a reply.
type Note struct{ Level, Text string }

// MaxNote is the longest text of a note in bytes, and MaxNotes the most that
// one worker sends.
const (
	MaxNote  = 2000
	MaxNotes = 500
)

var levels = []string{"error", "warn", "info", "log", "debug"}

func (n Note) String() string {
	return n.Level + " " + strings.ToValidUTF8(n.Text[:min(len(n.Text), MaxNote)], "")
}

// ParseNote reads what String wrote. It can be from an untrusted process.
func ParseNote(s string) (Note, bool) {
	level, text, ok := strings.Cut(s, " ")
	if !ok || !slices.Contains(levels, level) || len(text) > MaxNote {
		return Note{}, false
	}
	return Note{level, Printable(text)}, true
}

// Printable is text without characters that would hide or reorder others.
func Printable(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(text, "\uFFFD"))
}
