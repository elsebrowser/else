package weburl

import (
	"strings"
	"testing"
)

func TestElsePages(t *testing.T) {
	for _, name := range strings.Fields("welcome about privacy commands settings favourites rss history help help/tabs help/reading help/library help/feeds help/privacy help/cookies help/compatibility help/commands help/shortcuts") {
		if !IsElsePage("else:" + name) {
			t.Error(name)
		}
	}
	for _, address := range strings.Fields("else:unknown else:help/unknown else:settings?x else://settings about:blank") {
		if IsElsePage(address) {
			t.Error(address)
		}
	}
}
