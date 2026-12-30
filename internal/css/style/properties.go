package style

import (
	"slices"
	"sync"

	"github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/property"
	"github.com/elsebrowser/else/internal/css/style/anchor"
	anim "github.com/elsebrowser/else/internal/css/style/animation"
	counters "github.com/elsebrowser/else/internal/css/style/counter"
	"github.com/elsebrowser/else/internal/css/style/grid"
	short "github.com/elsebrowser/else/internal/css/style/shorthand"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/lib/memo"
)

var properties map[string]property.Definition
var descriptorGrammars map[string]*grammar.Rule

// Some readers look up properties themselves, so bind them in init.
func init() {
	properties, descriptorGrammars = property.New(property.Readers{
		ImageSet:          func(text string) (string, bool) { v, _, ok := imageSet(text, nil); return v, ok },
		PredefinedCounter: func(name string) bool { return counters.Predefined(name) != nil },
		LinearEasing:      anim.SpecifiedLinearEasing,
		RangeOffsets:      short.RangeOffsets,
		PositionArea:      anchor.Specified,
		GridAreas:         grid.TidyAreas,
		ClipPath:          readShape.ClipPath,
		PositionFallbacks: tidyFallbacks,
		MotionPath:        tidyMotionPath,
		Outside:           readShape.Outside,
		TextBox:           short.TidyTextBox,
		GridTracks:        grid.TidyTracks,
		PositionTry:       tidyTry,
		Shorthand:         tidyShorthand,
	})
	shorthands, shorthandNames = short.New(short.Readers{
		Properties: properties, Standard: standardValue, Specified: Specified, MotionPath: tidyMotionPath, Fallbacks: tidyFallbacks,
	})
	recorded = recordedNames()
}

// Keep handlers that need Computed here so property stays independent of style.
var computations = [...]func(*Computed, string) string{
	property.ComputeAdjust:         computedAdjust,
	property.ComputeAlpha:          computedAlpha,
	property.ComputeArea:           computedArea,
	property.ComputeBlockStep:      func(c *Computed, v string) string { return lengthOr(c.BlockStep, v) },
	property.ComputeCaret:          computedCaret,
	property.ComputeClipPath:       computedClipPath,
	property.ComputeColour:         computedColour,
	property.ComputeColumnHeight:   computedColumnHeight,
	property.ComputeColumnWidth:    computedColumnWidth,
	property.ComputeContain:        computedContain,
	property.ComputeEasing:         computedEasing,
	property.ComputeFilter:         computedFilter,
	property.ComputeFloat:          computedFloat,
	property.ComputeImage:          computedImage,
	property.ComputeIntrinsic:      computedIntrinsic,
	property.ComputeLanes:          computedLanes,
	property.ComputeMaskPosition:   computedMaskPosition,
	property.ComputeMotionPath:     computedMotionPath,
	property.ComputeMotionPosition: computedMotionPosition,
	property.ComputeMotionRotation: computedMotionRotation,
	property.ComputeOutside:        computedOutside,
	property.ComputeScrollPadding:  computedScrollPadding,
	property.ComputeSettings:       computedSettings,
	property.ComputeShadow:         computedShadow,
	property.ComputeShapeThreshold: func(c *Computed, _ string) string { return cssvalue.FormatNumber(c.ShapeThreshold) },
	property.ComputeStretch:        computedStretch,
	property.ComputeTimes:          computedTimes,
	property.ComputeFlowPlace:      flowPlace,
	property.ComputeLineText:       lineText,
}

// computedEasing writes each easing of a list as it is used: a linear() with
// every stop's place worked out, and the sums in a curve or a count of steps
// worked out and brought within what they can be.
func computedEasing(c *Computed, value string) string {
	if c == nil {
		return anim.UsedEasing(value, false, 0)
	}
	return anim.UsedEasing(value, false, c.Size)
}

var shorthands []short.Property
var shorthandNames map[string]*short.Property

// longhands splits a value in its standard form into the properties that it
// sets. It fails for a property that is not a shorthand, and for a value that
// is not known yet.
func longhands(name, value string) ([]parser.Declaration, bool) {
	s := shorthandNames[name]
	if s == nil || undetermined(value) {
		return nil, false
	}
	if len(value) > 256 {
		return s.Longhands(value)
	}
	// Reading one property of an element's style splits every shorthand that
	// was set on it, so the same few come up again and again.
	key := [2]string{name, value}
	parted.Lock()
	list, ok := parted.lists[key]
	parted.Unlock()
	if !ok {
		list, _ = s.Longhands(value)
		parted.Lock()
		parted.lists.Put(key, list, 4096)
		parted.Unlock()
	}
	return slices.Clone(list), list != nil // callers mark theirs as important
}

var parted struct {
	sync.Mutex
	lists memo.Cache[[2]string, []parser.Declaration] // nil for a value that is not valid
}

// tidyShorthand writes a valid value as its properties would be.
func tidyShorthand(name string) func(string) string {
	return func(text string) string {
		s := shorthandNames[name]
		t, ok := syntax.Tokens(text)
		if !ok {
			return text
		}
		if v, ok := s.Split(t); ok {
			if short := s.Join(v, false); short != "" {
				return short
			}
		}
		return text
	}
}
