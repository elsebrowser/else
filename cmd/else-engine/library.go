package main

import (
	"bytes"
	_ "embed"
	"html/template"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

//go:embed library.html
var libraryHTML string

var libraryTemplate = template.Must(template.New("library").Parse(builtinStyles(libraryHTML)))

func libraryPage(state *ipc.LibraryPage, history bool) ([]byte, error) {
	if state == nil {
		state = &ipc.LibraryPage{}
	}
	var page bytes.Buffer
	err := libraryTemplate.Execute(&page, struct {
		*ipc.LibraryPage
		History bool
	}{state, history})
	return page.Bytes(), err
}
