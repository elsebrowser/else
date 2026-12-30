package box_test

import "testing"

// How tall an item of a column with no height of its own is.
func TestLeastHeight(t *testing.T) {
	for _, tc := range []struct {
		name, style string
		want        int
	}{
		{"flex: 1 is as tall as its content", "flex:1;min-height:0", 50},
		{"a basis of nothing isn't", "flex:1 1 0px;min-height:0", 0},
		{"but its content is its minimum", "flex:1 1 0px", 50},
		{"also when it only clips", "flex:1 1 0px;overflow:clip", 50},
		{"but not when it scrolls", "flex:1 1 0px;overflow:hidden", 0},
		{"a least height wins over the most", "min-height:min-content;max-height:10px", 50},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, g := lay(t, `<style>*{margin:0}</style><body><div style="display:flex;flex-direction:column"><div id=x style="`+tc.style+`"><p style="height:50px"></p></div></div>`, 800)
			if got := g["x"].Bounds.Dy(); got != tc.want {
				t.Errorf("got %d, want %d", got, tc.want)
			}
		})
	}
	_, g := lay(t, `<style>*{margin:0}</style><body><div style="display:grid"><div><div id=x style="height:50%"><p style="height:80px"></p></div></div></div>`, 800)
	if got := g["x"].Bounds.Dy(); got != 40 {
		t.Errorf("a share of a stretched grid item is %d tall, want 40", got)
	}
	_, g = lay(t, `<style>*{margin:0}</style><body><div style="display:flex;max-height:30px"><p style="height:200px;width:5px"></p><p id=x style="width:5px"></p><p id=y style="width:5px;height:0;min-height:stretch"></p></div>`, 800)
	for _, id := range []string{"x", "y"} {
		if got := g[id].Bounds.Dy(); got != 30 {
			t.Errorf("%s in a row with a limit is %d tall, want 30", id, got)
		}
	}
}
