package provider

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/willhaben/terraform-provider-ripe/internal/ripe"
)

// The tests in this file settle open questions about RIPE behaviour. Each failure message says what RIPE did.

// accStoredValues reads one object from the TEST database and returns the values of one attribute.
func accStoredValues(objType, key, attr string) ([]string, error) {
	c := ripe.New(ripe.Config{BaseURL: accEndpoint, Source: accSource, APIKey: os.Getenv(envAPIKey), Version: "acc"})
	obj, err := c.Get(context.Background(), accSource, objType, key)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, a := range obj.Attributes {
		if a.Name == attr {
			out = append(out, a.Value)
		}
	}
	return out, nil
}

// accCheckStored fails when RIPE stores other values for an attribute than the test sent. The message shows both.
func accCheckStored(resName, objType, attr string, sent ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resName]
		if !ok {
			return fmt.Errorf("%s is not in the state", resName)
		}
		got, err := accStoredValues(objType, rs.Primary.ID, attr)
		if err != nil {
			return fmt.Errorf("cannot read %s %s back from RIPE: %w", objType, rs.Primary.ID, err)
		}
		if !slices.Equal(got, sent) {
			return fmt.Errorf("RIPE stored %d line(s) of %s as %q, but the test sent %d line(s) %q", len(got), attr, got, len(sent), sent)
		}
		return nil
	}
}

// accSecondMntner makes a maintainer, other than ripe_mntner.test, that the API key account authorises too.
func accSecondMntner(n accNames) string {
	return fmt.Sprintf(`
resource "ripe_mntner" "second" {
  mntner          = "TFACC-%[1]s-2-MNT"
  admin_c         = [%[2]q]
  upd_to          = ["tfacc@example.net"]
  mnt_by          = ["TFACC-%[1]s-2-MNT"]
  auth_wo         = [%[3]q]
  auth_wo_version = 1
}
`, n.suffix, os.Getenv(envTestContact), os.Getenv(envTestAuth))
}

// TestAccModifyChangesMntBy checks that a modify can add a second maintainer and then drop the first one. RIPE checks the mnt-by of the old object.
// A failure in step 2 or 3 means that RIPE wants more than the old mnt-by to authorise this change. The error text from RIPE is in the failure.
func TestAccModifyChangesMntBy(t *testing.T) {
	n := newAccNames()
	config := func(mntBy string) string {
		return accMntnerConfig(n) + accSecondMntner(n) + fmt.Sprintf(`
resource "ripe_person" "test" {
  person = "Terraform Acceptance Test"
  e_mail = ["tfacc@example.net"]
  mnt_by = %s
}
`, mntBy)
	}
	const name = "ripe_person.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(`[ripe_mntner.test.mntner]`),
				Check:  accCheckStored(name, "person", "mnt-by", n.mntner),
			},
			{
				// Old mnt-by is the first maintainer, and it stays in the new object.
				Config: config(`[ripe_mntner.test.mntner, ripe_mntner.second.mntner]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate)},
				},
				Check: accCheckStored(name, "person", "mnt-by", n.mntner, "TFACC-"+n.suffix+"-2-MNT"),
			},
			{
				// The first maintainer leaves. The old object still names both, so either one authorises.
				Config: config(`[ripe_mntner.second.mntner]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate)},
				},
				Check: accCheckStored(name, "person", "mnt-by", "TFACC-"+n.suffix+"-2-MNT"),
			},
			{
				Config:   config(`[ripe_mntner.second.mntner]`),
				PlanOnly: true,
			},
		},
	})
}

// TestAccNonLatin1Remarks checks that a remarks value with characters outside latin-1 makes no drift.
// A failure in the Check of step 1 means that RIPE changed the value, and the message shows what it stored. A failure in the plan means that the stored value differs from the state.
func TestAccNonLatin1Remarks(t *testing.T) {
	n := newAccNames()
	const remark = "Grüße 東京"
	config := accMntnerConfig(n) + fmt.Sprintf(`
resource "ripe_person" "test" {
  person  = "Terraform Acceptance Test"
  e_mail  = ["tfacc@example.net"]
  mnt_by  = [ripe_mntner.test.mntner]
  remarks = [%q]
}
`, remark)
	const name = "ripe_person.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  accCheckStored(name, "person", "remarks", remark),
			},
			{
				Config:   config,
				PlanOnly: true,
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccCommaInFreeText checks that RIPE keeps a comma in a free-text attribute (remarks) in one line, and that the plan stays empty.
// A failure means that RIPE split the value at the comma. The message shows the stored lines.
func TestAccCommaInFreeText(t *testing.T) {
	n := newAccNames()
	const remark = "AS1, AS2 and more"
	config := accMntnerConfig(n) + fmt.Sprintf(`
resource "ripe_person" "test" {
  person  = "Terraform Acceptance Test"
  e_mail  = ["tfacc@example.net"]
  mnt_by  = [ripe_mntner.test.mntner]
  remarks = [%q]
}
`, remark)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  accCheckStored("ripe_person.test", "person", "remarks", remark),
			},
			{
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

// TestAccCommaInListValue checks that the plan rejects one list item that holds two maintainers, "A, B", in mnt-by.
// RIPE splits such an item into two lines (tested in TEST), so the provider would show permanent drift.
// A failure means that the plan rule is gone, and the config reaches RIPE.
func TestAccCommaInListValue(t *testing.T) {
	n := newAccNames()
	config := accMntnerConfig(n) + accSecondMntner(n) + `
resource "ripe_person" "test" {
  person = "Terraform Acceptance Test"
  e_mail = ["tfacc@example.net"]
  mnt_by = ["${ripe_mntner.test.mntner}, ${ripe_mntner.second.mntner}"]
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`(?s)own\s+list\s+item`),
			},
		},
	})
}

// TestAccOrganisationGeoloc checks that RIPE keeps the number format of geoloc, and that an organisation with an AUTO key and org-type OTHER works.
// A failure means that RIPE rewrote the numbers. The message shows the stored value.
func TestAccOrganisationGeoloc(t *testing.T) {
	n := newAccNames()
	config := func(geoloc string) string {
		return accMntnerConfig(n) + fmt.Sprintf(`
resource "ripe_organisation" "test" {
  org_name = "Terraform Acceptance Test"
  org_type = "OTHER"
  address  = ["Example Street 1", "Vienna"]
  e_mail   = ["tfacc@example.net"]
  geoloc   = %q
  mnt_ref  = [ripe_mntner.test.mntner]
  mnt_by   = [ripe_mntner.test.mntner]
}
`, geoloc)
	}
	const name = "ripe_organisation.test"
	orgID := regexp.MustCompile(`^ORG-[A-Z0-9]+-TEST$`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("48.2 16.37"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", orgID),
					accCheckStored(name, "organisation", "geoloc", "48.2 16.37"),
				),
			},
			{
				Config:   config("48.2 16.37"),
				PlanOnly: true,
			},
			{
				// The same place with trailing zeros.
				Config: config("48.20 16.370"),
				Check:  accCheckStored(name, "organisation", "geoloc", "48.20 16.370"),
			},
			{
				Config:   config("48.20 16.370"),
				PlanOnly: true,
			},
		},
	})
}

// accPGPKey makes a PGP key pair and returns the key ID (the last 8 hex digits of the fingerprint), the full fingerprint in upper case hex and the armored public key lines.
func accPGPKey(t *testing.T, name string) (keyID, fingerprint string, lines []string) {
	t.Helper()
	e, err := openpgp.NewEntity(name, "", name+"@example.net", &packet.Config{RSABits: 2048})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w, err := armor.Encode(&buf, openpgp.PublicKeyType, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Serialize(w); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return strings.ToUpper(e.PrimaryKey.KeyIdShortString()), strings.ToUpper(hex.EncodeToString(e.PrimaryKey.Fingerprint)), strings.Split(strings.TrimSpace(buf.String()), "\n")
}

// accKeyCertConfig makes a PGP key-cert resource with the given key ID and certif lines. The maintainer is ripe_mntner.test.
func accKeyCertConfig(resName, keyID string, lines []string) string {
	quoted := make([]string, len(lines))
	for i, l := range lines {
		quoted[i] = fmt.Sprintf("%q", l)
	}
	return fmt.Sprintf(`
resource "ripe_key_cert" %q {
  key_cert = "PGPKEY-%s"
  certif   = [%s]
  mnt_by   = [ripe_mntner.test.mntner]
}
`, resName, keyID, strings.Join(quoted, ", "))
}

// checkFingerprint fails unless the fingerpr attribute holds the fingerprint of the real key, whatever the spacing.
func checkFingerprint(name, want string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrWith(name, "fingerpr", func(got string) error {
		if norm := strings.ToUpper(strings.ReplaceAll(got, " ", "")); norm != want {
			return fmt.Errorf("fingerpr is %q, but the real key has the fingerprint %q", got, want)
		}
		return nil
	})
}

// TestAccKeyCertPGP checks a PGP key-cert with the key PGPKEY-<id>. The certif lines must round trip with no drift.
// RIPE accepts a key ID that does not match the key (tested in TEST), so step 3 expects that the create works, and that fingerpr holds the fingerprint of the real key, not the wrong ID.
// A failure in step 1 means that RIPE rejected the generated key, or changed certif, for example the empty line after the armor header. The error text or the plan shows which.
// A failure in step 3 means that RIPE now checks the key ID, or that it takes fingerpr from somewhere else. The message shows the value.
func TestAccKeyCertPGP(t *testing.T) {
	n := newAccNames()
	keyID, fingerprint, lines := accPGPKey(t, "tfacc-"+strings.ToLower(n.suffix))
	wrongID := "00000000"
	if keyID == wrongID {
		wrongID = "11111111"
	}
	config := func(id string) string {
		return accBaseConfig(n) + accKeyCertConfig("test", id, lines)
	}
	const name = "ripe_key_cert.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(keyID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "PGPKEY-"+keyID),
					resource.TestCheckResourceAttr(name, "method", "PGP"),
					checkFingerprint(name, fingerprint),
				),
			},
			{
				// The refresh reads certif back. The plan must stay empty.
				Config:   config(keyID),
				PlanOnly: true,
			},
			{
				// The key ID changes, so the key-cert is replaced. RIPE does not compare the ID with the key.
				Config: config(wrongID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "PGPKEY-"+wrongID),
					resource.TestCheckResourceAttr(name, "method", "PGP"),
					checkFingerprint(name, fingerprint),
				),
			},
			{
				Config:   config(wrongID),
				PlanOnly: true,
			},
		},
	})
}

// TestAccOrgReferenceCheckOnModify settles whether RIPE checks the mnt-ref of an organisation again when an unchanged org reference is in a modify.
// The test maintainer is removed from mnt-ref of the organisation, and the other maintainer in mnt-ref has an auth line that the API key cannot satisfy.
// Step 2 expects that the modify of the referencing object works, because RIPE checks only a new reference. If step 2 fails, RIPE checked the old reference again, and the error text says so.
// Step 3 adds a new reference and must fail. If it passes, mnt-ref is not enforced in the TEST database, and step 2 proves nothing.
func TestAccOrgReferenceCheckOnModify(t *testing.T) {
	n := newAccNames()
	locked := "TFACC-" + n.suffix + "-LOCKED-MNT"
	// RIPE needs an existing key-cert for a PGPKEY auth line, and the REST API cannot use a PGP signature, so the API key never satisfies this line.
	keyID, _, keyLines := accPGPKey(t, "tfacc-"+strings.ToLower(n.suffix))
	config := func(mntRef, remark string, extra bool) string {
		cfg := accMntnerConfig(n) + accKeyCertConfig("lock", keyID, keyLines) + fmt.Sprintf(`
resource "ripe_mntner" "locked" {
  mntner  = %[1]q
  admin_c = [%[2]q]
  upd_to  = ["tfacc@example.net"]
  mnt_by  = [ripe_mntner.test.mntner]
  auth    = [ripe_key_cert.lock.id]
}

resource "ripe_organisation" "test" {
  org_name = "Terraform Acceptance Test"
  org_type = "OTHER"
  address  = ["Example Street 1", "Vienna"]
  e_mail   = ["tfacc@example.net"]
  mnt_ref  = %[3]s
  mnt_by   = [ripe_mntner.test.mntner]
}

resource "ripe_mntner" "referencing" {
  mntner          = "TFACC-%[4]s-REF-MNT"
  admin_c         = [%[2]q]
  upd_to          = ["tfacc@example.net"]
  mnt_by          = [ripe_mntner.test.mntner]
  org             = [ripe_organisation.test.organisation]
  remarks         = [%[5]q]
  auth_wo         = [%[6]q]
  auth_wo_version = 1
}
`, locked, os.Getenv(envTestContact), mntRef, n.suffix, remark, os.Getenv(envTestAuth))
		if extra {
			cfg += fmt.Sprintf(`
resource "ripe_mntner" "added" {
  mntner          = "TFACC-%[1]s-ADD-MNT"
  admin_c         = [%[2]q]
  upd_to          = ["tfacc@example.net"]
  mnt_by          = [ripe_mntner.test.mntner]
  org             = [ripe_organisation.test.organisation]
  auth_wo         = [%[3]q]
  auth_wo_version = 1
}
`, n.suffix, os.Getenv(envTestContact), os.Getenv(envTestAuth))
		}
		return cfg
	}
	const (
		open   = `[ripe_mntner.test.mntner]`
		closed = `[ripe_mntner.locked.mntner]`
	)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories(),
		TerraformVersionChecks:   writeOnlyChecks,
		CheckDestroy:             accCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(open, "one", false),
			},
			{
				// The organisation changes first, then the referencing object is modified with its unchanged org reference.
				Config: config(closed, "two", false),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("ripe_organisation.test", plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("ripe_mntner.referencing", plancheck.ResourceActionUpdate),
					},
				},
				Check: accCheckStored("ripe_mntner.referencing", "mntner", "remarks", "two"),
			},
			{
				Config:      config(closed, "two", true),
				ExpectError: regexp.MustCompile(`(?s)Cannot\s+create\s+mntner`),
			},
		},
	})
}
