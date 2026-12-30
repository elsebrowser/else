package protocol

import (
	"encoding/json"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestExpandTurn(t *testing.T) {
	root, err := html.Parse(strings.NewReader("<p>one"))
	if err != nil {
		t.Fatal(err)
	}
	was := Snapshot(root)
	baseline := was.Baseline(root)
	reply := func(over int) []byte {
		copied, from := html.Node{Type: html.DocumentNode}, map[*html.Node]*html.Node{}
		var add func(to, n *html.Node)
		add = func(to, n *html.Node) {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				made := &html.Node{Type: c.Type, Data: c.Data, DataAtom: c.DataAtom, Attr: c.Attr}
				to.AppendChild(made)
				from[made] = c
				add(made, c)
			}
		}
		add(&copied, root)
		changes, _ := baseline.Advance(&copied, from)
		data, err := json.Marshal([]any{Turn{Over: over}, changes})
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	if turn, tree, _, err := ExpandTurn(reply(2), was); err != nil || tree != nil || turn.Over != 2 {
		t.Fatalf("unchanged: %+v %v %v", turn, tree, err)
	}
	p := root.LastChild.LastChild.LastChild
	p.Parent.AppendChild(&html.Node{Type: html.TextNode, Data: "two"})
	raw := reply(-1)
	_, tree, from, err := ExpandTurn(raw, was)
	if err != nil || len(tree) != len(was)+1 || len(from) != len(tree) || from[0] != 0 || from[len(from)-2] != len(was)-1 || from[len(from)-1] != -1 {
		t.Fatalf("added: %v %v %v", tree, from, err)
	}
	for _, bad := range []string{"", "[]", "{}", string(raw) + "[]", string(raw[:len(raw)-1]), `[{"Over":99,"Prevented":false,"Wake":0},[]]`, `[{"Over":-1,"Prevented":false,"Wake":-1},[]]`, `[{"Other":1},[]]`} {
		if _, _, _, err := ExpandTurn([]byte(bad), was); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
