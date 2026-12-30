package state

import (
	"testing"

	"golang.org/x/net/html"
)

func TestResponseLanguage(t *testing.T) {
	doc := &html.Node{Type: html.DocumentNode}
	n := &html.Node{Type: html.ElementNode, Data: "p"}
	doc.AppendChild(n)
	budget := 20
	SetContentLanguage(doc, "fr,en")
	if Language(n, &budget) != "" {
		t.Fatal("multiple response languages")
	}
	SetContentLanguage(doc, "fr")
	if Language(n, &budget) != "fr" {
		t.Fatal("response language")
	}
	n.Attr = []html.Attribute{{Key: "lang", Val: "en"}}
	if Language(n, &budget) != "en" {
		t.Fatal("element language")
	}
}
