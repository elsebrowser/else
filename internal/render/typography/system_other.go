//go:build !darwin

package typography

import "golang.org/x/image/font"

func withFallback(face font.Face, _ float64) font.Face { return face }

func SystemFont(family string, italic bool) *WebFont { return nil }

func SystemFile(path string) []byte { return nil }

func LocalFamily(family string) (regular, bold *WebFont) { return nil, nil }

func scriptFont(s Style, r rune) *WebFont { return nil }
