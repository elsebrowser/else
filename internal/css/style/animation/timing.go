package animation

import (
	"math"
	"strings"

	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

// Seconds resolves a CSS time, including calculated durations.
func Seconds(s string) float64 {
	// A time can be worked out from a calculation.
	if strings.Contains(s, "(") {
		if text, ok := cssvalue.ResolveNumbers(s, nil, cssvalue.Numeric{}); ok {
			s = text
		}
	}
	v, unit, _ := cssvalue.Dimension(s)
	if unit == "ms" {
		v /= 1000
	}
	return v
}

// Timing records the active interval of a transition, in seconds.
type Timing struct {
	Begin, Duration, Delay float64
	Easing                 string
	shortened              float64
}

// Start shortens a reversal in proportion to the distance already travelled.
// Positive delays are independent of that distance.
func (t *Timing) Start(now float64, reversed *Timing) {
	t.shortened = 1
	if reversed != nil {
		eased := reversed.Progress(now)
		t.shortened = max(0, min(1, math.Abs(eased*reversed.shortened+1-reversed.shortened)))
		t.Duration *= t.shortened
		if t.Delay < 0 {
			t.Delay *= t.shortened
		}
	}
	t.Begin = now + t.Delay
}

func (t Timing) Progress(now float64) float64 {
	if now < t.Begin {
		return 0
	}
	at := 1.0
	if t.Duration > 0 {
		at = min(1, (now-t.Begin)/t.Duration)
	}
	return Ease(t.Easing, at)
}

func (t Timing) Ended(now float64) bool { return now >= t.Begin+t.Duration }

// A page is seen at rest once its short animations are over.
const RestSeconds = 60

// underway is how long an endless animation has run in a page at rest. A page
// is never seen at the very instant that one starts, which can look unlike all
// that follows.
const underway = 0.002

// Settled returns the time in an animation, once its delay is over, that a page
// at rest shows.
func Settled(value func(string) string) float64 {
	turns := Repeats(value)
	length, delay := Seconds(value("animation-duration")), Seconds(value("animation-delay"))
	end := length * turns
	switch {
	case value("animation-play-state") == "paused":
	case math.IsInf(turns, 1):
		return max(-delay, 0) + underway
	case delay+end <= RestSeconds:
		return end
	}
	return -delay
}

// Repeats returns how many times an animation runs. One that takes no time is
// over after the first.
func Repeats(value func(string) string) float64 {
	turns, err := cssvalue.Number(value("animation-iteration-count"))
	if err != nil {
		turns = math.Inf(1)
	}
	if math.IsInf(turns, 1) && Seconds(value("animation-duration")) == 0 {
		turns = 1
	}
	return turns
}

// Progress returns how far along an animation is at a time, from 0 to 1, if it
// changes the element, and whether it has yet to begin.
func Progress(value func(string) string, now float64) (at float64, before, shown bool) {
	fill, direction := value("animation-fill-mode"), value("animation-direction")
	turns, length := Repeats(value), Seconds(value("animation-duration"))
	end := length * turns
	cycle := 0.0
	switch {
	case now < 0:
		if before = true; fill != "backwards" && fill != "both" {
			return 0, true, false
		}
	case now >= end:
		if fill != "forwards" && fill != "both" {
			return 0, false, false
		}
		if turns > 0 {
			cycle = math.Ceil(turns) - 1
			at = turns - cycle
		}
	default:
		cycle = math.Floor(now / length)
		at = now/length - cycle
	}
	odd := math.Mod(cycle, 2) == 1
	if direction == "reverse" || direction == "alternate" && odd || direction == "alternate-reverse" && !odd {
		at = 1 - at
	}
	return at, before, true
}
