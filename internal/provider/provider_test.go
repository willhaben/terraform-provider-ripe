package provider

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/willhaben/terraform-provider-ripe/internal/ripe"
)

// resourceNamePattern matches a resource type name: ripe_ and then lowercase letters, digits and underscores.
var resourceNamePattern = regexp.MustCompile(`^ripe_[a-z0-9_]+$`)

func TestProviderSchema(t *testing.T) {
	srv, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatal(err)
	}

	resp, err := srv.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range resp.Diagnostics {
		t.Errorf("diagnostic: %s: %s", d.Summary, d.Detail)
	}
	for _, name := range []string{"endpoint", "default_source", "api_key", "passwords"} {
		if !slices.ContainsFunc(resp.Provider.Block.Attributes, func(a *tfprotov6.SchemaAttribute) bool { return a.Name == name }) {
			t.Errorf("provider schema has no %s", name)
		}
	}
	for _, a := range resp.Provider.Block.Attributes {
		if (a.Name == "api_key" || a.Name == "passwords") && !a.Sensitive {
			t.Errorf("%s is not sensitive", a.Name)
		}
	}
	if len(resp.ResourceSchemas) == 0 {
		t.Error("provider has no resources")
	}
	for name := range resp.ResourceSchemas {
		if !resourceNamePattern.MatchString(name) {
			t.Errorf("resource name %q does not match %s", name, resourceNamePattern)
		}
	}
}

func TestValidateEndpoint(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://rest.db.ripe.net":              true,
		"https://rest-test.db.ripe.net/":        true,
		"http://rest.db.ripe.net":               false,
		"rest.db.ripe.net":                      false,
		"https://":                              false,
		"":                                      false,
		"https://user:hunter2@rest.db.ripe.net": false,
		"https://rest.db.ripe.net?password=x":   false,
	} {
		err := validateEndpoint(raw)
		if (err == nil) != ok {
			t.Errorf("validateEndpoint(%q) = %v, want ok=%v", raw, err, ok)
		}
		if err != nil && strings.Contains(err.Error(), "hunter2") {
			t.Errorf("error for %q echoes the credential", raw)
		}
	}
}

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func passwordList(t *testing.T, items ...types.String) types.List {
	t.Helper()
	l, diags := types.ListValueFrom(context.Background(), types.StringType, items)
	if diags.HasError() {
		t.Fatal(diags)
	}
	return l
}

func nullModel() providerModel {
	return providerModel{
		Endpoint:  types.StringNull(),
		Source:    types.StringNull(),
		APIKey:    types.StringNull(),
		Passwords: types.ListNull(types.StringType),

		RPKIEndpoint: types.StringNull(),
		RPKIAPIKey:   types.StringNull(),
	}
}

func TestResolveSettingsEnvFallback(t *testing.T) {
	s, diags := resolveSettings(context.Background(), nullModel(), env(map[string]string{
		envEndpoint:  "https://rest-test.db.ripe.net",
		envSource:    "TEST",
		envAPIKey:    "key-from-env",
		envPasswords: " one , two,,three ",
	}))
	if diags.HasError() {
		t.Fatal(diags)
	}
	if s.endpoint != "https://rest-test.db.ripe.net" || s.source != "TEST" || s.apiKey != "key-from-env" {
		t.Errorf("settings = %+v", s)
	}
	if want := []string{"one", "two", "three"}; !slices.Equal(s.passwords, want) {
		t.Errorf("passwords = %q, want %q", s.passwords, want)
	}
	if len(s.unknown) != 0 {
		t.Errorf("unknown = %q", s.unknown)
	}
}

func TestResolveSettingsConfigWinsOverEnv(t *testing.T) {
	m := nullModel()
	m.Endpoint = types.StringValue("https://rest.db.ripe.net")
	m.Source = types.StringValue("RIPE")
	m.APIKey = types.StringValue("key-from-config")
	m.Passwords = passwordList(t, types.StringValue("pw-config"))
	s, diags := resolveSettings(context.Background(), m, env(map[string]string{
		envEndpoint:  "https://rest-test.db.ripe.net",
		envSource:    "TEST",
		envAPIKey:    "key-from-env",
		envPasswords: "pw-env",
	}))
	if diags.HasError() {
		t.Fatal(diags)
	}
	if s.endpoint != "https://rest.db.ripe.net" || s.source != "RIPE" || s.apiKey != "key-from-config" {
		t.Errorf("settings = %+v", s)
	}
	if want := []string{"pw-config"}; !slices.Equal(s.passwords, want) {
		t.Errorf("passwords = %q, want %q", s.passwords, want)
	}
}

func TestResolveSettingsRejectsInvalidEndpoint(t *testing.T) {
	// The endpoint from the environment gets the same check as the one from the configuration.
	_, diags := resolveSettings(context.Background(), nullModel(), env(map[string]string{envEndpoint: "http://example.net"}))
	if !diags.HasError() {
		t.Error("want an error for an http endpoint")
	}
	m := nullModel()
	m.Endpoint = types.StringValue("ftp://example.net")
	_, diags = resolveSettings(context.Background(), m, env(nil))
	if !diags.HasError() {
		t.Error("want an error for an ftp endpoint")
	}
}

func TestResolveSettingsUnknownPasswordElement(t *testing.T) {
	m := nullModel()
	m.Passwords = passwordList(t, types.StringValue("known"), types.StringUnknown())
	s, diags := resolveSettings(context.Background(), m, env(map[string]string{envPasswords: "from-env"}))
	if diags.HasError() {
		t.Fatal(diags)
	}
	if len(s.passwords) != 0 || !slices.Contains(s.unknown, "passwords") {
		t.Errorf("one unknown element must make the whole list unknown: %+v", s)
	}
}

// configureWith runs Configure with raw provider values.
func configureWith(t *testing.T, endpoint, apiKey, passwords tftypes.Value) (*providerData, diag.Diagnostics) {
	t.Helper()
	null := tftypes.NewValue(tftypes.String, nil)
	return configureWithRPKI(t, null, null, endpoint, apiKey, passwords)
}

// configureWithRPKI runs Configure with raw provider values, including the RPKI settings.
func configureWithRPKI(t *testing.T, rpkiEndpoint, rpkiAPIKey, endpoint, apiKey, passwords tftypes.Value) (*providerData, diag.Diagnostics) {
	t.Helper()
	ctx := context.Background()
	p := &ripeProvider{version: "test"}
	var sr provider.SchemaResponse
	p.Schema(ctx, provider.SchemaRequest{}, &sr)
	raw := tftypes.NewValue(sr.Schema.Type().TerraformType(ctx), map[string]tftypes.Value{
		"endpoint":       endpoint,
		"default_source": tftypes.NewValue(tftypes.String, nil),
		"api_key":        apiKey,
		"passwords":      passwords,
		"rpki_endpoint":  rpkiEndpoint,
		"rpki_api_key":   rpkiAPIKey,
	})
	var resp provider.ConfigureResponse
	p.Configure(ctx, provider.ConfigureRequest{Config: tfsdk.Config{Schema: sr.Schema, Raw: raw}}, &resp)
	data, _ := resp.ResourceData.(*providerData)
	return data, resp.Diagnostics
}

func TestConfigureUnknownCredentials(t *testing.T) {
	for _, k := range []string{envEndpoint, envSource, envAPIKey, envPasswords, envRPKIEndpoint, envRPKIAPIKey} {
		t.Setenv(k, "")
	}
	listType := tftypes.List{ElementType: tftypes.String}
	null := tftypes.NewValue(tftypes.String, nil)
	unknownString := tftypes.NewValue(tftypes.String, tftypes.UnknownValue)

	cases := map[string]tftypes.Value{
		"unknown list":    tftypes.NewValue(listType, tftypes.UnknownValue),
		"unknown element": tftypes.NewValue(listType, []tftypes.Value{tftypes.NewValue(tftypes.String, "known"), unknownString}),
	}
	for name, passwords := range cases {
		t.Run(name, func(t *testing.T) {
			data, diags := configureWith(t, null, unknownString, passwords)
			if diags.HasError() {
				t.Fatalf("unknown credentials must not fail: %v", diags)
			}
			if data == nil || data.client == nil {
				t.Fatal("no client")
			}
			if data.client.HasCredentials() {
				t.Error("the client must have no credentials")
			}
			if len(data.unknown) != 0 {
				t.Errorf("unknown credentials must not block the client: %q", data.unknown)
			}
		})
	}
}

func TestConfigureKeepsNothingBetweenCalls(t *testing.T) {
	for _, k := range []string{envEndpoint, envSource, envAPIKey, envPasswords, envRPKIEndpoint, envRPKIAPIKey} {
		t.Setenv(k, "")
	}
	null := tftypes.NewValue(tftypes.String, nil)
	nullList := tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil)

	first, diags := configureWith(t, null, tftypes.NewValue(tftypes.String, "key-1"), nullList)
	if diags.HasError() || !first.client.HasCredentials() {
		t.Fatalf("first call: %v", diags)
	}
	second, diags := configureWith(t, null, null, nullList)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if second.client.HasCredentials() {
		t.Error("the second Configure call used a credential of the first call")
	}
}

func TestUnknownEndpointBlocksCalls(t *testing.T) {
	t.Setenv(envEndpoint, "")
	data, diags := configureWith(t,
		tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		tftypes.NewValue(tftypes.String, "key"),
		tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil))
	if diags.HasError() {
		t.Fatal(diags)
	}
	r := &objectResource{data: data}
	var d diag.Diagnostics
	if r.client(&d) != nil || !d.HasError() {
		t.Error("an unknown endpoint must block API calls")
	}
}

// clearProviderEnv removes the provider settings from the environment of one test.
func clearProviderEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{envEndpoint, envSource, envAPIKey, envPasswords, envRPKIEndpoint, envRPKIAPIKey} {
		t.Setenv(k, "")
	}
}

func TestProviderConfigOverEnvLifecycle(t *testing.T) {
	clearProviderEnv(t)
	t.Setenv(envPasswords, "wrong")
	t.Setenv(envSource, "TEST")
	f := newFakeRIPE(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factoriesWith(ripe.Config{}),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{{
			Config: `
provider "ripe" {
  passwords = ["secret"]
}
` + autNumConfig("EXAMPLE-AS"),
			Check: resource.TestCheckResourceAttr("ripe_aut_num.test", "source", "TEST"),
		}},
	})
}

// Terraform reserves the argument name source in a provider block, so this test sets default_source there.
func TestProviderDefaultSourceInBlockLifecycle(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRIPE(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factoriesWith(ripe.Config{}),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{{
			Config: `
provider "ripe" {
  default_source = "TEST"
  passwords      = ["secret"]
}
` + autNumConfig("EXAMPLE-AS"),
			Check: resource.TestCheckResourceAttr("ripe_aut_num.test", "source", "TEST"),
		}},
	})
}

func TestProviderEnvLifecycle(t *testing.T) {
	clearProviderEnv(t)
	t.Setenv(envPasswords, "secret")
	t.Setenv(envSource, "TEST")
	f := newFakeRIPE(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factoriesWith(ripe.Config{}),
		CheckDestroy:             checkEmpty(f),
		Steps: []resource.TestStep{{
			Config: autNumConfig("EXAMPLE-AS"),
			Check:  resource.TestCheckResourceAttr("ripe_aut_num.test", "source", "TEST"),
		}},
	})
}

func TestCreateWithoutCredentials(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRIPE(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factoriesWith(ripe.Config{Source: fakeSource}),
		Steps: []resource.TestStep{
			{
				// Plan and validate need no credentials.
				Config:             autNumConfig("EXAMPLE-AS"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config:      autNumConfig("EXAMPLE-AS"),
				ExpectError: regexp.MustCompile(`(?s)api_key.*passwords|passwords.*api_key`),
			},
		},
	})
	if n := f.count(); n != 0 {
		t.Errorf("fake server has %d objects", n)
	}
}

func TestPasswordRedactedInDiagnostics(t *testing.T) {
	clearProviderEnv(t)
	f := newFakeRIPE(t)
	f.echoPassword = true
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factoriesWith(ripe.Config{Source: fakeSource}),
		Steps: []resource.TestStep{{
			Config: `
provider "ripe" {
  passwords = ["hunter2-pw"]
}
` + autNumConfig("EXAMPLE-AS"),
			// The fake server echoes the password. The error must show REDACTED in its place.
			ExpectError: regexp.MustCompile(`(?s)Authorisation failed for password\s+REDACTED`),
		}},
	})
}

func TestResourceSourceDiffersFromProviderSource(t *testing.T) {
	f := newFakeRIPE(t)
	const name = "ripe_aut_num.test"
	cfg := func(asName string) string {
		return `
resource "ripe_aut_num" "test" {
  source  = "` + fakeOtherSource + `"
  aut_num = "AS64500"
  as_name = "` + asName + `"
  admin_c = ["FK1-TEST"]
  tech_c  = ["FK1-TEST"]
  mnt_by  = ["TEST-MNT"]
}
`
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		CheckDestroy: func(*terraform.State) error {
			if len(f.storedIn(fakeOtherSource, "aut-num", "AS64500")) != 0 {
				return errors.New("object left in the other source")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: cfg("FIRST"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "source", fakeOtherSource),
					func(*terraform.State) error {
						if len(f.storedIn(fakeOtherSource, "aut-num", "AS64500")) == 0 {
							return errors.New("object missing in the other source")
						}
						if len(f.stored("aut-num", "AS64500")) != 0 {
							return errors.New("object was written to the provider source")
						}
						return nil
					},
				),
			},
			{
				// The update goes to the source of the resource, and the refresh after it finds no drift.
				Config: cfg("SECOND"),
				Check:  resource.TestCheckResourceAttr(name, "as_name", "SECOND"),
			},
		},
	})
}

func TestResolveRPKISettings(t *testing.T) {
	s, diags := resolveSettings(context.Background(), nullModel(), env(map[string]string{
		envRPKIEndpoint: "https://localcert.ripe.net/api/rpki",
		envRPKIAPIKey:   "rpki-key",
	}))
	if diags.HasError() {
		t.Fatal(diags)
	}
	if s.rpkiEndpoint != "https://localcert.ripe.net/api/rpki" || s.rpkiAPIKey != "rpki-key" {
		t.Errorf("settings = %+v", s)
	}

	m := nullModel()
	m.RPKIEndpoint = types.StringValue("http://localcert.ripe.net/api/rpki")
	if _, diags := resolveSettings(context.Background(), m, env(nil)); !diags.HasError() {
		t.Error("an http RPKI endpoint must fail")
	}

	m = nullModel()
	m.RPKIAPIKey = types.StringUnknown()
	m.RPKIEndpoint = types.StringUnknown()
	s, diags = resolveSettings(context.Background(), m, env(map[string]string{envRPKIAPIKey: "from-env"}))
	if diags.HasError() {
		t.Fatal(diags)
	}
	if s.rpkiAPIKey != "" || !slices.Contains(s.unknown, "rpki_api_key") || !slices.Contains(s.unknown, "rpki_endpoint") {
		t.Errorf("unknown RPKI settings: %+v", s)
	}
}

func TestConfigureUnknownRPKISettings(t *testing.T) {
	clearProviderEnv(t)
	unknown := tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	null := tftypes.NewValue(tftypes.String, nil)
	nullList := tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil)
	data, diags := configureWithRPKI(t, unknown, unknown, null, null, nullList)
	if diags.HasError() {
		t.Fatalf("unknown RPKI settings must not fail: %v", diags)
	}
	if data.rpki.HasCredentials() {
		t.Error("an unknown RPKI key must give a client without a key")
	}
	r := &roaResource{data: data}
	var d diag.Diagnostics
	if r.client(&d) != nil || !d.HasError() {
		t.Error("an unknown RPKI endpoint must block RPKI calls")
	}
	if len(data.unknown) != 0 {
		t.Errorf("database settings blocked: %q", data.unknown)
	}
}
