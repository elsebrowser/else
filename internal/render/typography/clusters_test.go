package typography

import "testing"

func TestVisibleControls(t *testing.T) {
	if got := Visible("a\b\t\n\r\f\u200b\x1d\x7f"); got != "a␈\t\n\r␌␝␡" {
		t.Errorf("visible controls: %q", got)
	}
}
