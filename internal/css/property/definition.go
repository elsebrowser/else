// Package property defines CSS property metadata and value grammars.
package property

import (
	g "github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

// Interpolation selects the special handling for a property's animated values.
type Interpolation uint8

const (
	InterpolateNormally Interpolation = iota
	InterpolateInteger
	InterpolateLayers
	InterpolateEdges
	InterpolateDiscrete
	InterpolateNonnegative
)

// A Definition with an initial value is read back from its declarations when
// the computed style alone loses part of what the author wrote. A shorthand
// uses that initial value for omitted parts unless First says otherwise.
type Definition struct {
	Ink           bool // retain the declaration to distinguish currentcolor from an explicit colour
	Interpolation Interpolation
	Rule          *g.Rule
	Numbers       cssvalue.Numeric
	Initial       string
	SVGInitial    string // SVGLine keeps these values separately from declared text
	First         string
	Inherited     bool
	Independent   bool // changing this alone can skip restyling descendants
	Unlisted      bool // omitted from computed style enumeration
	Specified     func(string) string
	Computed      Computation
	Unsupported   []string // values accepted by CSSOM only
}

// Computation selects how style serializes a value that needs the computed element.
type Computation uint8

const (
	AsDeclared Computation = iota
	ComputeAdjust
	ComputeAlpha
	ComputeArea
	ComputeBlockStep
	ComputeCaret
	ComputeClipPath
	ComputeColour
	ComputeColumnHeight
	ComputeColumnWidth
	ComputeContain
	ComputeEasing
	ComputeFilter
	ComputeFloat
	ComputeImage
	ComputeIntrinsic
	ComputeLanes
	ComputeMaskPosition
	ComputeMotionPath
	ComputeMotionPosition
	ComputeMotionRotation
	ComputeOutside
	ComputeScrollPadding
	ComputeSettings
	ComputeShadow
	ComputeShapeThreshold
	ComputeStretch
	ComputeTimes
	ComputeFlowPlace
	ComputeLineText
)

// Readers let the registry reuse style's parsers for values that also need
// document or layout logic. They are bound once when building the rules.
type Readers struct {
	ImageSet          func(string) (string, bool)
	PredefinedCounter func(string) bool
	LinearEasing      func(syntax.Token) (string, bool)
	RangeOffsets      func(string, string) string
	Shorthand         func(string) func(string) string

	PositionArea      func(string) string
	PositionFallbacks func(string) string
	PositionTry       func(string) string
	GridAreas         func(string) string
	GridTracks        func(string) string
	ClipPath          func(string) string
	MotionPath        func(string) string
	Outside           func(string) string
	TextBox           func(string) string
}
