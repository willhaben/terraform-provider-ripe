package provider

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/willhaben/terraform-provider-ripe/internal/ripe"
	"github.com/willhaben/terraform-provider-ripe/internal/rpki"
)

const (
	envEndpoint  = "RIPE_ENDPOINT"
	envSource    = "RIPE_SOURCE"
	envAPIKey    = "RIPE_API_KEY"
	envPasswords = "RIPE_PASSWORDS"

	envRPKIEndpoint = "RIPE_RPKI_ENDPOINT"
	envRPKIAPIKey   = "RIPE_RPKI_API_KEY"

	defaultSource = "RIPE"
)

var (
	_ provider.Provider                   = &ripeProvider{}
	_ provider.ProviderWithValidateConfig = &ripeProvider{}
)

type ripeProvider struct {
	version string
	// ripeConfig replaces the resolved client settings that it sets. Tests use it to reach a fake server.
	ripeConfig *ripe.Config
	// rpkiConfig does the same for the RPKI client.
	rpkiConfig *rpki.Config
}

type providerModel struct {
	Endpoint  types.String `tfsdk:"endpoint"`
	Source    types.String `tfsdk:"default_source"`
	APIKey    types.String `tfsdk:"api_key"`
	Passwords types.List   `tfsdk:"passwords"`

	RPKIEndpoint types.String `tfsdk:"rpki_endpoint"`
	RPKIAPIKey   types.String `tfsdk:"rpki_api_key"`
}

// New returns a provider factory for the given build version.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &ripeProvider{version: version}
	}
}

func (p *ripeProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "ripe"
	resp.Version = p.version
}

func (p *ripeProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages objects in the RIPE Database. All settings are optional. Plan and validate need no credentials. Each credential can be an ephemeral value.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Optional:    true,
				Description: "Base URL of the RIPE Database REST API. It must be an https URL. Use https://rest-test.db.ripe.net for the TEST database. Defaults to the environment variable RIPE_ENDPOINT, then to https://rest.db.ripe.net.",
			},
			"default_source": schema.StringAttribute{
				Optional:    true,
				Description: "Default source of the objects, for example RIPE or TEST. A resource can set its own source. Only RIPE and TEST accept writes. Defaults to the environment variable RIPE_SOURCE, then to RIPE.",
			},
			"api_key": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "RIPE API key for HTTP Basic authentication. It is the Base64 string that RIPE shows when it makes the key. An API key is valid for at most one year, and you can limit it to one maintainer. Defaults to the environment variable RIPE_API_KEY. Write calls need an API key.",
			},
			"passwords": schema.ListAttribute{
				Optional:           true,
				Sensitive:          true,
				ElementType:        types.StringType,
				Description:        "Maintainer passwords. The provider sends each password with every request. Defaults to the environment variable RIPE_PASSWORDS, a comma-separated list. Since release 1.121, the RIPE Database does not accept passwords. Use api_key.",
				DeprecationMessage: "Since release 1.121, the RIPE Database does not accept maintainer passwords. Use api_key. A later version removes this setting.",
			},
			"rpki_endpoint": schema.StringAttribute{
				Optional:    true,
				Description: "Base URL of the RIPE NCC RPKI Management API. It must be an https URL. Use https://localcert.ripe.net/api/rpki for the pilot environment. Defaults to the environment variable RIPE_RPKI_ENDPOINT, then to https://my.ripe.net/api/rpki.",
			},
			"rpki_api_key": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "API key for the RPKI Management API. An LIR administrator makes it in the LIR Portal. Defaults to the environment variable RIPE_RPKI_API_KEY. The ripe_roa resource needs it for each call.",
			},
		},
	}
}

// settings are the resolved provider settings. A name in unknown has a value that Terraform does not know yet.
type settings struct {
	endpoint  string
	source    string
	apiKey    string
	passwords []string

	rpkiEndpoint string
	rpkiAPIKey   string

	unknown []string
}

// validateEndpoint checks the URL without echoing it, because it can hold a user name and a password.
func validateEndpoint(raw string) error {
	u, err := url.Parse(raw)
	switch {
	case err != nil || u.Host == "":
		return errors.New("the endpoint is not a valid URL. Use a URL such as https://rest-test.db.ripe.net")
	case u.Scheme != "https":
		return errors.New("the endpoint must use https, because the provider sends credentials with each request")
	case u.User != nil:
		return errors.New("the endpoint must not contain a user name or a password. Use api_key")
	case u.RawQuery != "" || u.Fragment != "":
		return errors.New("the endpoint must not contain a query or a fragment")
	}
	return nil
}

// splitList splits a comma-separated list and drops empty items.
func splitList(s string) []string {
	var out []string
	for item := range strings.SplitSeq(s, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// resolveSettings applies config values first, then the environment. It never puts a credential into a diagnostic.
func resolveSettings(ctx context.Context, m providerModel, getenv func(string) string) (settings, diag.Diagnostics) {
	var s settings
	var diags diag.Diagnostics

	str := func(name string, v types.String, env string) string {
		switch {
		case v.IsUnknown():
			s.unknown = append(s.unknown, name)
			return ""
		case !v.IsNull():
			return v.ValueString()
		}
		return getenv(env)
	}
	s.endpoint = str("endpoint", m.Endpoint, envEndpoint)
	s.source = str("default_source", m.Source, envSource)
	s.apiKey = str("api_key", m.APIKey, envAPIKey)
	s.rpkiEndpoint = str("rpki_endpoint", m.RPKIEndpoint, envRPKIEndpoint)
	s.rpkiAPIKey = str("rpki_api_key", m.RPKIAPIKey, envRPKIAPIKey)

	// The list is one value: one unknown element makes the whole list unknown.
	switch {
	case m.Passwords.IsUnknown():
		s.unknown = append(s.unknown, "passwords")
	case m.Passwords.IsNull():
		s.passwords = splitList(getenv(envPasswords))
	default:
		var items []types.String
		diags.Append(m.Passwords.ElementsAs(ctx, &items, false)...)
		for _, item := range items {
			if item.IsUnknown() {
				s.passwords = nil
				s.unknown = append(s.unknown, "passwords")
				break
			}
			if !item.IsNull() && item.ValueString() != "" {
				s.passwords = append(s.passwords, item.ValueString())
			}
		}
	}

	if s.endpoint != "" {
		if err := validateEndpoint(s.endpoint); err != nil {
			diags.AddAttributeError(path.Root("endpoint"), "Invalid endpoint", err.Error())
		}
	}
	if s.rpkiEndpoint != "" {
		if err := validateEndpoint(s.rpkiEndpoint); err != nil {
			diags.AddAttributeError(path.Root("rpki_endpoint"), "Invalid RPKI endpoint", strings.Replace(err.Error(), "the endpoint", "the RPKI endpoint", 1))
		}
	}
	return s, diags
}

func (p *ripeProvider) ValidateConfig(ctx context.Context, req provider.ValidateConfigRequest, resp *provider.ValidateConfigResponse) {
	for _, name := range []string{"endpoint", "rpki_endpoint"} {
		var endpoint types.String
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(name), &endpoint)...)
		if resp.Diagnostics.HasError() || endpoint.IsNull() || endpoint.IsUnknown() {
			continue
		}
		if err := validateEndpoint(endpoint.ValueString()); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Invalid "+name, err.Error())
		}
	}
}

// Configure builds the client from the current values. It keeps nothing between calls.
func (p *ripeProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var model providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, diags := resolveSettings(ctx, model, os.Getenv)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	cfg := ripe.Config{
		BaseURL:   s.endpoint,
		Source:    s.source,
		APIKey:    s.apiKey,
		Passwords: s.passwords,
		Version:   p.version,
	}
	if h := p.ripeConfig; h != nil {
		if h.BaseURL != "" {
			cfg.BaseURL = h.BaseURL
		}
		if h.Source != "" {
			cfg.Source = h.Source
		}
		if h.APIKey != "" {
			cfg.APIKey = h.APIKey
		}
		if len(h.Passwords) > 0 {
			cfg.Passwords = h.Passwords
		}
		cfg.HTTPClient = h.HTTPClient
		cfg.RetryWait = h.RetryWait
	}

	rpkiCfg := rpki.Config{BaseURL: s.rpkiEndpoint, APIKey: s.rpkiAPIKey, Version: p.version}
	if h := p.rpkiConfig; h != nil {
		if h.BaseURL != "" {
			rpkiCfg.BaseURL = h.BaseURL
		}
		if h.APIKey != "" {
			rpkiCfg.APIKey = h.APIKey
		}
		rpkiCfg.HTTPClient = h.HTTPClient
		rpkiCfg.RetryWait = h.RetryWait
	}

	data := &providerData{client: ripe.New(cfg), source: cfg.Source, rpki: rpki.New(rpkiCfg)}
	if data.source == "" {
		data.source = defaultSource
	}
	// An unknown endpoint or source must not fall back to a default, because the call could reach the wrong database.
	for _, name := range s.unknown {
		switch name {
		case "endpoint", "default_source":
			data.unknown = append(data.unknown, name)
		case "rpki_endpoint":
			data.rpkiUnknown = append(data.rpkiUnknown, name)
		}
	}
	if len(data.unknown) > 0 {
		data.source = ""
	}
	resp.ResourceData = data
	resp.DataSourceData = data
}

func (p *ripeProvider) Resources(_ context.Context) []func() resource.Resource {
	var out []func() resource.Resource
	for _, s := range objectSpecs() {
		out = append(out, newObjectResource(s))
	}
	out = append(out, newRoaResource)
	return out
}

func (p *ripeProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	out := []func() datasource.DataSource{newObjectDataSource, newRoaDataSource}
	for _, s := range objectSpecs() {
		out = append(out, newTypedDataSource(s))
	}
	return out
}
