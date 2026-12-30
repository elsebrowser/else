package forms

import (
	"net/url"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
)

func TestFormBudgets(t *testing.T) {
	u, _ := url.Parse("https://example.invalid/")
	for _, body := range []string{
		strings.Repeat("<input>", MaxControls+1),
		strings.Repeat("<form></form>", MaxForms+1),
		"<select>" + strings.Repeat("<option>x", MaxOptions+1),
		"<label for=x>" + strings.Repeat("x", 1<<16) + "</label>" + strings.Repeat("<input id=x>", 40),
	} {
		page, err := html.ParseAt([]byte(body), u)
		if err != nil {
			t.Fatal(err)
		}
		if d, err := Parse(&page); d != nil || err != errLimit {
			t.Fatal("expected complete rejection", err)
		}
	}
}
