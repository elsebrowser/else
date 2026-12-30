package forms

import (
	"net/url"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
)

func TestValidationAttributes(t *testing.T) {
	u, _ := url.Parse("https://example.invalid/path")
	page, err := html.ParseAt([]byte(`<base href="/files/"><form method=post enctype="multipart/form-data" novalidate>
 <fieldset disabled><legend><input type=email multiple minlength=1 maxlength=20 pattern=""></legend><input></fieldset>
 <input type=number min="-1" max="5" step=".5">
 <select required><option value="">Select…</option><option>A</option></select>
 <select required size=3><option value="">empty</option></select>
 <input type=radio name=r checked><input type=radio name=r checked>
 <button formaction="save">Save</button>
 <input type=submit formaction="" formmethod=get>
 </form>`), u)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Parse(&page)
	if err != nil {
		t.Fatal(err)
	}
	c := d.Controls
	if len(c) != 9 {
		t.Fatal(c)
	}
	email := c[0]
	if email.Disabled || !email.Multiple || email.Pattern == nil || *email.Pattern != "" || email.MinLength == nil || *email.MinLength != 1 || email.MaxLength == nil || *email.MaxLength != 20 || !c[1].Disabled {
		t.Fatal(c[:2])
	}
	if c[2].Min != "-1" || c[2].Max != "5" || c[2].Step != ".5" {
		t.Fatal(c[2])
	}
	if !c[3].PlaceholderOption || c[3].Selected != 0 || c[4].PlaceholderOption || c[4].Selected != -1 {
		t.Fatal(c[3:5])
	}
	if c[5].Checked || !c[6].Checked {
		t.Fatal(c[5:7])
	}
	if f := c[7].Override; f == nil || f.Action != "https://example.invalid/files/save" || !f.NoValidate || f.Method != "post" || f.Encoding != "multipart/form-data" {
		t.Fatal(f)
	}
	if f := c[8].Override; f == nil || f.Action != u.String() || f.Method != "get" {
		t.Fatal(f)
	}
}

func TestNativeButtonOwnership(t *testing.T) {
	u, _ := url.Parse("https://example.invalid/")
	page, err := html.ParseAt([]byte(`<button aria-label="Menu"><svg></svg></button>
	<form id=f><button type=button><img alt="Help"></button><button type=reset></button></form>
	<button form=f aria-label="Search"><svg></svg></button><button>Next</button><input type=submit>`), u)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Parse(&page)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Controls) != 6 || d.Controls[0].Label != "Menu" || d.Controls[3].Label != "Search" {
		t.Fatal(d.Controls)
	}
	if len(d.Index) != 4 {
		t.Fatal(d.Index)
	}
	for _, id := range d.Index {
		if id < 2 {
			t.Fatalf("unexpected native button %d", id)
		}
	}
}

func TestUpgradeFormAndImage(t *testing.T) {
	base, _ := url.Parse("https://example.org/")
	const markup = `<img src="http://cdn.example.org:80/image"><form action="http://example.org:80/send"><input></form>`
	for _, source := range []string{"none", "meta", "header"} {
		body := markup
		if source == "meta" {
			body = `<meta http-equiv="Content-Security-Policy" content="upgrade-insecure-requests">` + body
		}
		page, err := html.ParseAt([]byte(body), base)
		if err != nil {
			t.Fatal(err)
		}
		if source == "header" {
			page.SetResponsePolicies([]string{"upgrade-insecure-requests"})
		}
		d, err := Parse(&page)
		if err != nil || len(d.Forms) != 1 || len(page.Images) != 1 {
			t.Fatalf("%s: invalid fixture %v", source, err)
		}
		img := page.Images[0]
		if img.Src != "http://cdn.example.org:80/image" {
			t.Error("changed source attribute")
		}
		if source == "none" {
			if img.URL != nil || d.Forms[0].Action != "" {
				t.Fatal("unexpected upgrade")
			}
		} else if img.URL == nil || img.URL.String() != "https://cdn.example.org/image" || d.Forms[0].Action != "https://example.org/send" {
			t.Errorf("%s: image=%v form=%v", source, img.URL, d.Forms[0])
		}
	}
}

func TestSearchArea(t *testing.T) {
	u, _ := url.Parse("https://example.invalid/")
	page, err := html.ParseAt([]byte(`<form id=find role=search>
	<textarea rows=1 role=combobox name=q></textarea>
	<textarea rows=2 role=combobox name=q></textarea>
	<textarea rows=1 name=q></textarea></form>
	<textarea form=find rows=1 role=searchbox name=q></textarea>
	<form><textarea rows=1 role=combobox name=q></textarea></form>
	<form method=post role=search><textarea rows=1 role=combobox name=q></textarea></form>`), u)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Parse(&page)
	if err != nil {
		t.Fatal(err)
	}
	want := []bool{true, false, false, true, false, false}
	if len(d.Controls) != len(want) {
		t.Fatal(len(d.Controls))
	}
	for i, c := range d.Controls {
		if c.SearchArea != want[i] {
			t.Errorf("control %d: search area = %t", i, c.SearchArea)
		}
	}
}
