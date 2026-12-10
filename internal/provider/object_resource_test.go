package provider

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/willhaben/terraform-provider-ripe/internal/ripe"
)

// checkStored compares the stored values of one attribute with want.
func checkStored(f *fakeRIPE, objType, key, name string, want ...string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		got := f.values(objType, key, name)
		if !slices.Equal(got, want) {
			return fmt.Errorf("stored %s %s %s = %q, want %q", objType, key, name, got, want)
		}
		return nil
	}
}

// checkStateHasNo fails when any attribute in the state holds text.
func checkStateHasNo(text string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for name, rs := range s.RootModule().Resources {
			for k, v := range rs.Primary.Attributes {
				if strings.Contains(v, text) {
					return fmt.Errorf("%s.%s holds %q", name, k, text)
				}
			}
		}
		return nil
	}
}

func checkEmpty(f *fakeRIPE) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if n := f.count(); n != 0 {
			return fmt.Errorf("fake server has %d objects after destroy", n)
		}
		return nil
	}
}

func autNumConfig(asName string, remarks ...string) string {
	return fmt.Sprintf(`
resource "ripe_aut_num" "test" {
  aut_num = "as64500"
  as_name = %q
  remarks = %s
  admin_c = ["FK1-TEST"]
  tech_c  = ["FK1-TEST"]
  mnt_by  = ["TEST-MNT"]
}
`, asName, hclList(remarks))
}

func hclList(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		q[i] = fmt.Sprintf("%q", s)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

func TestResourceAutNumLifecycle(t *testing.T) {
	f := newFakeRIPE(t)
	const name = "ripe_aut_num.test"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{
			{
				// The server changes case, spacing and comments. The plan after apply must stay empty.
				Config: autNumConfig("EXAMPLE-AS", "first   remark", "second # with comment"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "AS64500"),
					resource.TestCheckResourceAttr(name, "aut_num", "as64500"),
					resource.TestCheckResourceAttr(name, "source", fakeSource),
					resource.TestCheckResourceAttr(name, "status", "OTHER"),
					resource.TestCheckResourceAttr(name, "remarks.0", "first   remark"),
					resource.TestCheckResourceAttrSet(name, "created"),
					resource.TestCheckResourceAttrSet(name, "last_modified"),
					checkStored(f, "aut-num", "AS64500", "remarks", "first remark", "second"),
					checkStored(f, "aut-num", "AS64500", "source", fakeSource),
				),
			},
			{
				ResourceName:            name,
				ImportState:             true,
				ImportStateId:           "AS64500",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"aut_num", "remarks"},
			},
			{
				Config: autNumConfig("EXAMPLE-AS", "changed"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate)},
				},
				Check: checkStored(f, "aut-num", "AS64500", "remarks", "changed"),
			},
			{
				// A change outside Terraform shows up as drift.
				PreConfig:          func() { f.setValue("aut-num", "AS64500", "as-name", "OTHER-AS") },
				Config:             autNumConfig("EXAMPLE-AS", "changed"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: autNumConfig("EXAMPLE-AS", "changed"),
				Check:  checkStored(f, "aut-num", "AS64500", "as-name", "EXAMPLE-AS"),
			},
			{
				// Read removes an object that is gone, so the plan creates it again.
				PreConfig:          func() { f.remove("aut-num", "AS64500") },
				Config:             autNumConfig("EXAMPLE-AS", "changed"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// TestResourceLookupLag checks that a lookup right after a write does not drop the resource, while RIPE does not show the object yet.
func TestResourceLookupLag(t *testing.T) {
	lookupLagPoll = time.Millisecond
	t.Cleanup(func() { lookupLagPoll = time.Second })
	f := newFakeRIPE(t)
	f.lag = 3
	const name = "ripe_aut_num.test"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{
			{
				// The refresh and the plan after the apply see 404 three times. The resource must stay.
				Config: autNumConfig("EXAMPLE-AS", "one"),
				Check:  resource.TestCheckResourceAttr(name, "id", "AS64500"),
			},
			{
				Config:   autNumConfig("EXAMPLE-AS", "one"),
				PlanOnly: true,
			},
		},
	})
}

// TestResourceImportKeyCase checks that an import with a lower case key stores the key as the API returns it.
func TestResourceImportKeyCase(t *testing.T) {
	f := newFakeRIPE(t)
	const name = "ripe_aut_num.test"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{
			{Config: autNumConfig("EXAMPLE-AS", "one")},
			{
				ResourceName:  name,
				ImportState:   true,
				ImportStateId: "as64500",
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if got := states[0].ID; got != "AS64500" {
						return fmt.Errorf("imported id = %q, want AS64500", got)
					}
					return nil
				},
			},
		},
	})
}

func TestResourceServerSetAttributes(t *testing.T) {
	f := newFakeRIPE(t)
	const name = "ripe_aut_num.test"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{
			{
				Config: autNumConfig("EXAMPLE-AS", "first") + "\n" + `resource "ripe_inetnum" "bad" {
  inetnum        = "192.0.2.0 - 192.0.2.255"
  netname        = "EXAMPLE"
  country        = ["AT"]
  admin_c        = ["FK1-TEST"]
  tech_c         = ["FK1-TEST"]
  status         = "ASSIGNED PA"
  mnt_by         = ["TEST-MNT"]
  sponsoring_org = "ORG-EX1-TEST"
}`,
				ExpectError: regexp.MustCompile(`(?s)sponsoring_org.*(read-only|Computed)`),
			},
			{
				Config:      strings.Replace(autNumConfig("EXAMPLE-AS", "first"), `mnt_by  = ["TEST-MNT"]`, `mnt_by  = ["TEST-MNT"]`+"\n  status  = \"ASSIGNED\"", 1),
				ExpectError: regexp.MustCompile(`(?s)status.*(read-only|Computed)`),
			},
			{
				Config: autNumConfig("EXAMPLE-AS", "first"),
				Check:  resource.TestCheckNoResourceAttr(name, "sponsoring_org"),
			},
			{
				// RIPE NCC sets sponsoring-org. The refresh stores it, and the plan stays empty.
				PreConfig: func() { f.addValue("aut-num", "AS64500", "sponsoring-org", "ORG-EX1-TEST") },
				Config:    autNumConfig("EXAMPLE-AS", "first"),
				Check:     resource.TestCheckResourceAttr(name, "sponsoring_org", "ORG-EX1-TEST"),
			},
			{
				// The update sends the attributes back, or the fake rejects it like RIPE does.
				Config: autNumConfig("EXAMPLE-AS", "changed"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					checkStored(f, "aut-num", "AS64500", "remarks", "changed"),
					checkStored(f, "aut-num", "AS64500", "sponsoring-org", "ORG-EX1-TEST"),
					checkStored(f, "aut-num", "AS64500", "status", "OTHER"),
					resource.TestCheckResourceAttr(name, "sponsoring_org", "ORG-EX1-TEST"),
				),
			},
			{
				Config:   autNumConfig("EXAMPLE-AS", "changed"),
				PlanOnly: true,
			},
		},
	})
}

const personBody = `
  address = ["Street 1"]
  phone   = ["+43 1 234 5678"]
  e_mail  = ["john@example.net"]
  mnt_by  = ["TEST-MNT"]
`

func TestResourcePersonAutoKey(t *testing.T) {
	f := newFakeRIPE(t)
	config := func(remark string) string {
		return fmt.Sprintf(`
resource "ripe_person" "computed" {
  person = "John Doe"
%s
}

resource "ripe_person" "auto" {
  person  = "Jane Doe"
  nic_hdl = "AUTO-1"
  remarks = [%q]
%s
}
`, personBody, remark, personBody)
	}
	handle := regexp.MustCompile(`^FK[0-9]+-TEST$`)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{
			{
				Config: config("one"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("ripe_person.computed", "id", handle),
					resource.TestCheckResourceAttrPair("ripe_person.computed", "id", "ripe_person.computed", "nic_hdl"),
					resource.TestMatchResourceAttr("ripe_person.auto", "id", handle),
					resource.TestCheckResourceAttr("ripe_person.auto", "nic_hdl", "AUTO-1"),
				),
			},
			{
				// The update uses the key from the server, not AUTO-1.
				Config: config("two"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("ripe_person.auto", plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("ripe_person.auto", "nic_hdl", "AUTO-1"),
					resource.TestCheckResourceAttr("ripe_person.auto", "remarks.0", "two"),
				),
			},
			{
				ResourceName:      "ripe_person.computed",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func routeConfig(origin string) string {
	return fmt.Sprintf(`
resource "ripe_route" "test" {
  route  = "192.0.2.0/24"
  origin = %q
  descr  = ["Example route"]
  mnt_by = ["TEST-MNT"]
}
`, origin)
}

func TestResourceRouteKey(t *testing.T) {
	f := newFakeRIPE(t)
	const name = "ripe_route.test"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{
			{
				Config: routeConfig("AS64500"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "192.0.2.0/24AS64500"),
					checkStored(f, "route", "192.0.2.0/24AS64500", "origin", "AS64500"),
				),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:  name,
				ImportState:   true,
				ImportStateId: "192.0.2.0/24",
				ExpectError:   regexp.MustCompile(`incorrect format`),
			},
			{
				Config: routeConfig("AS64501"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "192.0.2.0/24AS64501"),
					checkStored(f, "route", "192.0.2.0/24AS64500", "origin"),
					checkStored(f, "route", "192.0.2.0/24AS64501", "origin", "AS64501"),
				),
			},
		},
	})
}

func mntnerConfig(hash string, version int, remarks ...string) string {
	return fmt.Sprintf(`
resource "ripe_mntner" "test" {
  mntner          = "EXAMPLE-MNT"
  admin_c         = ["FK1-TEST"]
  upd_to          = ["noc@example.net"]
  mnt_by          = ["EXAMPLE-MNT"]
  remarks         = %s
  auth            = ["SSO noc@example.net"]
  auth_wo         = ["MD5-PW %s"]
  auth_wo_version = %d
}
`, hclList(remarks), hash, version)
}

func TestResourceMntnerWriteOnlyAuth(t *testing.T) {
	f := newFakeRIPE(t)
	const name = "ripe_mntner.test"
	const hash1, hash2 = "$1$salt$firsthash", "$1$salt$secondhash"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{
			{
				Config: mntnerConfig(hash1, 1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(name, "auth_wo.#"),
					resource.TestCheckResourceAttr(name, "auth.0", "SSO noc@example.net"),
					checkStateHasNo("hash"),
					checkStored(f, "mntner", "EXAMPLE-MNT", "auth", "SSO noc@example.net", "MD5-PW "+hash1),
				),
			},
			{
				Config: mntnerConfig(hash2, 2),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					checkStateHasNo("hash"),
					checkStored(f, "mntner", "EXAMPLE-MNT", "auth", "SSO noc@example.net", "MD5-PW "+hash2),
				),
			},
			{
				// Each PUT replaces the whole object, so it must send the write-only lines again.
				Config: mntnerConfig(hash2, 2, "new remark"),
				Check: resource.ComposeAggregateTestCheckFunc(
					checkStored(f, "mntner", "EXAMPLE-MNT", "remarks", "new remark"),
					checkStored(f, "mntner", "EXAMPLE-MNT", "auth", "SSO noc@example.net", "MD5-PW "+hash2),
				),
			},
			{
				ResourceName:            name,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth", "auth_wo_version"},
			},
		},
	})
}

// TestResourceNoOpUpdateKeepsLastModified checks that a PUT with no change leaves last_modified as it was, as RIPE does.
func TestResourceNoOpUpdateKeepsLastModified(t *testing.T) {
	f := newFakeRIPE(t)
	const name = "ripe_mntner.test"
	var before string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{
			{
				Config: mntnerConfig("$1$salt$hash", 1),
				Check: func(s *terraform.State) error {
					before = s.RootModule().Resources[name].Primary.Attributes["last_modified"]
					return nil
				},
			},
			{
				// The new version makes a PUT, but the object stays the same.
				Config: mntnerConfig("$1$salt$hash", 2),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrWith(name, "last_modified", func(got string) error {
						if got != before {
							return fmt.Errorf("last_modified = %q after a PUT with no change, want %q", got, before)
						}
						return nil
					}),
					func(*terraform.State) error {
						return checkStored(f, "mntner", "EXAMPLE-MNT", "last-modified", before)(nil)
					},
				),
			},
			{
				Config:   mntnerConfig("$1$salt$hash", 2),
				PlanOnly: true,
			},
		},
	})
}

func TestResourceMntnerNeedsAuth(t *testing.T) {
	f := newFakeRIPE(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "ripe_mntner" "test" {
  mntner  = "EXAMPLE-MNT"
  admin_c = ["FK1-TEST"]
  upd_to  = ["noc@example.net"]
  mnt_by  = ["EXAMPLE-MNT"]
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Set at least one value`),
			},
		},
	})
}

func TestResourceAPIError(t *testing.T) {
	f := newFakeRIPE(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{
			{
				// The server keeps one object per key, so the second create fails with the API message.
				Config: `
resource "ripe_as_set" "a" {
  as_set  = "AS-EXAMPLE"
  tech_c  = ["FK1-TEST"]
  admin_c = ["FK1-TEST"]
  mnt_by  = ["TEST-MNT"]
}

resource "ripe_as_set" "b" {
  as_set  = "as-example"
  tech_c  = ["FK1-TEST"]
  admin_c = ["FK1-TEST"]
  mnt_by  = ["TEST-MNT"]
}
`,
				ExpectError: regexp.MustCompile(`object already exists`),
			},
		},
	})
}

func TestResourcePersonAutoKeyWithLetters(t *testing.T) {
	f := newFakeRIPE(t)
	config := func(remark string) string {
		return fmt.Sprintf(`
resource "ripe_person" "letters" {
  person  = "Jane Doe"
  nic_hdl = "AUTO-1JS"
  remarks = [%q]
%s
}
`, remark, personBody)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{
			{
				Config: config("one"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("ripe_person.letters", "id", regexp.MustCompile(`^FK[0-9]+-TEST$`)),
					resource.TestCheckResourceAttr("ripe_person.letters", "nic_hdl", "AUTO-1JS"),
				),
			},
			{Config: config("one"), PlanOnly: true},
			{Config: config("two"), Check: resource.TestCheckResourceAttr("ripe_person.letters", "remarks.0", "two")},
		},
	})
}

func TestResourceKeyCertX509AutoKey(t *testing.T) {
	f := newFakeRIPE(t)
	config := func(remark string) string {
		return fmt.Sprintf(`
resource "ripe_key_cert" "x509" {
  key_cert = "AUTO-1"
  certif   = ["-----BEGIN CERTIFICATE-----", "MIIB", "-----END CERTIFICATE-----"]
  remarks  = [%q]
  mnt_by   = ["TEST-MNT"]
}
`, remark)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{
			{
				Config: config("one"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("ripe_key_cert.x509", "id", regexp.MustCompile(`^X509-[0-9]+$`)),
					resource.TestCheckResourceAttr("ripe_key_cert.x509", "key_cert", "AUTO-1"),
				),
			},
			{Config: config("one"), PlanOnly: true},
			{Config: config("two"), Check: resource.TestCheckResourceAttr("ripe_key_cert.x509", "remarks.0", "two")},
			{Config: config("two"), PlanOnly: true},
		},
	})
}

func TestResourceMntnerFilteredSource(t *testing.T) {
	f := newFakeRIPE(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{
			{
				Config: mntnerConfig("$1$salt$hash", 1),
			},
			{
				// RIPE adds the comment Filtered to source on read. The refresh must not plan a replace.
				PreConfig: func() { f.unmatchedKey = true },
				Config:    mntnerConfig("$1$salt$hash", 1),
				PlanOnly:  true,
			},
			{
				Config: mntnerConfig("$1$salt$hash", 1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("ripe_mntner.test", "source", fakeSource),
					checkStateHasNo("Filtered"),
				),
			},
			{
				PreConfig: func() { f.unmatchedKey = false },
				Config:    mntnerConfig("$1$salt$hash", 1),
				PlanOnly:  true,
			},
		},
	})
}

// TestResourceRewrittenKeys checks that a key that RIPE rewrites does not plan a replace, and that an import stores the API value.
func TestResourceRewrittenKeys(t *testing.T) {
	const common = `
  admin_c = ["FK1-TEST"]
  tech_c  = ["FK1-TEST"]
  mnt_by  = ["TEST-MNT"]
`
	tests := []struct {
		name, resType, attrName, config, id, apiKey string
	}{
		{
			name: "inetnum", resType: "ripe_inetnum", attrName: "inetnum", id: "192.0.2.0 - 192.0.2.255", apiKey: "192.0.2.0 - 192.0.2.255",
			config: `
resource "ripe_inetnum" "test" {
  inetnum = "192.0.2.0/24"
  netname = "EXAMPLE-NET"
  country = ["AT"]
  status  = "ASSIGNED PA"` + common + `}`,
		},
		{
			name: "inet6num", resType: "ripe_inet6num", attrName: "inet6num", id: "2001:db8::/32", apiKey: "2001:db8::/32",
			config: `
resource "ripe_inet6num" "test" {
  inet6num = "2001:db8:0:0::/32"
  netname  = "EXAMPLE-NET"
  country  = ["AT"]
  status   = "ASSIGNED"` + common + `}`,
		},
		{
			name: "domain", resType: "ripe_domain", attrName: "domain", id: "2.0.192.in-addr.arpa", apiKey: "2.0.192.in-addr.arpa",
			config: `
resource "ripe_domain" "test" {
  domain  = "2.0.192.in-addr.arpa."
  zone_c  = ["FK1-TEST"]
  nserver = ["ns1.example.net"]` + common + `}`,
		},
		{
			name: "first attribute comment", resType: "ripe_aut_num", attrName: "aut_num", id: "AS64500", apiKey: "AS64500",
			config: `
resource "ripe_aut_num" "test" {
  aut_num = "AS64500 # main AS"
  as_name = "EXAMPLE-AS"` + common + `}`,
		},
		{
			name: "AS leading zeros", resType: "ripe_aut_num", attrName: "aut_num", id: "AS65536", apiKey: "AS65536",
			config: `
resource "ripe_aut_num" "test" {
  aut_num = "AS065536"
  as_name = "EXAMPLE-AS"` + common + `}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeRIPE(t)
			addr := tt.resType + ".test"
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: f.factories(),
				CheckDestroy:             checkEmpty(f),
				Steps: []resource.TestStep{
					{
						Config: tt.config,
						Check:  resource.TestCheckResourceAttr(addr, "id", tt.id),
					},
					{
						// The second plan must be empty, so the key is not replaced.
						Config:   tt.config,
						PlanOnly: true,
					},
					{
						ResourceName:  addr,
						ImportState:   true,
						ImportStateId: tt.id,
						ImportStateCheck: func(states []*terraform.InstanceState) error {
							if got := states[0].Attributes[tt.attrName]; got != tt.apiKey {
								return fmt.Errorf("imported %s = %q, want %q", tt.attrName, got, tt.apiKey)
							}
							return nil
						},
					},
				},
			})
		})
	}
}

func valueRewriteConfig(remark string) string {
	return fmt.Sprintf(`
resource "ripe_domain" "test" {
  domain  = "2.0.192.in-addr.arpa"
  descr   = ["cafe\u0301 a\u00adb"]
  remarks = [%q]
  zone_c  = ["FK1-TEST"]
  nserver = ["ns1.example.net."]
  admin_c = ["FK1-TEST"]
  tech_c  = ["FK1-TEST"]
  mnt_by  = ["TEST-MNT"]
}
`, remark)
}

// TestResourceValueRewrites checks that the value conversions of RIPE show no drift, and that a case change in free text does.
func TestResourceValueRewrites(t *testing.T) {
	f := newFakeRIPE(t)
	const name = "ripe_domain.test"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{
			{
				Config: valueRewriteConfig("Mixed Case"),
				Check: resource.ComposeAggregateTestCheckFunc(
					checkStored(f, "domain", "2.0.192.in-addr.arpa", "nserver", "ns1.example.net"),
					checkStored(f, "domain", "2.0.192.in-addr.arpa", "descr", "caf\u00e9 a-b"),
				),
			},
			{
				Config:   valueRewriteConfig("Mixed Case"),
				PlanOnly: true,
			},
			{
				PreConfig:          func() { f.setValue("domain", "2.0.192.in-addr.arpa", "remarks", "mixed case") },
				Config:             valueRewriteConfig("Mixed Case"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: valueRewriteConfig("Mixed Case"),
				Check:  resource.TestCheckResourceAttr(name, "remarks.0", "Mixed Case"),
			},
		},
	})
}

func TestResourceCreateExistingObject(t *testing.T) {
	f := newFakeRIPE(t)
	f.seed(fakeSource, "aut-num", "AS64500", ripe.Attribute{Name: "aut-num", Value: "AS64500"})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{{
			Config:      autNumConfig("EXAMPLE-AS", "remark"),
			ExpectError: regexp.MustCompile(`(?s)status 409.*already exists`),
		}},
	})
}

func TestAddRipeWarnings(t *testing.T) {
	var diags diag.Diagnostics
	addRipeWarnings(&diags, []ripe.Message{{Severity: "Warning", Text: "first"}, {Severity: "Warning", Text: "second"}})
	if len(diags) != 2 || diags.HasError() || diags.WarningsCount() != 2 {
		t.Fatalf("diags = %v", diags)
	}
	if diags[0].Detail() != "first" || diags[1].Detail() != "second" {
		t.Errorf("details = %q, %q", diags[0].Detail(), diags[1].Detail())
	}
}

// A warning in a successful answer must not break create, read, update and delete.
func TestResourceLifecycleWithWarnings(t *testing.T) {
	f := newFakeRIPE(t)
	f.warning = "The ds-rdata value is not valid"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{
			{Config: autNumConfig("EXAMPLE-AS")},
			{Config: autNumConfig("OTHER-AS")},
		},
	})
}

func inet6numConfig(status, size string) string {
	sizeLine := ""
	if size != "" {
		sizeLine = fmt.Sprintf("assignment_size = %q\n", size)
	}
	return fmt.Sprintf(`
resource "ripe_inet6num" "test" {
  inet6num = "2001:db8::/32"
  netname  = "EXAMPLE-NET"
  country  = ["AT"]
  status   = %q
  %s
  admin_c  = ["FK1-TEST"]
  tech_c   = ["FK1-TEST"]
  mnt_by   = ["TEST-MNT"]
}
`, status, sizeLine)
}

func TestResourceInet6numReplaceOnChange(t *testing.T) {
	f := newFakeRIPE(t)
	const name = "ripe_inet6num.test"
	action := func(a plancheck.ResourceActionType) resource.ConfigPlanChecks {
		return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, a)}}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{
			{Config: inet6numConfig("ASSIGNED", "48")},
			{Config: inet6numConfig("ASSIGNED", "48"), ConfigPlanChecks: action(plancheck.ResourceActionNoop)},
			// A case-only change in the configuration is an update, not a replace.
			{Config: inet6numConfig("assigned", "48"), ConfigPlanChecks: action(plancheck.ResourceActionUpdate)},
			{Config: inet6numConfig("ALLOCATED-BY-LIR", "48"), ConfigPlanChecks: action(plancheck.ResourceActionDestroyBeforeCreate)},
			{Config: inet6numConfig("ALLOCATED-BY-LIR", "64"), ConfigPlanChecks: action(plancheck.ResourceActionDestroyBeforeCreate)},
			{Config: inet6numConfig("ALLOCATED-BY-LIR", ""), ConfigPlanChecks: action(plancheck.ResourceActionDestroyBeforeCreate)},
		},
	})
}

func TestResourceRoleRejectsNicHdlOfPerson(t *testing.T) {
	f := newFakeRIPE(t)
	config := `
resource "ripe_person" "test" {
  person  = "John Doe"
  nic_hdl = "TST1-TEST"
  address = ["Street 1"]
  phone   = ["+43 1 234 5678"]
  e_mail  = ["john@example.net"]
  mnt_by  = ["TEST-MNT"]
}

resource "ripe_role" "test" {
  role       = "Ops Team"
  nic_hdl    = "TST1-TEST"
  address    = ["Street 1"]
  e_mail     = ["ops@example.net"]
  admin_c    = ["OTHER1-TEST"]
  tech_c     = ["OTHER1-TEST"]
  mnt_by     = ["TEST-MNT"]
  depends_on = [ripe_person.test]
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{{
			Config:      config,
			ExpectError: regexp.MustCompile(`does not allow its reuse`),
		}},
	})
}

// seedObject stores an object through the fake API, with the reference checks off.
// checkSeedsLeft fails unless the fake holds only the seeded objects after the destroy.
func checkSeedsLeft(f *fakeRIPE, n int) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if got := f.count(); got != n {
			return fmt.Errorf("fake server has %d objects after destroy, want the %d seeded ones", got, n)
		}
		return nil
	}
}

func seedObject(t *testing.T, f *fakeRIPE, objType, key string, attrs ...fakeAttr) {
	t.Helper()
	strict := f.strictRefs
	f.strictRefs = false
	defer func() { f.strictRefs = strict }()
	if got := fakeRequest(t, f, http.MethodPost, "/"+fakeSource+"/"+objType+"?password=secret", attrs...); got != http.StatusOK {
		t.Fatalf("seed %s %s: status %d", objType, key, got)
	}
}

func seedMntner(t *testing.T, f *fakeRIPE, name string) {
	t.Helper()
	seedObject(t, f, "mntner", name,
		fakeAttr{Name: "mntner", Value: name}, fakeAttr{Name: "admin-c", Value: "SEED-TEST"}, fakeAttr{Name: "upd-to", Value: "noc@example.net"},
		fakeAttr{Name: "auth", Value: "SSO noc@example.net"}, fakeAttr{Name: "mnt-by", Value: name}, fakeAttr{Name: "source", Value: fakeSource})
}

func autNumAttrs(asn, admin string) []fakeAttr {
	return []fakeAttr{
		{Name: "aut-num", Value: asn}, {Name: "as-name", Value: "SEED-AS"}, {Name: "admin-c", Value: admin},
		{Name: "tech-c", Value: admin}, {Name: "mnt-by", Value: "TEST-MNT"}, {Name: "source", Value: fakeSource},
	}
}

// TestResourceReferenceMustExist checks that a reference to a missing object fails with the attribute name.
func TestResourceReferenceMustExist(t *testing.T) {
	f := newFakeRIPE(t)
	f.strictRefs = true
	seedMntner(t, f, "TEST-MNT")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkSeedsLeft(f, 1),
		Steps: []resource.TestStep{
			{
				Config: autNumConfig("EXAMPLE-AS", "one"),
				// The terminal wraps the text, so the pattern allows any white space.
				ExpectError: regexp.MustCompile(`(?s)admin-c:\s+Unknown\s+object\s+referenced\s+FK1-TEST`),
			},
		},
	})
}

// TestResourceDeleteReferencedObject checks that RIPE refuses to delete an object that another object references.
func TestResourceDeleteReferencedObject(t *testing.T) {
	f := newFakeRIPE(t)
	f.strictRefs = true
	seedMntner(t, f, "TEST-MNT")
	const config = `
resource "ripe_person" "test" {
  person  = "John Doe"
  address = ["Street 1"]
  phone   = ["+43 1 234 5678"]
  e_mail  = ["john@example.net"]
  nic_hdl = "FK2-TEST"
  mnt_by  = ["TEST-MNT"]
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy:             checkSeedsLeft(f, 1),
		Steps: []resource.TestStep{
			{Config: config},
			{
				// Another object, made outside Terraform, references the person.
				PreConfig:   func() { seedObject(t, f, "aut-num", "AS64999", autNumAttrs("AS64999", "FK2-TEST")...) },
				Config:      config,
				Destroy:     true,
				ExpectError: regexp.MustCompile(`(?s)Cannot\s+delete.*referenced\s+from\s+other\s+objects`),
			},
			{
				PreConfig: func() { f.remove("aut-num", "AS64999") },
				Config:    config,
				PlanOnly:  true,
			},
		},
	})
}

// TestFakeReferenceRules checks the reference rules of the fake: an aut-num can be deleted while others reference it, and a person cannot.
func TestFakeReferenceRules(t *testing.T) {
	f := newFakeRIPE(t)
	seedMntner(t, f, "TEST-MNT")
	seedObject(t, f, "person", "FK3-TEST", personAttrs("FK3-TEST")...)
	seedObject(t, f, "aut-num", "AS64998", autNumAttrs("AS64998", "FK3-TEST")...)
	f.strictRefs = true
	const reason = "?password=secret&reason=test"
	if got := fakeRequest(t, f, http.MethodDelete, "/"+fakeSource+"/person/fk3-test"+reason); got != http.StatusBadRequest {
		t.Errorf("delete of a referenced person: status %d, want 400", got)
	}
	// An update with a missing reference fails.
	if got := fakeRequest(t, f, http.MethodPut, "/"+fakeSource+"/aut-num/AS64998?password=secret", autNumAttrs("AS64998", "NOPE-TEST")...); got != http.StatusBadRequest {
		t.Errorf("update with a missing reference: status %d, want 400", got)
	}
	// RIPE exempts an aut-num, and then nothing references the person.
	if got := fakeRequest(t, f, http.MethodDelete, "/"+fakeSource+"/aut-num/AS64998"+reason); got != http.StatusOK {
		t.Errorf("delete of an aut-num: status %d, want 200", got)
	}
	if got := fakeRequest(t, f, http.MethodDelete, "/"+fakeSource+"/person/FK3-TEST"+reason); got != http.StatusOK {
		t.Errorf("delete of an unreferenced person: status %d, want 200", got)
	}
}
