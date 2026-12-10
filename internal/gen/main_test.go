package main

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"
)

const templatesDir = "templates"

func TestAutNumSpec(t *testing.T) {
	spec, err := loadSpec(filepath.Join(templatesDir, "aut-num.json"))
	if err != nil {
		t.Fatal(err)
	}
	if spec.TfType != "ripe_aut_num" {
		t.Errorf("TfType = %q", spec.TfType)
	}
	byName := map[string]attrSpec{}
	for _, a := range spec.Attrs {
		byName[a.RipeName] = a
	}
	if a := byName["aut-num"]; !a.Required || !a.PrimaryKey || a.Multiple {
		t.Errorf("aut-num = %+v, want Required+PrimaryKey, not Multiple", a)
	}
	if a := byName["mnt-by"]; !a.Required || !a.Multiple || a.PrimaryKey || a.TfName != "mnt_by" {
		t.Errorf("mnt-by = %+v, want Required+Multiple", a)
	}
	if a := byName["last-modified"]; !a.Computed || a.Required {
		t.Errorf("last-modified = %+v, want Computed", a)
	}
	if a := byName["org"]; a.Required {
		t.Errorf("org = %+v, CONDITIONAL must not be Required", a)
	}
}

func TestAttributeCountMatchesTemplate(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(templatesDir, "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no templates: %v", err)
	}
	for _, f := range files {
		spec, err := loadSpec(f)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		var raw template
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			t.Fatal(err)
		}
		want := len(raw.Templates.Template[0].Attributes.Attribute)
		if want == 0 || len(spec.Attrs) != want {
			t.Errorf("%s: %d generated attributes, %d in template", f, len(spec.Attrs), want)
		}
	}
}

func TestUnknownValuesFail(t *testing.T) {
	for _, a := range []templateAttr{
		{Name: "x", Requirement: "NEW", Cardinality: "SINGLE"},
		{Name: "x", Requirement: "OPTIONAL", Cardinality: "MANY"},
		{Name: "x", Requirement: "OPTIONAL", Cardinality: "SINGLE", Keys: []string{"NEW_KEY"}},
	} {
		if _, err := buildSpec("t", []templateAttr{a}); err == nil {
			t.Errorf("%+v: want error", a)
		}
	}
}

func TestCommittedOutputIsCurrent(t *testing.T) {
	want, err := generate(templatesDir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join("..", "provider", "objecttypes_gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Error("internal/provider/objecttypes_gen.go is stale; run go generate ./...")
	}
}
