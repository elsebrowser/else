package parser

import (
	"regexp"
	"strconv"
	"strings"
)

var barePerspective = regexp.MustCompile(`(?i)\bperspective\(\s*\+?([0-9.]+(?:e[+-]?[0-9]+)?)\s*\)`)

// OldValue returns a value written for a property's old name as its present
// name takes it. A perspective was once a number of pixels.
func OldValue(name, value string) string {
	switch name {
	case "-webkit-transform":
		if len(value) > len("perspective(") {
			return barePerspective.ReplaceAllString(value, "perspective(${1}px)")
		}
	case "-webkit-perspective":
		if v, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil && v >= 0 && strings.Trim(value, " +0123456789.eE-") == "" {
			return strings.TrimSpace(value) + "px"
		}
	}
	return value
}

// OldNames are other names for the same property.
var OldNames = map[string]string{
	"-webkit-align-content":    "align-content",
	"-webkit-align-items":      "align-items",
	"-webkit-align-self":       "align-self",
	"-webkit-flex":             "flex",
	"-webkit-flex-basis":       "flex-basis",
	"-webkit-flex-direction":   "flex-direction",
	"-webkit-flex-flow":        "flex-flow",
	"-webkit-flex-grow":        "flex-grow",
	"-webkit-flex-shrink":      "flex-shrink",
	"-webkit-flex-wrap":        "flex-wrap",
	"-webkit-justify-content":  "justify-content",
	"-webkit-text-orientation": "text-orientation",
	"-webkit-order":            "order",

	"font-stretch": "font-width", "grid-gap": "gap", "grid-row-gap": "row-gap", "grid-column-gap": "column-gap", "word-wrap": "overflow-wrap",
	"-webkit-transform": "transform", "-webkit-transform-origin": "transform-origin", "-webkit-border-radius": "border-radius",
	"-webkit-box-shadow": "box-shadow", "-webkit-transition": "transition", "-webkit-animation": "animation", "-webkit-filter": "filter",
	"-webkit-background-clip": "background-clip", "-webkit-background-origin": "background-origin", "-webkit-background-size": "background-size",
	"-webkit-appearance": "appearance", "-webkit-perspective": "perspective", "-webkit-backface-visibility": "backface-visibility", "-webkit-transform-style": "transform-style",
	"-webkit-mask": "mask", "-webkit-mask-image": "mask-image", "-webkit-mask-position": "mask-position", "-webkit-mask-size": "mask-size", "-webkit-mask-repeat": "mask-repeat", "-webkit-mask-origin": "mask-origin", "-webkit-mask-clip": "mask-clip",
	"-webkit-box-sizing": "box-sizing", "-webkit-clip-path": "clip-path", "-webkit-perspective-origin": "perspective-origin",
	"-webkit-columns": "columns", "-webkit-column-width": "column-width", "-webkit-column-count": "column-count", "-webkit-column-gap": "column-gap",
	"-webkit-column-rule": "column-rule", "-webkit-font-feature-settings": "font-feature-settings", "-webkit-print-color-adjust": "print-color-adjust", "color-adjust": "print-color-adjust",
	"-webkit-text-emphasis": "text-emphasis", "-webkit-text-emphasis-color": "text-emphasis-color", "-webkit-text-emphasis-style": "text-emphasis-style", "-webkit-text-emphasis-position": "text-emphasis-position",
	"-webkit-opacity": "opacity", "-webkit-shape-outside": "shape-outside", "-webkit-shape-margin": "shape-margin",
	"-webkit-border-top-left-radius": "border-top-left-radius", "-webkit-border-top-right-radius": "border-top-right-radius",
	"-webkit-border-bottom-right-radius": "border-bottom-right-radius", "-webkit-border-bottom-left-radius": "border-bottom-left-radius",
	"-webkit-logical-width": "inline-size", "-webkit-min-logical-width": "min-inline-size", "-webkit-max-logical-width": "max-inline-size",
	"-webkit-logical-height": "block-size", "-webkit-min-logical-height": "min-block-size", "-webkit-max-logical-height": "max-block-size",
}

// The sides of a box had names of their own before they were standard.
func init() {
	for old, side := range map[string]string{"start": "inline-start", "end": "inline-end", "before": "block-start", "after": "block-end"} {
		OldNames["-webkit-margin-"+old] = "margin-" + side
		OldNames["-webkit-padding-"+old] = "padding-" + side
		for _, part := range []string{"", "-width", "-style", "-color"} {
			OldNames["-webkit-border-"+old+part] = "border-" + side + part
		}
	}
}
