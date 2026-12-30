package navigation

import (
	"net/url"
	"strings"

	"github.com/elsebrowser/else/internal/dom/document"
)

// fragmentURL matches the complete URL except for the fragment, including the query.
func fragmentURL(current *url.URL, address string) *url.URL {
	if !strings.Contains(address, "#") && current.Fragment == "" {
		return nil
	}
	base := *current
	base.Fragment, base.RawFragment = "", ""
	if strings.HasPrefix(address, "#") {
		address = base.String() + address
	}
	path, _, _ := strings.Cut(address, "#")
	if path != base.String() {
		return nil
	}
	dest, err := url.Parse(address)
	if err != nil {
		return nil
	}
	return dest
}

// Fragment returns a shallow copy for a same-document navigation and keeps
// the saved response URL in sync. Other destinations need a full load.
func Fragment(current *document.Page, address string, previous Response) (*document.Page, Response) {
	dest := fragmentURL(current.URL, address)
	if dest == nil {
		return nil, Response{}
	}
	page := *current
	page.URL = dest
	if previous.Source != nil {
		source := *previous.Source
		source.URL = dest
		previous.Source = &source
	}
	return &page, previous
}
