package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/willhaben/terraform-provider-ripe/internal/ripe"
)

var (
	_ datasource.DataSource              = &typedDataSource{}
	_ datasource.DataSourceWithConfigure = &typedDataSource{}
)

// typedDataSource reads one RIPE object type and mirrors the resource of that type. Its spec has the overrides applied.
type typedDataSource struct {
	spec ObjectSpec
	data *providerData
}

func newTypedDataSource(spec ObjectSpec) func() datasource.DataSource {
	return func() datasource.DataSource {
		return &typedDataSource{spec: spec}
	}
}

func (d *typedDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = d.spec.TfType
}

func (d *typedDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = d.spec.buildDataSourceSchema()
}

func (d *typedDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// buildDataSourceSchema returns the schema of the data source. The primary key attributes are the inputs, and all other attributes are computed.
func (s ObjectSpec) buildDataSourceSchema() schema.Schema {
	attrs := map[string]schema.Attribute{
		idAttr: schema.StringAttribute{
			Computed:    true,
			Description: "The primary key of the object as the server returns it, for example `AS64500`, or `192.0.2.0/24AS64500` for a route.",
		},
	}
	for _, a := range s.Attrs {
		desc := dataAttrDescription(a)
		switch {
		case a.PrimaryKey:
			attrs[a.TfName] = schema.StringAttribute{Required: true, Description: desc, Sensitive: a.Sensitive}
		case a.RipeName == sourceAttr:
			attrs[a.TfName] = schema.StringAttribute{Optional: true, Computed: true, Description: desc}
		case a.Multiple:
			attrs[a.TfName] = schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: desc, Sensitive: a.Sensitive}
		default:
			attrs[a.TfName] = schema.StringAttribute{Computed: true, Description: desc, Sensitive: a.Sensitive}
		}
	}
	desc := strings.Replace(s.Description, "Manages", "Reads", 1)
	if desc == "" {
		desc = fmt.Sprintf("Reads a RIPE Database `%s` object.", s.RipeType)
	}
	if s.DataNotes != "" {
		desc += "\n\n" + s.DataNotes
	}
	return schema.Schema{Description: desc, Attributes: attrs}
}

func dataAttrDescription(a AttrSpec) string {
	switch a.RipeName {
	case sourceAttr:
		return "The RIPE Database source of the object, for example `RIPE` or `TEST`. If you do not set it, the provider uses its `default_source` setting. A data source can also read the read-only GRS sources."
	case createdAttr:
		return "The time when the server made the object."
	case lastModifiedAttr:
		return "The time of the last change to the object."
	}
	d := fmt.Sprintf("The RIPE attribute `%s`.", a.RipeName)
	if a.PrimaryKey {
		d += " This attribute is part of the primary key. Set it to select the object."
	}
	if a.Multiple {
		d += " The items have the order of the API."
	}
	if a.WriteOnly {
		d += " The data source returns the values as the API shows them. If the API key matches a maintainer of the object, the API returns the real lines, and the state then holds them. The provider marks the attribute as sensitive. Without a matching key, the API filters the lines, for example `SSO # Filtered`."
	}
	if a.Note != "" {
		d += " " + a.Note
	}
	return d
}

// attributeValues turns API attributes into values as the API shows them. A data source has no prior state to keep.
func attributeValues(spec ObjectSpec, attrs []ripe.Attribute) values {
	byName := map[string][]string{}
	for _, a := range attrs {
		byName[a.Name] = append(byName[a.Name], apiValue(a))
	}
	out := values{}
	for _, a := range spec.Attrs {
		if a.Multiple {
			out[a.TfName] = mergeList(types.ListNull(types.StringType), byName[a.RipeName], a)
		} else {
			out[a.TfName] = mergeString(types.StringNull(), byName[a.RipeName], a)
		}
	}
	return out
}

// readInputValues reads the primary key attributes and the source from the config.
func readInputValues(ctx context.Context, cfg attrGetter, spec ObjectSpec) (values, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := values{}
	for _, a := range spec.Attrs {
		if !a.PrimaryKey && a.RipeName != sourceAttr {
			continue
		}
		var v types.String
		diags.Append(cfg.GetAttribute(ctx, path.Root(a.TfName), &v)...)
		out[a.TfName] = v
	}
	return out, diags
}

func (d *typedDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	c := ripeClient(d.data, &resp.Diagnostics)
	if c == nil {
		return
	}
	inputs, diags := readInputValues(ctx, req.Config, d.spec)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var key strings.Builder
	for _, k := range d.spec.primaryKeyAttrs() {
		v, _ := inputs[k.TfName].(types.String)
		if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
			resp.Diagnostics.AddAttributeError(path.Root(k.TfName), "Missing value", fmt.Sprintf("The attribute %q must not be empty.", k.TfName))
			return
		}
		key.WriteString(v.ValueString())
	}
	source := d.data.source
	if s, ok := inputs[sourceAttr].(types.String); ok && s.ValueString() != "" {
		source = s.ValueString()
	}

	obj, err := c.Get(ctx, source, d.spec.RipeType, key.String())
	if errors.Is(err, ripe.ErrNotFound) {
		resp.Diagnostics.AddError("RIPE object not found", fmt.Sprintf("The source %q has no object of the type %q with the key %q.", source, d.spec.RipeType, key.String()))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Cannot read %s object %q", d.spec.RipeType, key.String()), err.Error())
		return
	}
	addRipeWarnings(&resp.Diagnostics, obj.Warnings)

	vals := attributeValues(d.spec, obj.Attributes)
	// Terraform needs the input values to stay as the user wrote them, also when the API changes the case.
	for _, k := range d.spec.primaryKeyAttrs() {
		vals[k.TfName] = inputs[k.TfName]
	}
	vals[sourceAttr] = types.StringValue(source)
	vals[idAttr] = types.StringValue(primaryKey(d.spec, obj))
	resp.Diagnostics.Append(writeValues(ctx, &resp.State, vals)...)
}
