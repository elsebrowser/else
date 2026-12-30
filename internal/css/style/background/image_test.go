package background

import "testing"

func TestLinkedImageSet(t *testing.T) {
	for value, want := range map[string]string{
		`url("a.png")`: "a.png",
		`image-set(url(a.png) 2x, url(b.png) min(96dpi, 3x))`:       "b.png",
		`image-set(url("a.png") 1x, url("b.png") 2x)`:               "a.png",
		`image-set(url(b.png)2x,url(a.png)1x,url(c.png)3x)`:         "a.png",
		`image-set("b.png" 2x, "c.png" 3x)`:                         "b.png",
		`-webkit-image-set(url(a.png) type("image/png"))`:           "a.png",
		`image-set(linear-gradient(red, blue) 1x, url(a.png) 2x)`:   "",
		`image-set(url(a.png) 1x`:                                   "",
		`image-set(url(a.png),url(b.png) -1x)`:                      "",
		`image-set(url(a.png) 0.5x,url(b.png) 2x,url(c.png) 1.5x)`:  "c.png",
		`image-set(url(a.png) type("image/unknown"),url(b.png) 2x)`: "b.png",
		`image-set(url(a.png) calc(-1 * 1x))`:                       "",
		`"text"`:                                                    "",
	} {
		if got := Linked(value); got != want {
			t.Errorf("Linked(%s) = %q, want %q", value, got, want)
		}
	}
}
