package provider

import (
	"fmt"
	"regexp"
	"slices"
	"testing"

	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/willhaben/terraform-provider-ripe/internal/rpki"
)

func roaConfig(asn, prefix string, maxLength int) string {
	extra := ""
	if maxLength > 0 {
		extra = fmt.Sprintf("  max_length = %d\n", maxLength)
	}
	return fmt.Sprintf("resource \"ripe_roa\" \"test\" {\n  asn    = %q\n  prefix = %q\n%s}\n", asn, prefix, extra)
}

func checkROA(f *fakeRPKI, asn, prefix string, maxLength int, want bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if got := f.has(asn, prefix, maxLength); got != want {
			return fmt.Errorf("ROA %s %s %d present = %v, want %v", asn, prefix, maxLength, got, want)
		}
		return nil
	}
}

func checkNoROA(f *fakeRPKI) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if n := f.count(); n != 0 {
			return fmt.Errorf("fake server has %d ROAs after destroy", n)
		}
		return nil
	}
}

func TestRoaCoverage(t *testing.T) {
	var resp fwresource.SchemaResponse
	(&roaResource{}).Schema(t.Context(), fwresource.SchemaRequest{}, &resp)
	attrs := resp.Schema.Attributes
	want := append([]string{idAttr}, roaFields...)
	for _, name := range want {
		if _, ok := attrs[name]; !ok {
			t.Errorf("schema has no attribute %s", name)
		}
	}
	for name := range attrs {
		if !slices.Contains(want, name) {
			t.Errorf("schema has the attribute %s that is not a ROA field", name)
		}
	}
	for _, name := range []string{"asn", "prefix"} {
		if !attrs[name].IsRequired() {
			t.Errorf("%s must be required", name)
		}
	}
	if a := attrs["max_length"]; !a.IsOptional() || !a.IsComputed() {
		t.Error("max_length must be optional and computed")
	}
	for _, name := range []string{"number_of_valids_caused", "number_of_invalids_caused"} {
		if a, ok := attrs[name].(schema.Int64Attribute); !ok || !a.Computed || a.Optional || a.Required {
			t.Errorf("%s must be computed only", name)
		}
	}
}

func TestRoaLifecycleDefaultMaxLength(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRPKI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkNoROA(f),
		Steps: []resource.TestStep{
			{
				Config: roaConfig("AS64496", "192.0.2.0/24", 0),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("ripe_roa.test", "id", "AS64496:192.0.2.0/24:24"),
					resource.TestCheckResourceAttr("ripe_roa.test", "max_length", "24"),
					resource.TestCheckResourceAttr("ripe_roa.test", "number_of_valids_caused", "2"),
					resource.TestCheckResourceAttr("ripe_roa.test", "number_of_invalids_caused", "1"),
					checkROA(f, "AS64496", "192.0.2.0/24", 24, true),
				),
			},
			{
				Config: roaConfig("AS64496", "192.0.2.0/24", 0),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:      "ripe_roa.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestRoaLifecycleIPv6(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRPKI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkNoROA(f),
		Steps: []resource.TestStep{
			{
				Config: roaConfig("AS64496", "2001:db8::/32", 48),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("ripe_roa.test", "id", "AS64496:2001:db8::/32:48"),
					checkROA(f, "AS64496", "2001:db8::/32", 48, true),
				),
			},
			{
				ResourceName:      "ripe_roa.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestRoaReplaceOnChange(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRPKI(t)
	replace := func(action plancheck.PlanCheck) resource.ConfigPlanChecks {
		return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{action}}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkNoROA(f),
		Steps: []resource.TestStep{
			{Config: roaConfig("AS64496", "192.0.2.0/24", 0)},
			{
				Config:           roaConfig("AS64496", "192.0.2.0/24", 26),
				ConfigPlanChecks: replace(plancheck.ExpectResourceAction("ripe_roa.test", plancheck.ResourceActionReplace)),
				Check: resource.ComposeAggregateTestCheckFunc(
					checkROA(f, "AS64496", "192.0.2.0/24", 24, false),
					checkROA(f, "AS64496", "192.0.2.0/24", 26, true),
				),
			},
			{
				// Removing max_length returns it to the prefix length, which is a change.
				Config:           roaConfig("AS64496", "192.0.2.0/24", 0),
				ConfigPlanChecks: replace(plancheck.ExpectResourceAction("ripe_roa.test", plancheck.ResourceActionReplace)),
				Check:            checkROA(f, "AS64496", "192.0.2.0/24", 24, true),
			},
			{
				Config:           roaConfig("AS64497", "192.0.2.0/24", 0),
				ConfigPlanChecks: replace(plancheck.ExpectResourceAction("ripe_roa.test", plancheck.ResourceActionReplace)),
				Check: resource.ComposeAggregateTestCheckFunc(
					checkROA(f, "AS64496", "192.0.2.0/24", 24, false),
					checkROA(f, "AS64497", "192.0.2.0/24", 24, true),
				),
			},
			{
				// A longer prefix resets the default max_length to the new prefix length.
				Config:           roaConfig("AS64497", "192.0.2.0/25", 0),
				ConfigPlanChecks: replace(plancheck.ExpectResourceAction("ripe_roa.test", plancheck.ResourceActionReplace)),
				Check:            checkROA(f, "AS64497", "192.0.2.0/25", 25, true),
			},
		},
	})
}

func TestRoaDriftWhenRemoved(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRPKI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkNoROA(f),
		Steps: []resource.TestStep{
			{Config: roaConfig("AS64496", "192.0.2.0/24", 0)},
			{
				PreConfig: func() { f.drop("AS64496", "192.0.2.0/24", 24) },
				Config:    roaConfig("AS64496", "192.0.2.0/24", 0),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("ripe_roa.test", plancheck.ResourceActionCreate)},
				},
				Check: checkROA(f, "AS64496", "192.0.2.0/24", 24, true),
			},
		},
	})
}

func TestRoaDestroyWhenAlreadyGone(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRPKI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkNoROA(f),
		Steps: []resource.TestStep{
			{Config: roaConfig("AS64496", "192.0.2.0/24", 0)},
			{
				PreConfig: func() { f.drop("AS64496", "192.0.2.0/24", 24) },
				Config:    "# no resources\n",
			},
		},
	})
}

func TestRoaExistingROAFails(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRPKI(t)
	f.seed("AS64496", "192.0.2.0/24", 24)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{{
			Config:      roaConfig("AS64496", "192.0.2.0/24", 0),
			ExpectError: regexp.MustCompile(`(?s)already exists.*Import it`),
		}},
	})
	if f.publishCalls.Load() != 0 {
		t.Error("the provider must not publish a ROA that exists")
	}
}

func TestRoaImportExisting(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRPKI(t)
	f.seed("AS64496", "192.0.2.0/24", 26)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkNoROA(f),
		Steps: []resource.TestStep{
			{
				Config:             roaConfig("AS64496", "192.0.2.0/24", 26),
				ResourceName:       "ripe_roa.test",
				ImportState:        true,
				ImportStateId:      "AS64496:192.0.2.0/24:26",
				ImportStatePersist: true,
			},
			{
				Config: roaConfig("AS64496", "192.0.2.0/24", 26),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

func TestRoaImportInvalidID(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRPKI(t)
	for _, id := range []string{"AS64496", "AS64496:192.0.2.0/24", "64496:192.0.2.0/24:24", "AS64496:192.0.2.0/24:x", "AS64496:192.0.2.0/24:23"} {
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: f.factories(),
			Steps: []resource.TestStep{{
				Config:        roaConfig("AS64496", "192.0.2.0/24", 0),
				ResourceName:  "ripe_roa.test",
				ImportState:   true,
				ImportStateId: id,
				ExpectError:   regexp.MustCompile(`Invalid import id`),
			}},
		})
	}
}

func TestRoaValidation(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRPKI(t)
	cases := map[string]struct {
		config string
		want   string
	}{
		"lower case asn":   {roaConfig("as64496", "192.0.2.0/24", 0), `Invalid AS number`},
		"bare asn":         {roaConfig("64496", "192.0.2.0/24", 0), `Invalid AS number`},
		"host bits":        {roaConfig("AS64496", "192.0.2.1/24", 0), `canonical form`},
		"not a prefix":     {roaConfig("AS64496", "192.0.2.0", 0), `not a valid prefix`},
		"short max length": {roaConfig("AS64496", "192.0.2.0/24", 20), `max_length must be between 24 and 32`},
		"long max length":  {roaConfig("AS64496", "192.0.2.0/24", 33), `max_length must be between 24 and 32`},
		"ipv6 max length":  {roaConfig("AS64496", "2001:db8::/32", 129), `max_length must be between 32 and 128`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: f.factories(),
				Steps:                    []resource.TestStep{{Config: tc.config, ExpectError: regexp.MustCompile(tc.want), PlanOnly: true}},
			})
		})
	}
}

func TestRoaAPIErrorIsShown(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRPKI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{{
			Config:      roaConfig("AS64496", fakeRPKIForbiddenPrefix, 0),
			ExpectError: regexp.MustCompile(`not a holder of the prefix`),
		}},
	})
}

func TestRoaParallelPublishIsSerialised(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRPKI(t)
	config := ""
	for i := range 5 {
		config += fmt.Sprintf("resource \"ripe_roa\" \"r%d\" {\n  asn    = \"AS64496\"\n  prefix = \"192.0.2.%d/32\"\n}\n", i, i)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkNoROA(f),
		Steps: []resource.TestStep{{
			Config: config,
			Check: func(*terraform.State) error {
				if f.count() != 5 {
					return fmt.Errorf("fake server has %d ROAs, want 5", f.count())
				}
				if f.publishCalls.Load() != 5 {
					return fmt.Errorf("publish calls = %d, want 5", f.publishCalls.Load())
				}
				if m := f.maxInFlight.Load(); m != 1 {
					return fmt.Errorf("max parallel publish calls = %d", m)
				}
				return nil
			},
		}},
	})
}

func TestRoaMissingKey(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRPKI(t)
	// The key that the hook sets is empty, so the provider has no key.
	factories := f.factoriesWith(rpki.Config{})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config:      roaConfig("AS64496", "192.0.2.0/24", 0),
			ExpectError: regexp.MustCompile(`(?s)rpki_api_key.*RIPE_RPKI_API_KEY`),
		}},
	})
}

func TestRoaKeyFromEnvironment(t *testing.T) {
	clearProviderEnv(t)
	t.Setenv(envRPKIAPIKey, fakeRPKIKey)
	f := newFakeRPKI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factoriesWith(rpki.Config{}),
		CheckDestroy:             checkNoROA(f),
		Steps:                    []resource.TestStep{{Config: roaConfig("AS64496", "192.0.2.0/24", 0)}},
	})
}

func TestRoaKeyFromProviderBlock(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRPKI(t)
	config := fmt.Sprintf("provider \"ripe\" {\n  rpki_api_key = %q\n}\n", fakeRPKIKey) + roaConfig("AS64496", "192.0.2.0/24", 0)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factoriesWith(rpki.Config{}),
		CheckDestroy:             checkNoROA(f),
		Steps:                    []resource.TestStep{{Config: config}},
	})
}

func TestRoaWrongKeyShowsNoKey(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRPKI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factoriesWith(rpki.Config{APIKey: "wrong-key-value"}),
		Steps: []resource.TestStep{{
			Config:      roaConfig("AS64496", "192.0.2.0/24", 0),
			ExpectError: regexp.MustCompile(`status 401`),
		}},
	})
}

func TestRoaInvalidRPKIEndpoint(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRPKI(t)
	config := "provider \"ripe\" {\n  rpki_endpoint = \"http://my.ripe.net/api/rpki\"\n}\n" + roaConfig("AS64496", "192.0.2.0/24", 0)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps:                    []resource.TestStep{{Config: config, ExpectError: regexp.MustCompile(`(?s)Invalid rpki_endpoint.*https`), PlanOnly: true}},
	})
}
