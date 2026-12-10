package provider

import (
	"context"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/willhaben/terraform-provider-ripe/internal/rpki"
)

// asnPattern matches an AS number as the RPKI API writes it: the letters AS in upper case and decimal digits.
var asnPattern = regexp.MustCompile(`^AS[0-9]{1,10}$`)

var (
	_ resource.Resource                   = &roaResource{}
	_ resource.ResourceWithConfigure      = &roaResource{}
	_ resource.ResourceWithImportState    = &roaResource{}
	_ resource.ResourceWithModifyPlan     = &roaResource{}
	_ resource.ResourceWithValidateConfig = &roaResource{}
)

// roaFields are the fields of a ROA in the RPKI API, as Terraform attribute names. TestRoaCoverage checks them.
var roaFields = []string{"asn", "prefix", "max_length", "number_of_valids_caused", "number_of_invalids_caused"}

// roaResource manages one ROA. The ROA has no server ID, so the triple of asn, prefix and max_length is the identity.
type roaResource struct {
	data *providerData
}

type roaModel struct {
	ID                     types.String `tfsdk:"id"`
	ASN                    types.String `tfsdk:"asn"`
	Prefix                 types.String `tfsdk:"prefix"`
	MaxLength              types.Int64  `tfsdk:"max_length"`
	NumberOfValidsCaused   types.Int64  `tfsdk:"number_of_valids_caused"`
	NumberOfInvalidsCaused types.Int64  `tfsdk:"number_of_invalids_caused"`
}

func newRoaResource() resource.Resource {
	return &roaResource{}
}

func (r *roaResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "ripe_roa"
}

func (r *roaResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Route Origin Authorisation (ROA) in the RIPE NCC RPKI service. A ROA says that an AS can announce a prefix up to a maximal length. The ROA has no server ID. A change of any attribute replaces the ROA. The resource needs the provider setting rpki_api_key.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ROA identity in the form AS64496:192.0.2.0/24:24. Use it for import.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"asn": schema.StringAttribute{
				Required:      true,
				Description:   "AS number that can announce the prefix, in the form AS64496.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"prefix": schema.StringAttribute{
				Required:      true,
				Description:   "IPv4 or IPv6 prefix in canonical form, for example 192.0.2.0/24. Host bits must be zero.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"max_length": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "Maximal length of an announced prefix. It defaults to the length of the prefix. Set it only when you need a longer length. RFC 9319 advises against a maximal length that is longer than the prefix.",
			},
			"number_of_valids_caused": schema.Int64Attribute{
				Computed:      true,
				Description:   "Number of BGP announcements that this ROA makes valid. The RPKI API sets it.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"number_of_invalids_caused": schema.Int64Attribute{
				Computed:      true,
				Description:   "Number of BGP announcements that this ROA makes invalid. The RPKI API sets it.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *roaResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	data, ok := req.ProviderData.(*providerData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("The provider data has the type %T. This is a bug in the provider.", req.ProviderData))
		return
	}
	r.data = data
}

// canonicalPrefix returns the prefix in the form that the API uses, or an error for a prefix with host bits.
func canonicalPrefix(s string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(s)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("%q is not a valid prefix", s)
	}
	if p != p.Masked() || p.String() != s {
		return netip.Prefix{}, fmt.Errorf("%q is not in canonical form. Use %q", s, p.Masked().String())
	}
	return p, nil
}

// checkMaxLength makes sure that the maximal length is not shorter than the prefix and not longer than an address.
func checkMaxLength(p netip.Prefix, maxLength int64) error {
	if maxLength < int64(p.Bits()) || maxLength > int64(p.Addr().BitLen()) {
		return fmt.Errorf("max_length must be between %d and %d for the prefix %s", p.Bits(), p.Addr().BitLen(), p)
	}
	return nil
}

// ValidateConfig checks the values that are known at validate time.
func (r *roaResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m roaModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !m.ASN.IsNull() && !m.ASN.IsUnknown() && !asnPattern.MatchString(m.ASN.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("asn"), "Invalid AS number",
			fmt.Sprintf("The AS number %q is not valid. Use the form AS64496, with the letters AS in upper case.", m.ASN.ValueString()))
	}
	if m.Prefix.IsNull() || m.Prefix.IsUnknown() {
		return
	}
	p, err := canonicalPrefix(m.Prefix.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("prefix"), "Invalid prefix", err.Error())
		return
	}
	if !m.MaxLength.IsNull() && !m.MaxLength.IsUnknown() {
		if err := checkMaxLength(p, m.MaxLength.ValueInt64()); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("max_length"), "Invalid maximal length", err.Error())
		}
	}
}

// ModifyPlan sets max_length to the prefix length when the configuration has no value. It also asks for a
// replacement when max_length changes, because a ROA cannot change in place.
func (r *roaResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan, config, state roaModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.MaxLength.IsNull() && !plan.Prefix.IsUnknown() {
		p, err := netip.ParsePrefix(plan.Prefix.ValueString())
		if err != nil {
			return
		}
		plan.MaxLength = types.Int64Value(int64(p.Bits()))
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("max_length"), plan.MaxLength)...)
	}
	if req.State.Raw.IsNull() || plan.MaxLength.IsUnknown() {
		return
	}
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if !resp.Diagnostics.HasError() && !state.MaxLength.Equal(plan.MaxLength) {
		resp.RequiresReplace = append(resp.RequiresReplace, path.Root("max_length"))
	}
}

func (r *roaResource) client(diags interface{ AddError(string, string) }) *rpki.Client {
	return rpkiClient(r.data, diags)
}

// rpkiClient returns the RPKI client, or adds an error when the provider cannot give one.
func rpkiClient(data *providerData, diags interface{ AddError(string, string) }) *rpki.Client {
	if data == nil || data.rpki == nil {
		diags.AddError("Provider not configured", "The provider has no RPKI client. This is a bug in the provider.")
		return nil
	}
	if len(data.rpkiUnknown) > 0 {
		diags.AddError("Provider setting is not known yet",
			fmt.Sprintf("The provider setting %q has no value yet, so the provider cannot choose an RPKI endpoint. Set it to a value that Terraform knows at this step.", strings.Join(data.rpkiUnknown, `", "`)))
		return nil
	}
	return data.rpki
}

func roaID(asn, prefix string, maxLength int64) string {
	return asn + ":" + prefix + ":" + strconv.FormatInt(maxLength, 10)
}

// findROA looks for the triple in a list answer. It compares the prefix in canonical form.
func findROA(roas []rpki.ROA, want rpki.ROA) (rpki.ROA, bool) {
	for _, got := range roas {
		if !strings.EqualFold(got.ASN, want.ASN) || got.MaxLength != want.MaxLength {
			continue
		}
		a, errA := netip.ParsePrefix(got.Prefix)
		b, errB := netip.ParsePrefix(want.Prefix)
		if errA == nil && errB == nil && a.Masked() == b.Masked() {
			return got, true
		}
	}
	return rpki.ROA{}, false
}

func (m roaModel) roa() rpki.ROA {
	return rpki.ROA{ASN: m.ASN.ValueString(), Prefix: m.Prefix.ValueString(), MaxLength: int(m.MaxLength.ValueInt64())}
}

func (m *roaModel) setCounters(roa rpki.ROA) {
	m.NumberOfValidsCaused = types.Int64Value(int64(roa.NumberOfValidsCaused))
	m.NumberOfInvalidsCaused = types.Int64Value(int64(roa.NumberOfInvalidsCaused))
}

func (r *roaResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	c := r.client(&resp.Diagnostics)
	if c == nil {
		return
	}
	var m roaModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	roa := m.roa()

	existing, err := c.List(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Cannot list the ROAs", err.Error())
		return
	}
	if _, found := findROA(existing, roa); found {
		resp.Diagnostics.AddError("The ROA already exists",
			fmt.Sprintf("The RPKI service has the ROA %q. Import it, or remove it first.", roaID(roa.ASN, roa.Prefix, m.MaxLength.ValueInt64())))
		return
	}
	if err := c.Publish(ctx, []rpki.ROA{roa}, nil); err != nil {
		resp.Diagnostics.AddError("Cannot create the ROA", err.Error())
		return
	}

	m.ID = types.StringValue(roaID(roa.ASN, roa.Prefix, m.MaxLength.ValueInt64()))
	m.NumberOfValidsCaused = types.Int64Value(0)
	m.NumberOfInvalidsCaused = types.Int64Value(0)
	// The counters are only a hint. A failed list call must not fail a ROA that the API already published.
	if roas, err := c.List(ctx); err == nil {
		if got, found := findROA(roas, roa); found {
			m.setCounters(got)
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *roaResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	c := r.client(&resp.Diagnostics)
	if c == nil {
		return
	}
	var m roaModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	roas, err := c.List(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Cannot read the ROAs", err.Error())
		return
	}
	got, found := findROA(roas, m.roa())
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	m.setCounters(got)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

// Update cannot run: every configurable attribute replaces the ROA.
func (r *roaResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("A ROA cannot change in place", "Every attribute of a ROA forces a replacement. This is a bug in the provider.")
}

func (r *roaResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	c := r.client(&resp.Diagnostics)
	if c == nil {
		return
	}
	var m roaModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	roa := m.roa()
	// The API can reject the removal of a ROA that does not exist, so check first.
	roas, err := c.List(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Cannot list the ROAs", err.Error())
		return
	}
	if _, found := findROA(roas, roa); !found {
		return
	}
	if err := c.Publish(ctx, nil, []rpki.ROA{roa}); err != nil {
		resp.Diagnostics.AddError("Cannot delete the ROA", err.Error())
	}
}

// ImportState reads an id of the form AS64496:192.0.2.0/24:24. The prefix of an IPv6 ROA holds colons, so the
// AS number ends at the first colon and the maximal length starts after the last one.
func (r *roaResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	asn, rest, ok := strings.Cut(req.ID, ":")
	prefix, maxStr, ok2 := strings.CutLast(rest, ":")
	maxLength, err := strconv.ParseInt(maxStr, 10, 64)
	var p netip.Prefix
	if ok && ok2 && err == nil {
		p, err = canonicalPrefix(prefix)
	}
	if !ok || !ok2 || err != nil || !asnPattern.MatchString(asn) {
		resp.Diagnostics.AddError("Invalid import id",
			"Use an id of the form AS64496:192.0.2.0/24:24, with the AS number, the prefix and the maximal length.")
		return
	}
	if err := checkMaxLength(p, maxLength); err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("asn"), asn)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("prefix"), prefix)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("max_length"), maxLength)...)
}
