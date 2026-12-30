package layout_test

import "testing"

func TestDetailsVisibility(t *testing.T) {
	l := build(t, `<details>hidden<summary><a href="/top">Summary</a></summary>
	<a href="/hidden">Hidden</a><summary>Second</summary></details>
	<details open><summary>Open</summary><a href="/shown">Visible</a>
	<details><summary>Nested</summary>hidden</details></details>`, 390)
	r := runs(l)
	if len(r) != 4 || r[0].Text != "Summary" || r[1].Text != "Open" || r[2].Text != "Visible" || r[3].Text != "Nested" {
		t.Fatalf("expected only the summaries and expanded content, got %d runs", len(r))
	}
	if len(l.Links) != 2 || l.Links[0].URL.Path != "/top" || l.Links[1].URL.Path != "/shown" {
		t.Fatal(l.Links)
	}
}
