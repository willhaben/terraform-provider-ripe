package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func TestGeneratedSpecsMatchTemplates(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "gen", "templates", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no templates: %v", err)
	}
	if len(files) != len(generatedSpecs) {
		t.Fatalf("%d templates, %d specs", len(files), len(generatedSpecs))
	}
	types := make([]string, len(generatedSpecs))
	byType := map[string]ObjectSpec{}
	for i, s := range generatedSpecs {
		types[i] = s.RipeType
		byType[s.RipeType] = s
	}
	if !sort.StringsAreSorted(types) {
		t.Errorf("specs not sorted by type: %v", types)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var tpl struct {
			Templates struct {
				Template []struct {
					Type       string `json:"type"`
					Attributes struct {
						Attribute []struct {
							Name string `json:"name"`
						} `json:"attribute"`
					} `json:"attributes"`
				} `json:"template"`
			} `json:"templates"`
		}
		if err := json.Unmarshal(data, &tpl); err != nil {
			t.Fatal(err)
		}
		tp := tpl.Templates.Template[0]
		spec, ok := byType[tp.Type]
		if !ok {
			t.Errorf("no spec for %s", tp.Type)
			continue
		}
		if len(spec.Attrs) != len(tp.Attributes.Attribute) {
			t.Errorf("%s: %d attrs, template has %d", tp.Type, len(spec.Attrs), len(tp.Attributes.Attribute))
			continue
		}
		for i, a := range spec.Attrs {
			if a.RipeName != tp.Attributes.Attribute[i].Name {
				t.Errorf("%s attr %d = %s, want %s", tp.Type, i, a.RipeName, tp.Attributes.Attribute[i].Name)
			}
		}
	}
}
