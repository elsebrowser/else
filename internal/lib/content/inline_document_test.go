package content

import "testing"

func TestInlineDocument(t *testing.T) {
	doc := InlineDocument("data:text/css,a%7B%7D", "text/css")
	if doc == nil || doc.MediaType != "text/css" || string(doc.Body) != "a{}" {
		t.Fatalf("decoded sheet = %v", doc)
	}
	if got := FrameData("data:text/html;base64,YWJj#anchor", 3); string(got) != "abc" {
		t.Fatalf("frame at byte limit = %q", got)
	}
	for _, src := range []string{"data:text/html,abcd", "data:text/css,abc", "data:text/html;base64,!"} {
		if got := FrameData(src, 3); got != nil {
			t.Errorf("FrameData(%q, 3) = %q", src, got)
		}
	}
}
