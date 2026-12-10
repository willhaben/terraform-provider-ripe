package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/willhaben/terraform-provider-ripe/internal/ripe"
)

// seed stores an object in the fake server without a Terraform resource.
func (f *fakeRIPE) seed(source, objType, key string, attrs ...ripe.Attribute) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objects[storeKey(source, objType, key)] = attrs
}

func TestObjectDataSource(t *testing.T) {
	f := newFakeRIPE(t)
	f.seed(fakeSource, "aut-num", "AS64496",
		ripe.Attribute{Name: "aut-num", Value: "AS64496"},
		ripe.Attribute{Name: "as-name", Value: "EXAMPLE-AS"},
		ripe.Attribute{Name: "remarks", Value: "first", Comment: "note"},
		ripe.Attribute{Name: "mnt-by", Value: "TEST-MNT"},
		ripe.Attribute{Name: "remarks", Value: "second"},
		ripe.Attribute{Name: "source", Value: "TEST"},
	)
	f.seed(fakeOtherSource, "aut-num", "AS64496",
		ripe.Attribute{Name: "aut-num", Value: "AS64496"},
		ripe.Attribute{Name: "as-name", Value: "OTHER-AS"},
	)
	f.seed(fakeSource, "route", "192.0.2.0/24AS64496",
		ripe.Attribute{Name: "route", Value: "192.0.2.0/24"},
		ripe.Attribute{Name: "origin", Value: "AS64496"},
	)

	const addr = "data.ripe_object.test"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{
			{
				Config: `data "ripe_object" "test" {
  type = "aut-num"
  key  = "AS64496"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", "AS64496"),
					resource.TestCheckResourceAttr(addr, "primary_key", "AS64496"),
					resource.TestCheckResourceAttr(addr, "source", fakeSource),
					resource.TestCheckResourceAttr(addr, "attributes.#", "6"),
					resource.TestCheckResourceAttr(addr, "attributes.0.name", "aut-num"),
					resource.TestCheckResourceAttr(addr, "attributes.1.value", "EXAMPLE-AS"),
					resource.TestCheckResourceAttr(addr, "attributes.2.name", "remarks"),
					resource.TestCheckResourceAttr(addr, "attributes.2.value", "first"),
					resource.TestCheckResourceAttr(addr, "attributes.2.comment", "note"),
					resource.TestCheckResourceAttr(addr, "attributes.3.name", "mnt-by"),
					resource.TestCheckResourceAttr(addr, "attributes.4.value", "second"),
					resource.TestCheckResourceAttr(addr, "attributes.4.comment", ""),
				),
			},
			{
				Config: `data "ripe_object" "test" {
  type   = "aut-num"
  key    = "AS64496"
  source = "TEST-NONAUTH"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "source", fakeOtherSource),
					resource.TestCheckResourceAttr(addr, "attributes.1.value", "OTHER-AS"),
				),
			},
			{
				Config: `data "ripe_object" "test" {
  type = "route"
  key  = "192.0.2.0/24AS64496"
}`,
				Check: resource.TestCheckResourceAttr(addr, "primary_key", "192.0.2.0/24AS64496"),
			},
			{
				Config: `data "ripe_object" "test" {
  type = "aut-num"
  key  = "AS64497"
}`,
				ExpectError: regexp.MustCompile(`(?s)RIPE object not found.*"aut-num".*"AS64497"`),
			},
		},
	})
}

func TestObjectDataSourceWithoutCredentials(t *testing.T) {
	f := newFakeRIPE(t)
	f.seed(fakeSource, "aut-num", "AS64496", ripe.Attribute{Name: "aut-num", Value: "AS64496"})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factoriesWith(ripe.Config{Source: fakeSource}),
		Steps: []resource.TestStep{{
			Config: `data "ripe_object" "test" {
  type = "aut-num"
  key  = "AS64496"
}`,
			Check: resource.TestCheckResourceAttr("data.ripe_object.test", "attributes.#", "1"),
		}},
	})
}

func TestObjectDataSourceFilteredSource(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRIPE(t)
	f.seed(fakeSource, "mntner", "EXAMPLE-MNT",
		ripe.Attribute{Name: "mntner", Value: "EXAMPLE-MNT"},
		ripe.Attribute{Name: "source", Value: fakeSource},
	)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factoriesWith(ripe.Config{Source: fakeSource}),
		Steps: []resource.TestStep{{
			Config: `data "ripe_object" "test" {
  type = "mntner"
  key  = "EXAMPLE-MNT"
}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.ripe_object.test", "attributes.1.value", fakeSource),
				resource.TestCheckResourceAttr("data.ripe_object.test", "attributes.1.comment", ""),
			),
		}},
	})
}
