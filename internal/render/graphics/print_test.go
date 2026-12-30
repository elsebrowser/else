package graphics

import (
	"image"
	"net/url"
	"testing"

	markup "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
)

func TestPageArea(t *testing.T) {
	for _, tc := range []struct {
		css  string
		area image.Rectangle
	}{
		{"size:300px 100px; margin:25px", image.Rect(25, 25, 275, 75)},
		{"size:400px 800px; margin:0; padding:5% 20% 15% 40%", image.Rect(160, 40, 320, 680)},
		{"size:300px 400px", image.Rect(48, 48, 252, 352)},
	} {
		page, err := sheetFor([]pageRule{{body: tc.css}}, 0, "", image.Pt(480, 288), 48, false, false)
		if err != nil || page.area != tc.area {
			t.Errorf("%s: %v want %v (%v)", tc.css, page.area, tc.area, err)
		}
	}
}

func TestPrintedFragments(t *testing.T) {
	doc, err := markup.ParseAt([]byte(`<!doctype html><style>body{margin:0}</style><div style="height:200vh;background:blue"></div><div style="background:red">a<div style="break-before:page;background:lime">b</div></div>`), &url.URL{Scheme: "https", Host: "example.test"})
	if err != nil {
		t.Fatal(err)
	}
	prepared := &layout.Prepared{Page: &doc}
	img, err := PrintSnapshot(t.Context(), nil, prepared, image.Pt(100, 100), 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dy() != 400 || img.RGBAAt(90, 150).B != 255 || img.RGBAAt(90, 305).G != 255 || img.RGBAAt(90, 305).R != 0 {
		t.Fatalf("sheet bounds %v, second and fourth sheet colours %v %v", img.Bounds(), img.RGBAAt(90, 150), img.RGBAAt(90, 305))
	}
}

func TestPrintTableGroups(t *testing.T) {
	doc, err := markup.ParseAt([]byte(`<!doctype html><style>body{margin:0}table{border-spacing:0}td{width:20px;height:10px;padding:0;background:blue}tfoot td{background:red}tbody td{height:60px;background:lime}tr{break-inside:avoid-page}</style><table><thead><tr><td></thead><tbody><tr><td><tr><td></tbody><tfoot><tr><td></tfoot></table>`), &url.URL{Scheme: "https", Host: "example.test"})
	if err != nil {
		t.Fatal(err)
	}
	img, err := PrintSnapshot(t.Context(), nil, &layout.Prepared{Page: &doc}, image.Pt(100, 100), 0, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, y := range []int{0, 100} {
		if img.Bounds().Dy() != 200 || img.RGBAAt(5, y+5).R != 0 || img.RGBAAt(5, y+65).B != 0 || img.RGBAAt(5, y+75).G != 0 || img.RGBAAt(5, y+85).G != 255 {
			t.Fatalf("incorrect table bands at %d", y)
		}
	}
}

func TestPrintedColumnSpanner(t *testing.T) {
	doc, err := markup.ParseAt([]byte(`<!doctype html><style>body{margin:0}</style>
 <div style="columns:2;background:red"><div style="height:150px"></div>
 <div style="column-span:all;height:80px;background:blue"></div></div>`), &url.URL{Scheme: "https", Host: "example.test"})
	if err != nil {
		t.Fatal(err)
	}
	img, err := PrintSnapshot(t.Context(), nil, &layout.Prepared{Page: &doc}, image.Pt(100, 100), 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dy() != 200 || img.RGBAAt(20, 70).G != 0 || img.RGBAAt(20, 90).G != 255 || img.RGBAAt(20, 175).R != 0 {
		t.Fatal("expected a short column row followed by an intact spanner on page two")
	}
}
