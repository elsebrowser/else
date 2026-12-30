package cascade

import (
	"testing"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/variable"

	"golang.org/x/net/html"
)

func TestRollback(t *testing.T) {
	for _, test := range []struct{ keyword, want string }{
		{"revert-rule", "green"}, {"revert-layer", "red"},
	} {
		sheet := &html.Node{}
		groups := []Rule{
			{Sheet: sheet, Layer: 1, Declarations: parser.Declarations("color:red; --ink:red")},
			{Sheet: sheet, Layer: 2, Declarations: parser.Declarations("color:green; --ink:green")},
			{Sheet: sheet, Layer: 2, Declarations: parser.Declarations("color:blue; --ink:blue; color:" + test.keyword + "; --ink:" + test.keyword)},
		}
		var collector Collector
		var scope variable.Scope
		list, _, _ := collector.Collect(Context{}, groups, nil, func() *variable.Scope { return &scope })
		if len(list) == 0 || list[len(list)-1].Value != test.want {
			t.Errorf("%s: got %v, want color %s", test.keyword, list, test.want)
		}
		if got := scope.Expand("var(--ink)"); got != test.want {
			t.Errorf("%s: got --ink %q, want %s", test.keyword, got, test.want)
		}
	}
}

func TestStartingLayerOrder(t *testing.T) {
	sheet := &html.Node{}
	groups := []Rule{
		{Sheet: sheet, Layer: 2, Declarations: parser.Declarations("color:green; width:2px!important")},
		{Sheet: sheet, Layer: 1, Declarations: parser.Declarations("color:red; width:1px!important")},
		{Sheet: sheet, Declarations: parser.Declarations("color:blue; width:3px!important")},
	}
	got := Starting(groups)
	want := []string{"red", "green", "blue", "3px", "2px", "1px"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i, d := range got {
		if d.Value != want[i] {
			t.Errorf("declaration %d: got %s, want %s", i, d.Value, want[i])
		}
	}
}
