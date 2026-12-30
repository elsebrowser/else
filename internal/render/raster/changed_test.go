package raster

import (
	"image"
	"image/color"
	"reflect"
	"testing"

	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/typography"
)

// Every field of a command has to be compared, or a change to it would leave
// old pixels on the page.
func TestChangedComparesEveryField(t *testing.T) {
	var fill func(v reflect.Value) bool
	fill = func(v reflect.Value) bool {
		switch v.Kind() {
		case reflect.Bool:
			v.SetBool(true)
		case reflect.String:
			v.SetString("x")
		case reflect.Int, reflect.Int32:
			v.SetInt(3)
		case reflect.Uint8:
			v.SetUint(3)
		case reflect.Float64:
			v.SetFloat(3)
		case reflect.Pointer:
			v.Set(reflect.New(v.Type().Elem()))
		case reflect.Slice:
			v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		case reflect.Array:
			return fill(v.Index(0))
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Field(i).CanSet() && fill(v.Field(i)) {
					return true
				}
			}
			return false
		case reflect.Interface:
			v.Set(reflect.ValueOf(image.NewRGBA(image.Rect(0, 0, 1, 1))))
		default:
			return false
		}
		return true
	}
	kind := reflect.TypeFor[paint.Command]()
	for i := range kind.NumField() {
		var a, b paint.Command
		if !fill(reflect.ValueOf(&b).Elem().Field(i)) {
			t.Fatalf("cannot fill in %s", kind.Field(i).Name)
		}
		c := comparison{same: map[[2]*paint.Group]bool{}}
		if c.equal(&a, &b) {
			t.Errorf("a change of %s is missed", kind.Field(i).Name)
		}
	}
}

func TestCompareTextStylesAcrossFrames(t *testing.T) {
	a := paint.Command{Text: "word", Style: &typography.Style{Size: 16}}
	b := paint.Command{Text: "word", Style: &typography.Style{Size: 16}}
	var c comparison
	if !c.equal(&a, &b) {
		t.Fatal("equal styles at different addresses caused a repaint")
	}
	b.Style.Bold = true
	if c.equal(&a, &b) {
		t.Fatal("font weight change went unnoticed")
	}
}

func TestChangedAreas(t *testing.T) {
	page := image.Rect(0, 0, 400, 400)
	ink := color.RGBA{A: 255}
	at := func(x int) paint.Command {
		return paint.Command{Bounds: image.Rect(x, 100, x+20, 120), Colour: ink}
	}
	list := func(c ...paint.Command) *paint.List {
		return &paint.List{Zoom: 1, Bounds: page, Commands: append([]paint.Command{{Bounds: page, Colour: ink}}, c...)}
	}
	if got := Changed(list(at(10), at(50)), list(at(10), at(50))); got != nil {
		t.Errorf("the same page changed in %v", got)
	}
	got := Changed(list(at(10), at(100), at(200)), list(at(12), at(100), at(200)))
	if len(got) != 1 || got[0] != image.Rect(10, 100, 32, 120) {
		t.Errorf("moving a box changed %v", got)
	}
	if got := Changed(list(at(10), at(200)), list(at(200))); len(got) != 1 || got[0] != image.Rect(10, 100, 30, 120) {
		t.Errorf("taking a box away changed %v", got)
	}
	// Moving a decoration leaves all the intervening commands in place.
	got = Changed(list(at(10), at(100), at(200)), list(at(100), at(200), at(300)))
	if len(got) != 2 || got[0] != at(10).Bounds || got[1] != at(300).Bounds {
		t.Errorf("moving a decoration changed %v", got)
	}
	// A blur behind another box spreads the change over all of it.
	glass := paint.Command{Bounds: image.Rect(0, 90, 300, 200), Backdrop: &paint.Backdrop{Filters: []paint.Filter{{Blur: 9}}}}
	if got := Changed(list(at(10), glass), list(at(12), glass)); len(got) != 1 || got[0] != glass.Bounds {
		t.Errorf("a change behind a blur changed %v", got)
	}
	blurred := at(10)
	blurred.Group = &paint.Group{Alpha: 1, Filters: []paint.Filter{{Blur: 5}}}
	if got := Changed(list(at(10)), list(blurred)); len(got) != 1 || !image.Rect(-5, 85, 45, 135).Intersect(page).In(got[0]) {
		t.Errorf("blurring a box changed %v", got)
	}
}
