package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/elsebrowser/else/internal/render/layout"
)

//go:embed words.js
var wordsJS string

func (p *pipe) textSamples() ([]layout.TextSample, error) {
	for _, step := range []string{"DOM.enable", "CSS.enable", "DOM.getDocument"} {
		if err := p.call(step, nil, nil); err != nil {
			return nil, err
		}
	}
	var data struct {
		Result           struct{ Value []layout.TextSample }
		ExceptionDetails json.RawMessage
	}
	if err := p.call("Runtime.evaluate", params{"expression": wordsJS, "returnByValue": true}, &data); err != nil {
		return nil, err
	}
	if data.ExceptionDetails != nil {
		return nil, fmt.Errorf("Chrome text measurement failed: %s", data.ExceptionDetails)
	}
	words := data.Result.Value
	type names struct{ family, face string }
	found := map[int]names{}
	for i := range words {
		w := &words[i]
		fonts, ok := found[w.Group]
		if !ok {
			var obj struct{ Result struct{ ObjectID string } }
			if err := p.call("Runtime.evaluate", params{"expression": fmt.Sprintf("globalThis.__elseMeasuredNodes[%d]", w.Group-1)}, &obj); err != nil {
				return nil, err
			}
			var node struct{ NodeID int }
			if err := p.call("DOM.requestNode", params{"objectId": obj.Result.ObjectID}, &node); err != nil {
				return nil, err
			}
			var res struct {
				Fonts []struct{ FamilyName, PostScriptName string }
			}
			if err := p.call("CSS.getPlatformFontsForNode", params{"nodeId": node.NodeID}, &res); err != nil {
				return nil, err
			}
			var families, faces []string
			for _, f := range res.Fonts {
				families = append(families, f.FamilyName)
				faces = append(faces, f.PostScriptName)
			}
			fonts = names{strings.Join(families, ", "), strings.Join(faces, ", ")}
			found[w.Group] = fonts
		}
		w.Family, w.Face = fonts.family, fonts.face
	}
	return words, nil
}
