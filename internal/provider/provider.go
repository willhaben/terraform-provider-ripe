package provider

import (
	"cmp"
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/willhaben/terraform-provider-ripe/internal/ripe"
)

var _ provider.Provider = &ripeProvider{}

type ripeProvider struct {
	version string
	// ripeConfig replaces the client settings. Tests set it to use a fake server.
	ripeConfig *ripe.Config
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
	resp.Schema = schema.Schema{}
}

func (p *ripeProvider) Configure(_ context.Context, _ provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg ripe.Config
	if p.ripeConfig != nil {
		cfg = *p.ripeConfig
	}
	cfg.Version = p.version
	resp.ResourceData = &providerData{
		client: ripe.New(cfg),
		source: cmp.Or(cfg.Source, "RIPE"),
	}
}

func (p *ripeProvider) Resources(_ context.Context) []func() resource.Resource {
	var out []func() resource.Resource
	for _, s := range objectSpecs() {
		out = append(out, newObjectResource(s))
	}
	return out
}

func (p *ripeProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return nil
}
