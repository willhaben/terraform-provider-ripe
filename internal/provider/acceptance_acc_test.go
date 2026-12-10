package provider

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	cryptorand "crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	ephemeralschema "github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/willhaben/terraform-provider-ripe/internal/ripe"
)

const (
	accEndpoint = "https://rest-test.db.ripe.net"
	accSource   = "TEST"

	envTestContact      = "RIPE_TEST_CONTACT"
	envTestAuth         = "RIPE_TEST_AUTH"
	envTestResourceAuth = "RIPE_TEST_RESOURCE_AUTH"
	envTestPrefix4      = "RIPE_TEST_PREFIX4"
	envTestPrefix6      = "RIPE_TEST_PREFIX6"
)

// accFactories serve the real provider and the ephemeral secret source against the TEST database.
func accFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"ripe":     providerserver.NewProtocol6WithError(New("acc")()),
		"ripetest": providerserver.NewProtocol6WithError(&secretProvider{}),
	}
}

// accPreCheck blocks every acceptance test unless the environment points at the TEST database.
func accPreCheck(t *testing.T) {
	t.Helper()
	if got := strings.TrimRight(os.Getenv(envEndpoint), "/"); got != accEndpoint {
		t.Fatalf("%s must be %s for acceptance tests", envEndpoint, accEndpoint)
	}
	if got := os.Getenv(envSource); got != accSource {
		t.Fatalf("%s must be %s for acceptance tests", envSource, accSource)
	}
	for _, name := range []string{envAPIKey, envTestAuth, envTestContact} {
		if os.Getenv(name) == "" {
			t.Fatalf("acceptance tests need the environment variable %s", name)
		}
	}
}

// accResourcePreCheck guards the tests that make an aut-num, because RIPE checks the maintainer of the parent as-block on create.
func accResourcePreCheck(t *testing.T) {
	t.Helper()
	accPreCheck(t)
	if os.Getenv(envTestResourceAuth) != "1" {
		t.Skipf("set %s=1 when RIPE_API_KEY authorises the parent AS block", envTestResourceAuth)
	}
}

// accPrefixPreCheck guards the route tests. RIPE checks the address space of the prefix on create, but not the origin AS.
func accPrefixPreCheck(t *testing.T, prefixEnv string) {
	t.Helper()
	accPreCheck(t)
	if os.Getenv(prefixEnv) == "" {
		t.Skipf("set %s to a prefix that RIPE_API_KEY authorises", prefixEnv)
	}
}

// accNames are the random names of the objects of one test.
type accNames struct {
	mntner string
	suffix string
	asn    string
	asSet  string
}

func newAccNames() accNames {
	suffix := strings.ToUpper(acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum))
	// Private-use 32-bit AS numbers (RFC 6996) only.
	asn := "AS" + strconv.Itoa(4200000000+rand.IntN(94967295))
	return accNames{
		mntner: "TFACC-" + suffix + "-MNT",
		suffix: suffix,
		asn:    asn,
		// RIPE accepts only hierarchical names for a new as-set.
		asSet: asn + ":AS-TFACC-" + suffix,
	}
}

// accMntnerConfig makes a maintainer that authorises itself with the auth line from the environment, for example the SSO line of the API key account.
func accMntnerConfig(n accNames) string {
	return fmt.Sprintf(`
resource "ripe_mntner" "test" {
  mntner          = %[1]q
  admin_c         = [%[2]q]
  upd_to          = ["tfacc@example.net"]
  mnt_by          = [%[1]q]
  auth_wo         = [%[3]q]
  auth_wo_version = 1
}
`, n.mntner, os.Getenv(envTestContact), os.Getenv(envTestAuth))
}

// accPersonConfig makes a person that the other objects use as contact.
func accPersonConfig() string {
	return `
resource "ripe_person" "test" {
  person = "Terraform Acceptance Test"
  e_mail = ["tfacc@example.net"]
  mnt_by = [ripe_mntner.test.mntner]
}
`
}

// accBaseConfig is a maintainer and a person.
func accBaseConfig(n accNames) string {
	return accMntnerConfig(n) + accPersonConfig()
}

// accAutNumConfig makes an aut-num, the parent of the hierarchical as-set name.
func accAutNumConfig(n accNames) string {
	return fmt.Sprintf(`
resource "ripe_aut_num" "test" {
  aut_num = %q
  as_name = "TFACC-AS"
  descr   = ["Terraform acceptance test"]
  admin_c = [ripe_person.test.nic_hdl]
  tech_c  = [ripe_person.test.nic_hdl]
  mnt_by  = [ripe_mntner.test.mntner]
}
`, n.asn)
}

// accCheckDestroy checks with read-only GETs that no ripe_* object of the state exists after destroy.
func accCheckDestroy(s *terraform.State) error {
	client := ripe.New(ripe.Config{BaseURL: accEndpoint, Source: accSource, Version: "acc"})
	for name, rs := range s.RootModule().Resources {
		objType, ok := strings.CutPrefix(rs.Type, "ripe_")
		if !ok {
			continue
		}
		objType = strings.ReplaceAll(objType, "_", "-")
		_, err := client.Get(context.Background(), accSource, objType, rs.Primary.ID)
		switch {
		case err == nil:
			return fmt.Errorf("%s still exists in the TEST database", name)
		case !errors.Is(err, ripe.ErrNotFound):
			return fmt.Errorf("check %s: %w", name, err)
		}
	}
	return nil
}

// secretProvider is a test-only provider with one ephemeral resource. It turns an environment variable into an ephemeral value.
type secretProvider struct{}

var (
	_ provider.Provider                       = &secretProvider{}
	_ provider.ProviderWithEphemeralResources = &secretProvider{}
)

func (*secretProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "ripetest"
}

func (*secretProvider) Schema(context.Context, provider.SchemaRequest, *provider.SchemaResponse) {}

func (*secretProvider) Configure(context.Context, provider.ConfigureRequest, *provider.ConfigureResponse) {
}

func (*secretProvider) DataSources(context.Context) []func() datasource.DataSource { return nil }

func (*secretProvider) Resources(context.Context) []func() resource.Resource { return nil }

func (*secretProvider) EphemeralResources(context.Context) []func() ephemeral.EphemeralResource {
	return []func() ephemeral.EphemeralResource{func() ephemeral.EphemeralResource { return &secretEphemeral{} }}
}

type secretEphemeral struct{}

var _ ephemeral.EphemeralResource = &secretEphemeral{}

type secretModel struct {
	Env   types.String `tfsdk:"env"`
	Value types.String `tfsdk:"value"`
}

func (*secretEphemeral) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_secret"
}

func (*secretEphemeral) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	resp.Schema = ephemeralschema.Schema{
		Attributes: map[string]ephemeralschema.Attribute{
			"env":   ephemeralschema.StringAttribute{Required: true},
			"value": ephemeralschema.StringAttribute{Computed: true, Sensitive: true},
		},
	}
}

func (*secretEphemeral) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var m secretModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v := os.Getenv(m.Env.ValueString())
	if v == "" {
		resp.Diagnostics.AddError("Empty environment variable", "The environment variable "+m.Env.ValueString()+" is empty.")
		return
	}
	m.Value = types.StringValue(v)
	resp.Diagnostics.Append(resp.Result.Set(ctx, &m)...)
}

// checkNoSecret fails when any state attribute holds one of the secrets from the named environment variables.
func checkNoSecret(envs ...string) tfresource.TestCheckFunc {
	var checks []tfresource.TestCheckFunc
	for _, env := range envs {
		for item := range strings.SplitSeq(os.Getenv(env), ",") {
			if item = strings.TrimSpace(item); len(item) >= 4 {
				checks = append(checks, checkStateHasNo(item))
			}
		}
	}
	return tfresource.ComposeAggregateTestCheckFunc(checks...)
}

// accCertificateLines makes a self-signed X.509 certificate and returns its PEM lines, as RIPE stores them in certif.
func accCertificateLines(t *testing.T, commonName string) []string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), cryptorand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: commonName},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(cryptorand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	pemText := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return strings.Split(strings.TrimSpace(string(pemText)), "\n")
}
