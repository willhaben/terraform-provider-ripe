package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/willhaben/terraform-provider-ripe/internal/rpki"
)

var (
	_ datasource.DataSource              = &roaDataSource{}
	_ datasource.DataSourceWithConfigure = &roaDataSource{}
)

// roaDataSource reads one ROA from the RPKI service. It mirrors the ripe_roa resource.
type roaDataSource struct {
	data *providerData
}

func newRoaDataSource() datasource.DataSource {
	return &roaDataSource{}
}

func (d *roaDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "ripe_roa"
}

func (d *roaDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a Route Origin Authorisation (ROA) from the RIPE NCC RPKI service. The data source needs the provider setting rpki_api_key. It fails when the ROA does not exist.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ROA identity in the form AS64496:192.0.2.0/24:24.",
			},
			"asn": schema.StringAttribute{
				Required:    true,
				Description: "AS number that can announce the prefix, in the form AS64496.",
			},
			"prefix": schema.StringAttribute{
				Required:    true,
				Description: "IPv4 or IPv6 prefix in canonical form, for example 192.0.2.0/24.",
			},
			"max_length": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "Maximal length of an announced prefix. If you do not set it, the data source looks for the ROA with a maximal length equal to the length of the prefix.",
			},
			"number_of_valids_caused": schema.Int64Attribute{
				Computed:    true,
				Description: "Number of BGP announcements that this ROA makes valid. The RPKI API sets it.",
			},
			"number_of_invalids_caused": schema.Int64Attribute{
				Computed:    true,
				Description: "Number of BGP announcements that this ROA makes invalid. The RPKI API sets it.",
			},
		},
	}
}

func (d *roaDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	data, ok := req.ProviderData.(*providerData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("The provider data has the type %T. This is a bug in the provider.", req.ProviderData))
		return
	}
	d.data = data
}

func (d *roaDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	c := rpkiClient(d.data, &resp.Diagnostics)
	if c == nil {
		return
	}
	var m roaModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := canonicalPrefix(m.Prefix.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid prefix", err.Error())
		return
	}
	if m.MaxLength.IsNull() || m.MaxLength.IsUnknown() {
		m.MaxLength = types.Int64Value(int64(p.Bits()))
	} else if err := checkMaxLength(p, m.MaxLength.ValueInt64()); err != nil {
		resp.Diagnostics.AddError("Invalid maximal length", err.Error())
		return
	}

	roas, err := c.List(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Cannot read the ROAs", err.Error())
		return
	}
	id := roaID(m.ASN.ValueString(), m.Prefix.ValueString(), m.MaxLength.ValueInt64())
	got, found := findROA(roas, rpki.ROA{ASN: m.ASN.ValueString(), Prefix: m.Prefix.ValueString(), MaxLength: int(m.MaxLength.ValueInt64())})
	if !found {
		resp.Diagnostics.AddError("ROA not found", fmt.Sprintf("The RPKI service has no ROA %q.", id))
		return
	}
	m.ID = types.StringValue(id)
	m.setCounters(got)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}
