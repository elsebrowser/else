package main

import (
	"bytes"
	_ "embed"
	"html/template"
)

//go:embed help.html
var helpHTML string

var helpTemplate = template.Must(template.New("help").Parse(sidebarStyles(helpHTML)))

func helpPage(address string) ([]byte, error) {
	var page bytes.Buffer
	err := helpTemplate.Execute(&page, address)
	return page.Bytes(), err
}
