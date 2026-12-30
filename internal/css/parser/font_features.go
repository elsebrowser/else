package parser

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// FeatureName is a name that an @font-feature-values rule defines for one
// kind of alternate glyph, such as a styleset, in a font family.
type FeatureName struct{ Family, Kind, Name string }

// FeatureNumbers are the numbers that a name stands for, from the rule that wins.
type FeatureNumbers struct {
	Values []int
	layer  int
}

// featureValues reads the blocks of an @font-feature-values rule.
func (s *SheetState) featureValues(families, body string, layer int) {
	scan := syntax.Scanner{Rest: body}
	for scan.Rest != "" {
		kind, sep := scan.Take("{;")
		if sep != '{' {
			continue
		}
		block, _ := scan.Take("}")
		kind, ok := strings.CutPrefix(syntax.ASCIILower(strings.TrimSpace(kind)), "@")
		if !ok {
			continue
		}
		for _, d := range featureDeclarations(block) {
			var values []int
			for _, field := range strings.Fields(d.Value) {
				n, err := value.WholeNumber(field)
				if err != nil || n < 0 {
					values = nil
					break
				}
				values = append(values, n)
			}
			// Only a styleset takes any number of values.
			if len(values) == 0 || kind != "styleset" && len(values) > 2 || kind != "styleset" && kind != "character-variant" && len(values) > 1 {
				continue
			}
			for family := range strings.SplitSeq(families, ",") {
				if len(s.FeatureValues) >= maxRules {
					return
				}
				if s.FeatureValues == nil {
					s.FeatureValues = map[FeatureName]FeatureNumbers{}
				}
				family = strings.Trim(strings.TrimSpace(family), "'\"")
				key := FeatureName{syntax.ASCIILower(family), kind, d.Name}
				if old, found := s.FeatureValues[key]; !found || s.CompareLayers(layer, old.layer) >= 0 {
					s.FeatureValues[key] = FeatureNumbers{values, layer}
				}
			}
		}
	}
}

// featureDeclarations keeps the case of the names, which authors choose.
func featureDeclarations(block string) []Declaration {
	var out []Declaration
	s := syntax.Scanner{Rest: block}
	for s.Rest != "" {
		pair, _ := s.Take(";")
		if name, value, ok := strings.Cut(pair, ":"); ok {
			out = append(out, Declaration{Name: strings.TrimSpace(name), Value: strings.TrimSpace(value)})
		}
	}
	return out
}
