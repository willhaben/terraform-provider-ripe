package provider

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/willhaben/terraform-provider-ripe/internal/ripe"
	"github.com/willhaben/terraform-provider-ripe/internal/rpki"
)

var examplesRoot = filepath.Join("..", "..", "examples")

// exampleFolders returns every example folder that tfplugindocs reads.
func exampleFolders(t *testing.T) []string {
	t.Helper()
	folders := []string{filepath.Join(examplesRoot, "provider")}
	for _, group := range []string{"resources", "data-sources"} {
		entries, err := os.ReadDir(filepath.Join(examplesRoot, group))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() {
				folders = append(folders, filepath.Join(examplesRoot, group, e.Name()))
			}
		}
	}
	return folders
}

// parseExampleFiles parses every .tf file of a folder and checks that the file is formatted.
func parseExampleFiles(t *testing.T, dir string) []*hclsyntax.Body {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.tf"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("%s has no .tf file", dir)
	}
	var bodies []*hclsyntax.Body
	for _, path := range files {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := hclwrite.Format(src); string(got) != string(src) {
			t.Errorf("%s is not formatted; run terraform fmt", path)
		}
		f, diags := hclsyntax.ParseConfig(src, path, hcl.InitialPos)
		if diags.HasErrors() {
			t.Fatalf("%s: %s", path, diags)
		}
		bodies = append(bodies, f.Body.(*hclsyntax.Body))
	}
	return bodies
}

// literalString evaluates an attribute that must hold a constant string.
func literalString(t *testing.T, b *hclsyntax.Block, name string) string {
	t.Helper()
	attr, ok := b.Body.Attributes[name]
	if !ok {
		t.Fatalf("%s block has no %s attribute", b.Type, name)
	}
	v, diags := attr.Expr.Value(nil)
	if diags.HasErrors() {
		t.Fatalf("%s of a %s block must be a constant string: %s", name, b.Type, diags)
	}
	return v.AsString()
}

// seedExample puts the objects that the import blocks and data sources of the example read into the fake servers.
func seedExample(t *testing.T, bodies []*hclsyntax.Body, ripeDB *fakeRIPE, roas *fakeRPKI) {
	t.Helper()
	for _, body := range bodies {
		for _, b := range body.Blocks {
			switch b.Type {
			case "import":
				traversal, diags := hcl.AbsTraversalForExpr(b.Body.Attributes["to"].Expr)
				if diags.HasErrors() {
					t.Fatal(diags)
				}
				tfType := traversal.RootName()
				id := literalString(t, b, "id")
				if tfType == "ripe_roa" {
					seedExampleROA(t, roas, id)
					continue
				}
				seedExampleObject(t, ripeDB, tfType, id)
			case "data":
				seedExampleDataSource(t, b, ripeDB, roas)
			}
		}
	}
}

// seedExampleDataSource stores the object that a data source block reads. It fails for a data source without a seed rule.
func seedExampleDataSource(t *testing.T, b *hclsyntax.Block, ripeDB *fakeRIPE, roas *fakeRPKI) {
	t.Helper()
	label := b.Labels[0]
	switch label {
	case "ripe_object":
		objType := literalString(t, b, "type")
		seedExampleObject(t, ripeDB, "ripe_"+strings.ReplaceAll(objType, "-", "_"), literalString(t, b, "key"))
	case "ripe_roa":
		prefix := literalString(t, b, "prefix")
		maxLength := 0
		if _, ok := b.Body.Attributes["max_length"]; ok {
			maxLength = int(literalNumber(t, b, "max_length"))
		} else {
			p, err := netip.ParsePrefix(prefix)
			if err != nil {
				t.Fatalf("data source %s: %v", label, err)
			}
			maxLength = p.Bits()
		}
		roas.seed(literalString(t, b, "asn"), prefix, maxLength)
	default:
		// The key of a typed data source is its primary key attributes joined, as in the id of the resource.
		i := slices.IndexFunc(generatedSpecs, func(s ObjectSpec) bool { return s.TfType == label })
		if i < 0 {
			t.Fatalf("data source %s has no seed rule: add the type to seedExampleDataSource", label)
		}
		var key strings.Builder
		for _, k := range generatedSpecs[i].primaryKeyAttrs() {
			key.WriteString(literalString(t, b, k.TfName))
		}
		seedExampleObject(t, ripeDB, label, key.String())
	}
}

// literalNumber evaluates an attribute that must hold a constant number.
func literalNumber(t *testing.T, b *hclsyntax.Block, name string) int64 {
	t.Helper()
	attr, ok := b.Body.Attributes[name]
	if !ok {
		t.Fatalf("%s block has no %s attribute", b.Type, name)
	}
	v, diags := attr.Expr.Value(nil)
	if diags.HasErrors() {
		t.Fatalf("%s of a %s block must be a constant number: %s", name, b.Type, diags)
	}
	n, _ := v.AsBigFloat().Int64()
	return n
}

func seedExampleROA(t *testing.T, roas *fakeRPKI, id string) {
	t.Helper()
	parts := strings.Split(id, ":")
	if len(parts) < 3 {
		t.Fatalf("ROA import id %q must look like AS64496:192.0.2.0/24:24", id)
	}
	maxLength, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil {
		t.Fatalf("ROA import id %q: %v", id, err)
	}
	roas.seed(parts[0], strings.Join(parts[1:len(parts)-1], ":"), maxLength)
}

func seedExampleObject(t *testing.T, ripeDB *fakeRIPE, tfType, id string) {
	t.Helper()
	var spec *ObjectSpec
	for _, s := range generatedSpecs {
		if s.TfType == tfType {
			spec = &s
			break
		}
	}
	if spec == nil {
		t.Fatalf("import block for %s has no seed rule: add the type to seedExampleObject", tfType)
	}
	// A route key is the prefix followed by the origin, so split it at the last AS.
	if spec.RipeType == "route" || spec.RipeType == "route6" {
		prefix, origin, ok := strings.Cut(id, "AS")
		if !ok || prefix == "" {
			t.Fatalf("%s import id %q has no origin", tfType, id)
		}
		ripeDB.seed(fakeSource, spec.RipeType, id,
			ripe.Attribute{Name: spec.RipeType, Value: prefix},
			ripe.Attribute{Name: "origin", Value: "AS" + origin},
		)
		return
	}
	ripeDB.seed(fakeSource, spec.RipeType, id, ripe.Attribute{Name: spec.RipeType, Value: id})
}

// exampleVariables gives a value to each variable of the example.
func exampleVariables(bodies []*hclsyntax.Body) config.Variables {
	vars := config.Variables{}
	for _, body := range bodies {
		for _, b := range body.Blocks {
			if b.Type == "variable" {
				vars[b.Labels[0]] = config.StringVariable("example-value")
			}
		}
	}
	return vars
}

func TestExamples(t *testing.T) {
	for _, dir := range exampleFolders(t) {
		name, err := filepath.Rel(examplesRoot, dir)
		if err != nil {
			t.Fatal(err)
		}
		name = filepath.ToSlash(name)
		t.Run(name, func(t *testing.T) {
			bodies := parseExampleFiles(t, dir)
			ripeDB := newFakeRIPE(t)
			roas := newFakeRPKI(t)
			seedExample(t, bodies, ripeDB, roas)

			p := &ripeProvider{
				version:    "test",
				ripeConfig: &ripe.Config{BaseURL: ripeDB.srv.URL, Source: fakeSource, Passwords: []string{"secret"}, RetryWait: time.Millisecond},
				rpkiConfig: &rpki.Config{BaseURL: roas.srv.URL, APIKey: fakeRPKIKey, RetryWait: time.Millisecond},
			}
			// The factories sit on the step, because the provider example holds a provider block.
			resource.UnitTest(t, resource.TestCase{
				Steps: []resource.TestStep{{
					ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
						"ripe": providerserver.NewProtocol6WithError(p),
					},
					ConfigDirectory: config.StaticDirectory(dir),
					ConfigVariables: exampleVariables(bodies),
					PlanOnly:        true,
					// Only the provider example has nothing to plan; the others plan an import, a create or an output.
					ExpectNonEmptyPlan: name != "provider",
				}},
			})
		})
	}
}
