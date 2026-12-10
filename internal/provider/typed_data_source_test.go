package provider

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/willhaben/terraform-provider-ripe/internal/ripe"
	"github.com/willhaben/terraform-provider-ripe/internal/rpki"
)

// schemaAttr is what the resource and the data source attributes share.
type schemaAttr interface {
	GetType() attr.Type
	IsSensitive() bool
}

func TestDataSourceMirrorsResource(t *testing.T) {
	p := New("test")()
	resources := map[string]map[string]schemaAttr{}
	for _, factory := range p.Resources(t.Context()) {
		r := factory()
		var meta fwresource.MetadataResponse
		r.Metadata(t.Context(), fwresource.MetadataRequest{}, &meta)
		var sch fwresource.SchemaResponse
		r.Schema(t.Context(), fwresource.SchemaRequest{}, &sch)
		attrs := map[string]schemaAttr{}
		for name, a := range sch.Schema.Attributes {
			attrs[name] = a
		}
		resources[meta.TypeName] = attrs
	}
	dataSources := map[string]map[string]schemaAttr{}
	for _, factory := range p.DataSources(t.Context()) {
		d := factory()
		var meta datasource.MetadataResponse
		d.Metadata(t.Context(), datasource.MetadataRequest{}, &meta)
		var sch datasource.SchemaResponse
		d.Schema(t.Context(), datasource.SchemaRequest{}, &sch)
		attrs := map[string]schemaAttr{}
		for name, a := range sch.Schema.Attributes {
			attrs[name] = a
		}
		dataSources[meta.TypeName] = attrs
	}
	if _, ok := dataSources["ripe_object"]; !ok {
		t.Error("the generic data source ripe_object is missing")
	}

	for name, resAttrs := range resources {
		dsAttrs, ok := dataSources[name]
		if !ok {
			t.Errorf("resource %s has no data source", name)
			continue
		}
		// Write-only companions cannot exist in a data source, because it sends no values.
		isCompanion := func(n string) bool {
			return strings.HasSuffix(n, writeOnlySuffix) || strings.HasSuffix(n, writeOnlyVersionTail)
		}
		for attrName, ra := range resAttrs {
			if isCompanion(attrName) {
				if _, ok := dsAttrs[attrName]; ok {
					t.Errorf("%s: data source has the write-only attribute %s", name, attrName)
				}
				continue
			}
			da, ok := dsAttrs[attrName]
			if !ok {
				t.Errorf("%s: data source has no attribute %s", name, attrName)
				continue
			}
			if !ra.GetType().Equal(da.GetType()) {
				t.Errorf("%s.%s: data source type %s, resource type %s", name, attrName, da.GetType(), ra.GetType())
			}
			if ra.IsSensitive() != da.IsSensitive() {
				t.Errorf("%s.%s: Sensitive is %v in the data source and %v in the resource", name, attrName, da.IsSensitive(), ra.IsSensitive())
			}
		}
		for attrName := range dsAttrs {
			if _, ok := resAttrs[attrName]; !ok {
				t.Errorf("%s: data source attribute %s is not in the resource", name, attrName)
			}
		}
	}
	for name := range dataSources {
		if _, ok := resources[name]; !ok && name != "ripe_object" {
			t.Errorf("data source %s has no resource", name)
		}
	}
}

// Only the primary key and the source are inputs. The rest is computed.
func TestTypedDataSourceInputs(t *testing.T) {
	for _, spec := range objectSpecs() {
		sch := spec.buildDataSourceSchema()
		for _, a := range spec.Attrs {
			got := sch.Attributes[a.TfName]
			switch {
			case a.PrimaryKey:
				if !got.IsRequired() {
					t.Errorf("%s.%s must be required", spec.TfType, a.TfName)
				}
			case a.RipeName == sourceAttr:
				if !got.IsOptional() || !got.IsComputed() {
					t.Errorf("%s.source must be optional and computed", spec.TfType)
				}
			default:
				if !got.IsComputed() || got.IsRequired() || got.IsOptional() {
					t.Errorf("%s.%s must be computed only", spec.TfType, a.TfName)
				}
			}
		}
	}
}

// bothFakes returns provider factories that use the fake database and the fake RPKI server.
func bothFakes(f *fakeRIPE, r *fakeRPKI, ripeCfg ripe.Config, rpkiCfg rpki.Config) map[string]func() (tfprotov6.ProviderServer, error) {
	ripeCfg.BaseURL = f.srv.URL
	ripeCfg.RetryWait = time.Millisecond
	rpkiCfg.BaseURL = r.srv.URL
	rpkiCfg.RetryWait = time.Millisecond
	p := &ripeProvider{version: "test", ripeConfig: &ripeCfg, rpkiConfig: &rpkiCfg}
	return map[string]func() (tfprotov6.ProviderServer, error){
		"ripe": providerserver.NewProtocol6WithError(p),
	}
}

func TestTypedDataSources(t *testing.T) {
	f := newFakeRIPE(t)
	f.seed(fakeSource, "aut-num", "AS64496",
		ripe.Attribute{Name: "aut-num", Value: "AS64496"},
		ripe.Attribute{Name: "as-name", Value: "EXAMPLE-AS"},
		ripe.Attribute{Name: "remarks", Value: "first", Comment: "note"},
		ripe.Attribute{Name: "remarks", Value: "second"},
		ripe.Attribute{Name: "mnt-by", Value: "TEST-MNT"},
	)
	f.seed(fakeOtherSource, "aut-num", "AS64496",
		ripe.Attribute{Name: "aut-num", Value: "AS64496"},
		ripe.Attribute{Name: "as-name", Value: "OTHER-AS"},
	)
	f.seed(fakeSource, "route", "192.0.2.0/24AS64496",
		ripe.Attribute{Name: "route", Value: "192.0.2.0/24"},
		ripe.Attribute{Name: "origin", Value: "AS64496"},
		ripe.Attribute{Name: "descr", Value: "Example route"},
	)
	f.seed(fakeSource, "person", "AA1-RIPE",
		ripe.Attribute{Name: "person", Value: "Example Person"},
		ripe.Attribute{Name: "nic-hdl", Value: "AA1-RIPE"},
	)
	f.seed(fakeSource, "mntner", "EXAMPLE-MNT",
		ripe.Attribute{Name: "mntner", Value: "EXAMPLE-MNT"},
		ripe.Attribute{Name: "auth", Value: "MD5-PW", Comment: "Filtered"},
	)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{
			{
				Config: `data "ripe_aut_num" "test" {
  aut_num = "AS64496"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.ripe_aut_num.test", "id", "AS64496"),
					resource.TestCheckResourceAttr("data.ripe_aut_num.test", "source", fakeSource),
					resource.TestCheckResourceAttr("data.ripe_aut_num.test", "as_name", "EXAMPLE-AS"),
					resource.TestCheckResourceAttr("data.ripe_aut_num.test", "remarks.#", "2"),
					resource.TestCheckResourceAttr("data.ripe_aut_num.test", "remarks.0", "first # note"),
					resource.TestCheckResourceAttr("data.ripe_aut_num.test", "remarks.1", "second"),
					resource.TestCheckResourceAttr("data.ripe_aut_num.test", "mnt_by.0", "TEST-MNT"),
				),
			},
			{
				Config: `data "ripe_aut_num" "test" {
  aut_num = "AS64496"
  source  = "TEST-NONAUTH"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.ripe_aut_num.test", "source", fakeOtherSource),
					resource.TestCheckResourceAttr("data.ripe_aut_num.test", "as_name", "OTHER-AS"),
				),
			},
			{
				Config: `data "ripe_route" "test" {
  route  = "192.0.2.0/24"
  origin = "AS64496"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.ripe_route.test", "id", "192.0.2.0/24AS64496"),
					resource.TestCheckResourceAttr("data.ripe_route.test", "descr.0", "Example route"),
				),
			},
			{
				Config: `data "ripe_person" "test" {
  nic_hdl = "AA1-RIPE"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.ripe_person.test", "person", "Example Person"),
					resource.TestCheckResourceAttr("data.ripe_person.test", "id", "AA1-RIPE"),
				),
			},
			{
				// The API filters auth, and the data source shows the value as the API gives it.
				Config: `data "ripe_mntner" "test" {
  mntner = "EXAMPLE-MNT"
}`,
				Check: resource.TestCheckResourceAttr("data.ripe_mntner.test", "auth.0", "MD5-PW # Filtered"),
			},
			{
				Config: `data "ripe_aut_num" "test" {
  aut_num = "AS64497"
}`,
				ExpectError: regexp.MustCompile(`(?s)RIPE object not found.*"aut-num".*"AS64497"`),
			},
		},
	})
}

func TestTypedDataSourceWithoutCredentials(t *testing.T) {
	f := newFakeRIPE(t)
	f.seed(fakeSource, "aut-num", "AS64496", ripe.Attribute{Name: "aut-num", Value: "AS64496"})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factoriesWith(ripe.Config{Source: fakeSource}),
		Steps: []resource.TestStep{{
			Config: `data "ripe_aut_num" "test" {
  aut_num = "AS64496"
}`,
			Check: resource.TestCheckResourceAttr("data.ripe_aut_num.test", "id", "AS64496"),
		}},
	})
}

func TestRoaDataSource(t *testing.T) {
	db := newFakeRIPE(t)
	roas := newFakeRPKI(t)
	roas.seed("AS64496", "192.0.2.0/24", 24)
	roas.seed("AS64496", "192.0.2.0/24", 26)
	factories := bothFakes(db, roas, ripe.Config{Source: fakeSource}, rpki.Config{APIKey: fakeRPKIKey})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: `data "ripe_roa" "test" {
  asn    = "AS64496"
  prefix = "192.0.2.0/24"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.ripe_roa.test", "id", "AS64496:192.0.2.0/24:24"),
					resource.TestCheckResourceAttr("data.ripe_roa.test", "max_length", "24"),
					resource.TestCheckResourceAttrSet("data.ripe_roa.test", "number_of_valids_caused"),
				),
			},
			{
				Config: `data "ripe_roa" "test" {
  asn        = "AS64496"
  prefix     = "192.0.2.0/24"
  max_length = 26
}`,
				Check: resource.TestCheckResourceAttr("data.ripe_roa.test", "id", "AS64496:192.0.2.0/24:26"),
			},
			{
				Config: `data "ripe_roa" "test" {
  asn        = "AS64496"
  prefix     = "192.0.2.0/24"
  max_length = 25
}`,
				ExpectError: regexp.MustCompile(`ROA not found`),
			},
			{
				Config: `data "ripe_roa" "test" {
  asn    = "AS64500"
  prefix = "192.0.2.0/24"
}`,
				ExpectError: regexp.MustCompile(`ROA not found`),
			},
		},
	})
}

func TestRoaDataSourceMissingKey(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRPKI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factoriesWith(rpki.Config{}),
		Steps: []resource.TestStep{{
			Config: `data "ripe_roa" "test" {
  asn    = "AS64496"
  prefix = "192.0.2.0/24"
}`,
			ExpectError: regexp.MustCompile(`(?s)rpki_api_key.*RIPE_RPKI_API_KEY`),
		}},
	})
}

func TestTypedDataSourceFilteredSource(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRIPE(t)
	f.seed(fakeSource, "mntner", "EXAMPLE-MNT",
		ripe.Attribute{Name: "mntner", Value: "EXAMPLE-MNT"},
		ripe.Attribute{Name: "source", Value: fakeSource},
	)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factoriesWith(ripe.Config{Source: fakeSource}),
		Steps: []resource.TestStep{{
			Config: `data "ripe_mntner" "test" {
  mntner = "EXAMPLE-MNT"
}`,
			Check: resource.TestCheckResourceAttr("data.ripe_mntner.test", "source", fakeSource),
		}},
	})
}
