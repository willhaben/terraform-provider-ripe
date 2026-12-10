package provider

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

type coverageTemplate struct {
	Templates struct {
		Template []struct {
			Type       string `json:"type"`
			Attributes struct {
				Attribute []struct {
					Name        string `json:"name"`
					Requirement string `json:"requirement"`
					Cardinality string `json:"cardinality"`
				} `json:"attribute"`
			} `json:"attributes"`
		} `json:"template"`
	} `json:"templates"`
}

type wantAttr struct {
	required, optional, computed, list, sensitive bool
}

// expectedAttr applies the rules of AGENTS.md "Schema rules" to one template attribute.
func expectedAttr(objType, name, requirement, cardinality string) wantAttr {
	w := wantAttr{list: cardinality == "MULTIPLE"}
	o := overrides[objType]
	switch {
	case name == "source":
		w.optional, w.computed = true, true
	case name == "created" || name == "last-modified" || slices.Contains(o.computedOnly, name) || slices.Contains(o.serverSet, name):
		w.computed = true
	case slices.Contains(o.autoKeys, name):
		w.optional, w.computed = true, true
	case slices.Contains(o.writeOnly, name):
		w.optional, w.sensitive = true, true
	case requirement == "MANDATORY":
		w.required = true
	case requirement == "GENERATED":
		w.optional, w.computed = true, true
	default:
		w.optional = true
	}
	return w
}

func TestSpecCoverage(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "gen", "templates", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no templates: %v", err)
	}
	resources := map[string]fwresource.Resource{}
	for _, factory := range New("test")().Resources(t.Context()) {
		r := factory()
		var meta fwresource.MetadataResponse
		r.Metadata(t.Context(), fwresource.MetadataRequest{}, &meta)
		resources[meta.TypeName] = r
	}
	// ripe_roa is not a database object, so no template covers it. TestRoaCoverage checks it.
	delete(resources, "ripe_roa")
	if len(resources) != len(files) {
		t.Errorf("%d resources, %d templates", len(resources), len(files))
	}

	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var tpl coverageTemplate
		if err := json.Unmarshal(data, &tpl); err != nil {
			t.Fatal(err)
		}
		tp := tpl.Templates.Template[0]
		tfType := "ripe_" + strings.ReplaceAll(tp.Type, "-", "_")
		r, ok := resources[tfType]
		if !ok {
			t.Errorf("no resource %s for template %s", tfType, tp.Type)
			continue
		}
		var resp fwresource.SchemaResponse
		r.Schema(t.Context(), fwresource.SchemaRequest{}, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("%s: %v", tfType, resp.Diagnostics)
		}
		attrs := resp.Schema.Attributes

		allowed := map[string]bool{idAttr: true}
		for _, a := range tp.Attributes.Attribute {
			tfName := strings.ReplaceAll(a.Name, "-", "_")
			allowed[tfName] = true
			if slices.Contains(overrides[tp.Type].writeOnly, a.Name) {
				allowed[tfName+writeOnlySuffix] = true
				allowed[tfName+writeOnlyVersionTail] = true
			}
			got, ok := attrs[tfName]
			if !ok {
				t.Errorf("%s: template attribute %s has no schema attribute %s", tfType, a.Name, tfName)
				continue
			}
			want := expectedAttr(tp.Type, a.Name, a.Requirement, a.Cardinality)
			_, isList := got.(schema.ListAttribute)
			_, isString := got.(schema.StringAttribute)
			if want.list != isList || want.list == isString {
				t.Errorf("%s.%s: list = %v, want %v", tfType, tfName, isList, want.list)
			}
			gotAttr := wantAttr{
				required:  got.IsRequired(),
				optional:  got.IsOptional(),
				computed:  got.IsComputed(),
				list:      isList,
				sensitive: got.IsSensitive(),
			}
			if gotAttr != want {
				t.Errorf("%s.%s: got %+v, want %+v", tfType, tfName, gotAttr, want)
			}
		}
		for name := range attrs {
			if !allowed[name] {
				t.Errorf("%s: schema attribute %s is not in the template", tfType, name)
			}
		}
		for name := range allowed {
			if _, ok := attrs[name]; !ok {
				t.Errorf("%s: schema has no attribute %s", tfType, name)
			}
		}
		if wo, ok := attrs["auth_wo"]; ok && !wo.IsWriteOnly() {
			t.Errorf("%s.auth_wo is not write-only", tfType)
		}
	}
}

// A new object type must get its own description, not the generic fallback.
func TestSpecDescriptions(t *testing.T) {
	for _, spec := range objectSpecs() {
		if spec.Description == "" {
			t.Errorf("%s has no entry in descriptions in overrides.go", spec.RipeType)
		}
	}
	for ripeType := range descriptions {
		if !slices.ContainsFunc(objectSpecs(), func(s ObjectSpec) bool { return s.RipeType == ripeType }) {
			t.Errorf("descriptions has an entry for %s, but no spec has this type", ripeType)
		}
	}
}

// Write-side notes, for example "a change replaces the object", belong to the resource only.
func TestDataSourceDescriptionsHaveNoResourceNotes(t *testing.T) {
	for _, spec := range objectSpecs() {
		for _, a := range spec.Attrs {
			if a.ResourceNote != "" && strings.Contains(dataAttrDescription(a), a.ResourceNote) {
				t.Errorf("%s.%s data source description has the resource note", spec.RipeType, a.RipeName)
			}
			if spec.RipeType == "inet6num" && (a.RipeName == "status" || a.RipeName == "assignment-size") {
				if d := dataAttrDescription(a); strings.Contains(d, "replace") {
					t.Errorf("inet6num.%s data source description says replace: %s", a.RipeName, d)
				}
			}
		}
	}
}
