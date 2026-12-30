package style

import (
	"slices"
	"strings"
)

func (image TransitionImage) matches(filters string) bool {
	if filters == "" {
		return true
	}
	classes := strings.Fields(image.Classes)
	for class := range strings.SplitSeq(filters, "\x00") {
		if !slices.Contains(classes, class) {
			return false
		}
	}
	return true
}

// The static pseudo-element rules also apply outside an active transition.
// Captured values and animations only exist while the group has images.
func transitionDefaults(part string, image TransitionImage, add func(string, string)) {
	kind, name, _ := strings.Cut(part, "(")
	paired := image.Old && image.New
	add("position", "absolute")
	switch kind {
	case "::view-transition":
		add("inset", "0px")
	case "::view-transition-group":
		add("top", "0px")
		add("left", "0px")
		add("animation-duration", "0.25s")
		add("animation-fill-mode", "both")
		add("mix-blend-mode", image.MixBlendMode)
		add("text-orientation", image.TextOrientation)
		add("color-scheme", image.ColorScheme)
		if paired {
			add("animation-name", "-ua-view-transition-group-anim-"+strings.TrimSuffix(name, ")"))
		}
	case "::view-transition-group-children":
		add("inset", "0px")
		if image.ClipX {
			add("overflow-x", "clip")
		}
		if image.ClipY {
			add("overflow-y", "clip")
		}
	case "::view-transition-image-pair":
		add("inset", "0px")
		if paired {
			add("isolation", "isolate")
		}
	case "::view-transition-old", "::view-transition-new":
		add("inset-block-start", "0px")
		add("inline-size", "100%")
		add("block-size", "auto")
		animation := ""
		if kind == "::view-transition-old" && image.Old {
			animation = "-ua-view-transition-fade-out"
		}
		if kind == "::view-transition-new" && image.New {
			animation = "-ua-view-transition-fade-in"
		}
		if paired {
			animation += ", -ua-mix-blend-mode-plus-lighter"
		}
		add("animation-name", animation)
	}
	if kind == "::view-transition-image-pair" || kind == "::view-transition-old" || kind == "::view-transition-new" {
		for _, property := range []string{"duration", "fill-mode", "delay", "direction", "iteration-count", "timing-function", "play-state"} {
			add("animation-"+property, "inherit")
		}
	}
}
