package provider

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/willhaben/terraform-provider-ripe/internal/ripe"
	"github.com/willhaben/terraform-provider-ripe/internal/rpki"
)

const deleteReason = "Deleted by terraform-provider-ripe"

// routeKeyPattern matches a route id: a prefix (group 1) followed by an AS number such as AS64500 (group 2), in any case.
var routeKeyPattern = regexp.MustCompile(`(?i)^(.+?)(AS[0-9]+)$`)

// writtenAtKey is the private state key that holds the time of the create. It holds no credential.
const writtenAtKey = "written_at"

var (
	// lookupLagWindow is how long RIPE can need to show a change in a lookup. Tests shorten it.
	lookupLagWindow = 15 * time.Second
	// lookupLagPoll is the wait between two lookups while a written object is not visible yet.
	lookupLagPoll = time.Second
)

var (
	_ resource.Resource                   = &objectResource{}
	_ resource.ResourceWithConfigure      = &objectResource{}
	_ resource.ResourceWithImportState    = &objectResource{}
	_ resource.ResourceWithModifyPlan     = &objectResource{}
	_ resource.ResourceWithValidateConfig = &objectResource{}
)

// providerData is what the provider gives to each resource in Configure.
type providerData struct {
	client *ripe.Client
	// source is the default for the source attribute.
	source string
	// unknown names the settings (endpoint or source) that Terraform does not know yet.
	unknown []string
	// rpki is the client of the RPKI Management API.
	rpki *rpki.Client
	// rpkiUnknown names the RPKI settings (the endpoint) that Terraform does not know yet.
	rpkiUnknown []string
}

// objectResource manages one RIPE object type. Its spec has the overrides applied.
type objectResource struct {
	spec ObjectSpec
	data *providerData
}

func newObjectResource(spec ObjectSpec) func() resource.Resource {
	return func() resource.Resource {
		return &objectResource{spec: spec}
	}
}

func (r *objectResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = r.spec.TfType
}

func (r *objectResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.spec.buildSchema()
}

func (r *objectResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig makes sure that each write-only attribute pair has at least one value, and it checks the RIPE rules of the type. Unknown values pass.
func (r *objectResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	for _, a := range r.spec.Attrs {
		if !a.WriteOnly {
			continue
		}
		var plain, wo types.List
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(a.TfName), &plain)...)
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(a.TfName+writeOnlySuffix), &wo)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if plain.IsUnknown() || wo.IsUnknown() {
			continue
		}
		if len(plain.Elements()) == 0 && len(wo.Elements()) == 0 {
			resp.Diagnostics.AddAttributeError(path.Root(a.TfName), "Missing attribute value",
				fmt.Sprintf("The RIPE attribute %q is mandatory. Set at least one value in %q or %q.", a.RipeName, a.TfName, a.TfName+writeOnlySuffix))
		}
	}
	resp.Diagnostics.Append(checkRules(ctx, req.Config, r.spec)...)
}

// ModifyPlan sets the provider source on create when the configuration does not set it.
func (r *objectResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.data == nil || r.data.source == "" {
		return
	}
	var source types.String
	resp.Diagnostics.Append(resp.Plan.GetAttribute(ctx, path.Root(sourceAttr), &source)...)
	if resp.Diagnostics.HasError() || !source.IsUnknown() {
		return
	}
	var configSource types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(sourceAttr), &configSource)...)
	if !configSource.IsNull() {
		return
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(sourceAttr), types.StringValue(r.data.source))...)
}

func (r *objectResource) client(diags interface{ AddError(string, string) }) *ripe.Client {
	return ripeClient(r.data, diags)
}

// ripeClient returns the database client, or adds an error when the provider cannot give one.
func ripeClient(data *providerData, diags interface{ AddError(string, string) }) *ripe.Client {
	if data == nil || data.client == nil {
		diags.AddError("Provider not configured", "The provider has no RIPE Database client. This is a bug in the provider.")
		return nil
	}
	if len(data.unknown) > 0 {
		diags.AddError("Provider setting is not known yet",
			fmt.Sprintf("The provider setting %q has no value yet, so the provider cannot choose a database. Set it to a value that Terraform knows at this step.", strings.Join(data.unknown, `", "`)))
		return nil
	}
	return data.client
}

// addRipeWarnings shows each RIPE warning message as a Terraform warning. The client has already removed credentials from the texts.
func addRipeWarnings(diags *diag.Diagnostics, warnings []ripe.Message) {
	for _, w := range warnings {
		diags.AddWarning("RIPE Database warning", w.String())
	}
}

// sourceOf returns the source of a stored object. It falls back to the provider source, for example after an import.
func (r *objectResource) sourceOf(vals values) string {
	if s, ok := vals[sourceAttr].(types.String); ok && s.ValueString() != "" {
		return s.ValueString()
	}
	return r.data.source
}

// object builds the request object from the plan and the write-only values in the config.
func (r *objectResource) object(vals values, writeOnly map[string][]string) ripe.Object {
	source, _ := vals[sourceAttr].(types.String)
	return ripe.Object{
		Type:       r.spec.RipeType,
		Source:     source.ValueString(),
		Attributes: toAttributes(r.spec, vals, writeOnly),
	}
}

func (r *objectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	c := r.client(&resp.Diagnostics)
	if c == nil {
		return
	}
	vals, diags := readValues(ctx, req.Plan, r.spec)
	resp.Diagnostics.Append(diags...)
	writeOnly, diags := readWriteOnly(ctx, req.Config, r.spec)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	obj, err := c.Create(ctx, r.object(vals, writeOnly))
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Cannot create %s object", r.spec.RipeType), err.Error())
		return
	}
	addRipeWarnings(&resp.Diagnostics, obj.Warnings)

	fillUnknown(r.spec, vals, obj)
	resp.State.Raw = req.Plan.Raw.Copy()
	resp.Diagnostics.Append(writeValues(ctx, &resp.State, vals)...)
	markWritten(ctx, resp.Private, &resp.Diagnostics)
}

func (r *objectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	c := r.client(&resp.Diagnostics)
	if c == nil {
		return
	}
	prior, diags := readValues(ctx, req.State, r.spec)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, _ := prior[idAttr].(types.String)
	if id.IsNull() || id.IsUnknown() || id.ValueString() == "" {
		resp.Diagnostics.AddError("Missing id", "The state has no id. Import the object again.")
		return
	}

	source := r.sourceOf(prior)
	obj, err := c.Get(ctx, source, r.spec.RipeType, id.ValueString())
	if errors.Is(err, ripe.ErrNotFound) {
		obj, err = waitForWrite(ctx, req.Private, func() (*ripe.Object, error) {
			return c.Get(ctx, source, r.spec.RipeType, id.ValueString())
		})
	}
	if errors.Is(err, ripe.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Cannot read %s object %q", r.spec.RipeType, id.ValueString()), err.Error())
		return
	}
	addRipeWarnings(&resp.Diagnostics, obj.Warnings)

	vals := fromAttributes(r.spec, obj.Attributes, prior)
	vals[idAttr] = id
	// RIPE keys have no case, and the answer holds the stored case, so a key that the user typed in lower case becomes the stored form.
	if key := primaryKey(r.spec, obj); strings.EqualFold(key, id.ValueString()) {
		vals[idAttr] = types.StringValue(key)
	}
	resp.Diagnostics.Append(writeValues(ctx, &resp.State, vals)...)
}

func (r *objectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	c := r.client(&resp.Diagnostics)
	if c == nil {
		return
	}
	vals, diags := readValues(ctx, req.Plan, r.spec)
	resp.Diagnostics.Append(diags...)
	writeOnly, diags := readWriteOnly(ctx, req.Config, r.spec)
	resp.Diagnostics.Append(diags...)
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(idAttr), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// RIPE replaces the whole object, so the request also has the write-only lines from the config.
	obj, err := c.Update(ctx, id.ValueString(), r.object(vals, writeOnly))
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Cannot update %s object %q", r.spec.RipeType, id.ValueString()), err.Error())
		return
	}
	addRipeWarnings(&resp.Diagnostics, obj.Warnings)

	fillUnknown(r.spec, vals, obj)
	resp.State.Raw = req.Plan.Raw.Copy()
	resp.Diagnostics.Append(writeValues(ctx, &resp.State, vals)...)
}

func (r *objectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	c := r.client(&resp.Diagnostics)
	if c == nil {
		return
	}
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(idAttr), &id)...)
	prior, diags := readValues(ctx, req.State, r.spec)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	warnings, err := c.Delete(ctx, r.sourceOf(prior), r.spec.RipeType, id.ValueString(), deleteReason)
	addRipeWarnings(&resp.Diagnostics, warnings)
	if err != nil && !errors.Is(err, ripe.ErrNotFound) {
		resp.Diagnostics.AddError(fmt.Sprintf("Cannot delete %s object %q", r.spec.RipeType, id.ValueString()), err.Error())
	}
}

type privateStore interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

// markWritten stores the time of a create, because RIPE can need up to 10 seconds to show the change in a lookup.
func markWritten(ctx context.Context, p privateStore, diags *diag.Diagnostics) {
	b, err := json.Marshal(time.Now().UTC())
	if err != nil {
		diags.AddError("Cannot store the write time", err.Error())
		return
	}
	diags.Append(p.SetKey(ctx, writtenAtKey, b)...)
}

// waitForWrite looks again while a create of the last lookupLagWindow can still be invisible. A 404 long after a create is real, so it comes back at once.
func waitForWrite(ctx context.Context, p privateStore, get func() (*ripe.Object, error)) (*ripe.Object, error) {
	b, _ := p.GetKey(ctx, writtenAtKey)
	var at time.Time
	if len(b) == 0 || json.Unmarshal(b, &at) != nil {
		return nil, ripe.ErrNotFound
	}
	deadline := at.Add(lookupLagWindow)
	for {
		if !time.Now().Before(deadline) {
			return nil, ripe.ErrNotFound
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(lookupLagPoll):
		}
		obj, err := get()
		if !errors.Is(err, ripe.ErrNotFound) {
			return obj, err
		}
	}
}

// ImportState takes the primary key string as the API returns it. Read fills the key attributes and the others from the API value.
func (r *objectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if len(r.spec.primaryKeyAttrs()) == 2 && !routeKeyPattern.MatchString(req.ID) {
		// route and route6 have the prefix and the origin as key.
		resp.Diagnostics.AddError("Invalid import id",
			fmt.Sprintf("The id %q has an incorrect format. Use the prefix followed by the origin, for example 192.0.2.0/24AS64500.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(idAttr), req.ID)...)

	for _, a := range r.spec.Attrs {
		if a.WriteOnly {
			resp.Diagnostics.AddWarning(fmt.Sprintf("Set %s in the configuration", a.TfName),
				fmt.Sprintf("The provider does not read the RIPE attribute %q on import, because the server filters it without a matching API key. Set %q or %q in the configuration. The next apply sends the values to the server.", a.RipeName, a.TfName, a.TfName+writeOnlySuffix))
		}
	}
}
