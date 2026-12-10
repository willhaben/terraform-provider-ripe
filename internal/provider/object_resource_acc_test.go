package provider

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// accHandle matches a nic-hdl in the TEST database, for example TAT1-TEST.
var accHandle = regexp.MustCompile(`^[A-Z]+[0-9]+-TEST$`)

// writeOnlyChecks skips the test on a Terraform version without write-only attributes.
var writeOnlyChecks = []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)}

// TestAccMntner sends the auth line only in auth_wo, so checkNoSecret proves that the write-only value never reaches the state.
func TestAccMntner(t *testing.T) {
	n := newAccNames()
	config := func(remark string) string {
		return strings.Replace(accMntnerConfig(n), "  auth_wo_version", fmt.Sprintf("  remarks         = [%q]\n  auth_wo_version", remark), 1)
	}
	const name = "ripe_mntner.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("one"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", n.mntner),
					resource.TestCheckResourceAttr(name, "source", accSource),
					resource.TestCheckResourceAttr(name, "remarks.0", "one"),
					resource.TestCheckNoResourceAttr(name, "auth_wo.#"),
					resource.TestCheckResourceAttrSet(name, "created"),
					checkNoSecret(envAPIKey, envTestAuth),
				),
			},
			{
				Config: config("two"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "remarks.0", "two"),
					checkNoSecret(envAPIKey, envTestAuth),
				),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateVerify: true,
				// RIPE never returns the auth lines, and a write-only value is never in the state.
				ImportStateVerifyIgnore: []string{"auth", "auth_wo_version"},
			},
		},
	})
}

// TestAccMntnerFilteredAuth checks that the filtered auth values from RIPE never replace the configured ones.
func TestAccMntnerFilteredAuth(t *testing.T) {
	n := newAccNames()
	config := func(remark string) string {
		return fmt.Sprintf(`
resource "ripe_mntner" "test" {
  mntner  = %[1]q
  admin_c = [%[2]q]
  upd_to  = ["tfacc@example.net"]
  mnt_by  = [%[1]q]
  auth    = [%[3]q]
  remarks = [%[4]q]
}
`, n.mntner, os.Getenv(envTestContact), os.Getenv(envTestAuth), remark)
	}
	const name = "ripe_mntner.test"
	authLine := os.Getenv(envTestAuth)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("one"),
				Check: resource.ComposeAggregateTestCheckFunc(
					checkStateHasNo("Filtered"),
					resource.TestCheckResourceAttrWith(name, "auth.0", func(got string) error {
						if got != authLine {
							return fmt.Errorf("auth.0 differs from the configured value")
						}
						return nil
					}),
				),
			},
			{
				// The refresh reads the filtered value from RIPE. The plan must stay empty.
				Config:   config("one"),
				PlanOnly: true,
			},
			{
				// The update sends the auth line again, and the filtered read does not change the state.
				Config: config("two"),
				Check: resource.ComposeAggregateTestCheckFunc(
					checkStateHasNo("Filtered"),
					resource.TestCheckResourceAttr(name, "remarks.0", "two"),
				),
			},
		},
	})
}

// TestAccMntnerDataSourceAuth checks that a read with the API key returns the real auth line, not the filtered one.
func TestAccMntnerDataSourceAuth(t *testing.T) {
	n := newAccNames()
	config := accMntnerConfig(n) + `
data "ripe_mntner" "read" {
  mntner     = ripe_mntner.test.mntner
  depends_on = [ripe_mntner.test]
}
`
	const name = "data.ripe_mntner.read"
	want := os.Getenv(envTestAuth)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "source", accSource),
					// The check functions report only the attribute key, never the value.
					resource.TestCheckResourceAttrWith(name, "auth.0", func(got string) error {
						if got != want {
							return fmt.Errorf("auth.0 differs from the configured auth line")
						}
						return nil
					}),
					resource.TestCheckResourceAttrWith(name, "auth.0", func(got string) error {
						if strings.Contains(got, "Filtered") {
							return fmt.Errorf("auth.0 is filtered")
						}
						return nil
					}),
					resource.TestCheckResourceAttrWith(name, "source", func(got string) error {
						if strings.Contains(got, "Filtered") {
							return fmt.Errorf("source has the Filtered comment")
						}
						return nil
					}),
				),
			},
		},
	})
}

func TestAccPerson(t *testing.T) {
	n := newAccNames()
	config := func(phone, remark string) string {
		return accMntnerConfig(n) + fmt.Sprintf(`
resource "ripe_person" "test" {
  person  = "Terraform Acceptance Test"
  address = ["Example Street 1", "Vienna"]
  phone   = [%q]
  e_mail  = ["tfacc@example.net"]
  mnt_by  = [ripe_mntner.test.mntner]
}

resource "ripe_person" "auto" {
  person  = "Terraform Acceptance Auto"
  nic_hdl = "AUTO-1"
  e_mail  = ["tfacc@example.net"]
  mnt_by  = [ripe_mntner.test.mntner]
  remarks = [%q]
}
`, phone, remark)
	}
	const comment = "acceptance test # end of line comment"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("+43 1 234 5678", comment),
				Check: resource.ComposeAggregateTestCheckFunc(
					// The key comes from the server.
					resource.TestMatchResourceAttr("ripe_person.test", "id", accHandle),
					resource.TestCheckResourceAttrPair("ripe_person.test", "id", "ripe_person.test", "nic_hdl"),
					// AUTO-1 stays in the state, and the id holds the real key.
					resource.TestMatchResourceAttr("ripe_person.auto", "id", accHandle),
					resource.TestCheckResourceAttr("ripe_person.auto", "nic_hdl", "AUTO-1"),
					// RIPE splits the comment from the value. The state keeps the configured text.
					resource.TestCheckResourceAttr("ripe_person.auto", "remarks.0", comment),
				),
			},
			{
				// The read joins the value and the comment again, so the plan is empty.
				Config:   config("+43 1 234 5678", comment),
				PlanOnly: true,
			},
			{
				Config: config("+43 1 234 5679", "changed"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("ripe_person.test", plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("ripe_person.auto", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("ripe_person.test", "phone.0", "+43 1 234 5679"),
					resource.TestCheckResourceAttr("ripe_person.auto", "remarks.0", "changed"),
					resource.TestCheckResourceAttr("ripe_person.auto", "nic_hdl", "AUTO-1"),
				),
			},
			{
				ResourceName:      "ripe_person.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccAsSet(t *testing.T) {
	n := newAccNames()
	config := func(remark string, members ...string) string {
		return accBaseConfig(n) + accAutNumConfig(n) + fmt.Sprintf(`
resource "ripe_as_set" "test" {
  # RIPE needs the parent aut-num of a hierarchical as-set name.
  depends_on = [ripe_aut_num.test]

  as_set  = %q
  descr   = ["Terraform acceptance test"]
  members = %s
  remarks = [%q]
  tech_c  = [ripe_person.test.nic_hdl]
  admin_c = [ripe_person.test.nic_hdl]
  mnt_by  = [ripe_mntner.test.mntner]
}
`, n.asSet, hclList(members), remark)
	}
	const name = "ripe_as_set.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accResourcePreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("one", "AS64500", "AS64501"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", n.asSet),
					resource.TestCheckResourceAttr(name, "members.#", "2"),
				),
			},
			{
				// The order of the members is part of the value.
				Config: config("two", "AS64501", "AS64500", "AS64502"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "members.0", "AS64501"),
					resource.TestCheckResourceAttr(name, "members.2", "AS64502"),
					resource.TestCheckResourceAttr(name, "remarks.0", "two"),
				),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccAutNum(t *testing.T) {
	n := newAccNames()
	config := func(remark string) string {
		return accBaseConfig(n) + strings.Replace(accAutNumConfig(n), "  mnt_by", fmt.Sprintf("  remarks = [%q]\n  mnt_by", remark), 1)
	}
	const name = "ripe_aut_num.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accResourcePreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("one"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", n.asn),
					resource.TestCheckResourceAttrSet(name, "status"),
				),
			},
			{
				Config: config("two"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(name, "remarks.0", "two"),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// accRouteTest runs the lifecycle of a route or route6 object with a prefix from the environment.
func accRouteTest(t *testing.T, resourceType, prefixEnv string) {
	n := newAccNames()
	prefix := os.Getenv(prefixEnv)
	keyAttr := strings.TrimPrefix(resourceType, "ripe_")
	config := func(descr string) string {
		// The origin aut-num need not exist, so the test does not need authority over the AS block.
		return accBaseConfig(n) + fmt.Sprintf(`
resource %[1]q "test" {
  %[2]s  = %[3]q
  origin = %[4]q
  descr  = [%[5]q]
  mnt_by = [ripe_mntner.test.mntner]
}
`, resourceType, keyAttr, prefix, n.asn, descr)
	}
	name := resourceType + ".test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPrefixPreCheck(t, prefixEnv) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("one"),
				Check: resource.ComposeAggregateTestCheckFunc(
					// The id is the prefix and the origin, as RIPE returns the primary key.
					resource.TestCheckResourceAttr(name, "id", prefix+n.asn),
					resource.TestCheckResourceAttr(name, "origin", n.asn),
				),
			},
			{
				Config: config("two"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(name, "descr.0", "two"),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccRoute(t *testing.T)  { accRouteTest(t, "ripe_route", envTestPrefix4) }
func TestAccRoute6(t *testing.T) { accRouteTest(t, "ripe_route6", envTestPrefix6) }

// TestAccMntnerAuthWriteOnlyEphemeral sets the auth line from an ephemeral value and checks that it never reaches the state.
func TestAccMntnerAuthWriteOnlyEphemeral(t *testing.T) {
	n := newAccNames()
	config := func(version int, remark string) string {
		return fmt.Sprintf(`
ephemeral "ripetest_secret" "auth" {
  env = %[5]q
}

resource "ripe_mntner" "test" {
  mntner          = %[1]q
  admin_c         = [%[2]q]
  upd_to          = ["tfacc@example.net"]
  mnt_by          = [%[1]q]
  remarks         = [%[4]q]
  auth_wo         = [ephemeral.ripetest_secret.auth.value]
  auth_wo_version = %[3]d
}
`, n.mntner, os.Getenv(envTestContact), version, remark, envTestAuth)
	}
	const name = "ripe_mntner.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(1, "one"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", n.mntner),
					resource.TestCheckNoResourceAttr(name, "auth_wo.#"),
					checkNoSecret(envAPIKey, envTestAuth),
				),
			},
			{
				// The update sends the write-only line again, or RIPE removes it.
				Config: config(2, "two"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "remarks.0", "two"),
					checkNoSecret(envAPIKey, envTestAuth),
				),
			},
			{
				// A third update with the same configuration shows that the second one kept the auth line.
				Config: config(2, "three"),
				Check:  resource.TestCheckResourceAttr(name, "remarks.0", "three"),
			},
		},
	})
}

// TestAccProviderEphemeralCredentials passes the API key as an ephemeral value.
func TestAccProviderEphemeralCredentials(t *testing.T) {
	n := newAccNames()
	config := func(remark string) string {
		return fmt.Sprintf(`
ephemeral "ripetest_secret" "api_key" {
  env = %[1]q
}

provider "ripe" {
  endpoint       = %[2]q
  default_source = %[3]q
  api_key        = ephemeral.ripetest_secret.api_key.value
}
`, envAPIKey, accEndpoint, accSource) + accMntnerConfig(n) + fmt.Sprintf(`
resource "ripe_person" "test" {
  person  = "Terraform Acceptance Test"
  e_mail  = ["tfacc@example.net"]
  mnt_by  = [ripe_mntner.test.mntner]
  remarks = [%q]
}
`, remark)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("one"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("ripe_person.test", "id", accHandle),
					checkNoSecret(envAPIKey, envTestAuth),
				),
			},
			{
				// Terraform opens the ephemeral values again in each phase, and each Configure call uses its own values.
				Config: config("two"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("ripe_person.test", "remarks.0", "two"),
					checkNoSecret(envAPIKey, envTestAuth),
				),
			},
		},
	})
}

func TestAccKeyCertX509(t *testing.T) {
	n := newAccNames()
	certif := accCertificateLines(t, "tfacc-"+n.suffix)
	quoted := make([]string, len(certif))
	for i, l := range certif {
		quoted[i] = fmt.Sprintf("%q", l)
	}
	config := func(remark string) string {
		return accBaseConfig(n) + fmt.Sprintf(`
resource "ripe_key_cert" "test" {
  key_cert = "AUTO-1"
  certif   = [%s]
  remarks  = [%q]
  mnt_by   = [ripe_mntner.test.mntner]
}
`, strings.Join(quoted, ", "), remark)
	}
	const name = "ripe_key_cert.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("one"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^X509-[0-9]+$`)),
					resource.TestCheckResourceAttr(name, "key_cert", "AUTO-1"),
					resource.TestCheckResourceAttr(name, "remarks.0", "one"),
				),
			},
			{
				// The refresh reads X509-<n>. The plan must stay empty.
				Config:   config("one"),
				PlanOnly: true,
			},
			{
				Config: config("two"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(name, "remarks.0", "two"),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateVerify: true,
				// The state keeps the configured AUTO-1, and the import reads the key from the server.
				ImportStateVerifyIgnore: []string{"key_cert"},
			},
		},
	})
}

// TestAccIrt creates an irt. RIPE NCC normally makes irt objects after an e-mail request, but the TEST database accepts a new one.
func TestAccIrt(t *testing.T) {
	n := newAccNames()
	config := func(remark string) string {
		return accBaseConfig(n) + fmt.Sprintf(`
resource "ripe_irt" "test" {
  irt             = "IRT-TFACC-%[1]s"
  address         = ["Example Street 1", "Vienna"]
  e_mail          = ["tfacc@example.net"]
  admin_c         = [ripe_person.test.nic_hdl]
  tech_c          = [ripe_person.test.nic_hdl]
  mnt_by          = [ripe_mntner.test.mntner]
  auth_wo         = [%[2]q]
  auth_wo_version = 1
  remarks         = [%[3]q]
}
`, n.suffix, os.Getenv(envTestAuth), remark)
	}
	const name = "ripe_irt.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("one"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "remarks.0", "one"),
					checkNoSecret(envAPIKey, envTestAuth),
				),
			},
			{
				Config: config("two"),
				Check:  resource.TestCheckResourceAttr(name, "remarks.0", "two"),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateVerify: true,
				// RIPE never returns the auth lines, and a write-only value is never in the state.
				ImportStateVerifyIgnore: []string{"auth", "auth_wo_version"},
			},
		},
	})
}

// accSetTest makes a set with a top-level name. Such a name needs only mnt-by, so no parent object must exist.
func accSetTest(t *testing.T, resourceType, nameAttr, prefix, extra string) {
	n := newAccNames()
	setName := prefix + "-TFACC-" + n.suffix
	config := func(descr string) string {
		return accBaseConfig(n) + fmt.Sprintf(`
resource %[1]q "test" {
  %[2]s   = %[3]q
  descr   = [%[4]q]
  admin_c = [ripe_person.test.nic_hdl]
  tech_c  = [ripe_person.test.nic_hdl]
  mnt_by  = [ripe_mntner.test.mntner]
%[5]s
}
`, resourceType, nameAttr, setName, descr, extra)
	}
	name := resourceType + ".test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("one"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", setName),
					resource.TestCheckResourceAttr(name, "descr.0", "one"),
				),
			},
			{
				Config: config("two"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(name, "descr.0", "two"),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccRouteSet(t *testing.T) {
	accSetTest(t, "ripe_route_set", "route_set", "RS", `  members = ["192.0.2.0/24"]`)
}

func TestAccFilterSet(t *testing.T) {
	accSetTest(t, "ripe_filter_set", "filter_set", "FLTR", `  filter  = "{192.0.2.0/24}"`)
}

func TestAccPeeringSet(t *testing.T) {
	accSetTest(t, "ripe_peering_set", "peering_set", "PRNG", `  peering = ["AS64496 at 192.0.2.1"]`)
}

func TestAccRtrSet(t *testing.T) {
	accSetTest(t, "ripe_rtr_set", "rtr_set", "RTRS", "")
}

// TestAccInetRtrMemberOf checks that member_of round-trips. RIPE checks member-of against mbrs-by-ref of the set.
func TestAccInetRtrMemberOf(t *testing.T) {
	n := newAccNames()
	setName := "RTRS-TFACC-" + n.suffix
	config := func(remark string) string {
		return accBaseConfig(n) + fmt.Sprintf(`
resource "ripe_rtr_set" "test" {
  rtr_set     = %[1]q
  mbrs_by_ref = [ripe_mntner.test.mntner]
  admin_c     = [ripe_person.test.nic_hdl]
  tech_c      = [ripe_person.test.nic_hdl]
  mnt_by      = [ripe_mntner.test.mntner]
}

resource "ripe_inet_rtr" "test" {
  inet_rtr  = "tfacc-%[2]s.example.net"
  local_as  = %[3]q
  ifaddr    = ["192.0.2.1 masklen 24"]
  member_of = [ripe_rtr_set.test.rtr_set]
  admin_c   = [ripe_person.test.nic_hdl]
  tech_c    = [ripe_person.test.nic_hdl]
  mnt_by    = [ripe_mntner.test.mntner]
  remarks   = [%[4]q]
}
`, setName, strings.ToLower(n.suffix), n.asn, remark)
	}
	const name = "ripe_inet_rtr.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("one"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "member_of.0", setName),
					resource.TestCheckResourceAttr(name, "remarks.0", "one"),
				),
			},
			{
				Config:   config("one"),
				PlanOnly: true,
			},
			{
				Config: config("two"),
				Check:  resource.TestCheckResourceAttr(name, "remarks.0", "two"),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}
