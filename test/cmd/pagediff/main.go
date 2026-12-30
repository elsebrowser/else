// Command pagediff compares the pictures of a page that sitecompare -score
// saved with SAVE set with those Chrome took with -full. It lists the parts of
// the page that differ most, or puts one part of both beside each other.
// Usage: pagediff OURS-PREFIX CHROME-DIR [OUT.png TOP BOTTOM [CHROME-TOP [LEFT RIGHT]]]
package main

import (
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func main() {
	if n := len(os.Args); n != 3 && n != 6 && n != 7 && n != 9 {
		check(fmt.Errorf("usage: pagediff OURS-PREFIX CHROME-DIR [OUT.png TOP BOTTOM [CHROME-TOP [LEFT RIGHT]]]"))
	}
	ours, chrome := load(os.Args[1]), load(os.Args[2]+string(filepath.Separator))
	if len(os.Args) == 3 {
		bands(ours, chrome)
		return
	}
	var at []int
	for _, a := range os.Args[4:] {
		n, err := strconv.Atoi(a)
		check(err)
		at = append(at, n)
	}
	top, bottom, other, left, right := at[0], at[1], at[0], 0, ours.Rect.Dx()
	if len(at) > 2 {
		other = at[2]
	}
	if len(at) > 3 {
		left, right = at[3], at[4]
	}
	const gap = 6
	w, h := right-left, bottom-top
	out := image.NewRGBA(image.Rect(0, 0, 2*w+gap, h))
	draw.Draw(out, image.Rect(0, 0, w, h), ours, image.Pt(left, top), draw.Src)
	draw.Draw(out, image.Rect(w+gap, 0, 2*w+gap, h), chrome, image.Pt(left, other), draw.Src)
	f, err := os.Create(os.Args[3])
	check(err)
	check(png.Encode(f, out))
	check(f.Close())
}

// load joins the screens of a page, each named by where it starts.
func load(prefix string) *image.RGBA {
	files, _ := filepath.Glob(prefix + "*.png")
	page := image.NewRGBA(image.Rectangle{})
	for _, name := range files {
		y, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".png"))
		if err != nil {
			continue
		}
		f, err := os.Open(name)
		check(err)
		screen, err := png.Decode(f)
		f.Close()
		check(err)
		if place := screen.Bounds().Add(image.Pt(0, y)); !place.In(page.Rect) {
			taller := image.NewRGBA(page.Rect.Union(place))
			draw.Draw(taller, page.Rect, page, image.Point{}, draw.Src)
			page = taller
		}
		draw.Draw(page, screen.Bounds().Add(image.Pt(0, y)), screen, screen.Bounds().Min, draw.Src)
	}
	if page.Rect.Empty() {
		check(fmt.Errorf("no pictures at %s", prefix))
	}
	return page
}

// bands prints each run of rows where more than 4% of the pixels clearly differ.
func bands(a, b *image.RGBA) {
	const rows = 60
	start, end := -1, min(a.Rect.Dy(), b.Rect.Dy())
	for y := 0; y < end; y += rows {
		n, height := 0, min(rows, end-y)
		for i := y * a.Stride; i < (y+height)*a.Stride; i += 4 {
			difference := 0
			for c := range 3 {
				difference += int(max(a.Pix[i+c], b.Pix[i+c]) - min(a.Pix[i+c], b.Pix[i+c]))
			}
			if difference > 60 {
				n++
			}
		}
		if bad := n*25 > height*a.Rect.Dx(); bad && start < 0 {
			start = y
		} else if !bad && start >= 0 {
			fmt.Printf("%d-%d\n", start, y)
			start = -1
		}
	}
	if start >= 0 {
		fmt.Printf("%d-%d\n", start, end)
	}
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
