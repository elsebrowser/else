package navigation

import (
	"context"
	"errors"
	"testing"

	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/lib/content"
)

func TestCanceledPreparation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	loader := Loader{Remote: func(context.Context, content.Document) (document.Page, error) {
		t.Fatal("dispatched a canceled document")
		return document.Page{}, nil
	}}
	if _, err := loader.Prepare(ctx, content.Document{}, &Response{}, 0); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
