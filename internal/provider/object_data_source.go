package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/willhaben/terraform-provider-ripe/internal/ripe"
)

var _ datasource.DataSourceWithConfigure = &objectDataSource{}

// attributeType is the type of one item in the attributes list.
var attributeType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"name":    types.StringType,
	"value":   types.StringType,
	"comment": types.StringType,
}}

type objectDataSourceModel struct {
	Type       types.String `tfsdk:"type"`
	Key        types.String `tfsdk:"key"`
	Source     types.String `tfsdk:"source"`
	ID         types.String `tfsdk:"id"`
	PrimaryKey types.String `tfsdk:"primary_key"`
	Attributes types.List   `tfsdk:"attributes"`
}

// objectDataSource reads one RIPE object of any type as an ordered list of attributes.
type objectDataSource struct {
	data *providerData
}

func newObjectDataSource() datasource.DataSource {
	return &objectDataSource{}
}

func (d *objectDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "ripe_object"
}

func (d *objectDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one object from the RIPE Database. The data source works for each object type that the REST API can read, also for types that have no resource. It returns the attributes in the order of the API. The API can filter some values, for example e-mail addresses. It filters auth lines unless the API key authorises the maintainer. The data source returns the values as the API shows them, so the state can hold real auth lines. They can be sensitive.",
		Attributes: map[string]schema.Attribute{
			"type": schema.StringAttribute{
				Required:    true,
				Description: "RIPE object type, for example aut-num, route or as-block.",
			},
			"key": schema.StringAttribute{
				Required:    true,
				Description: "Primary key of the object, as the API shows it, for example AS64496 or 192.0.2.0/24AS64496.",
			},
			"source": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Source of the object, for example RIPE or TEST. Defaults to the provider setting default_source.",
			},
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Primary key of the object, as the API returns it.",
			},
			"primary_key": schema.StringAttribute{
				Computed:    true,
				Description: "Primary key of the object, as the API returns it. The value is the same as id.",
			},
			"attributes": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Attributes of the object, in the order of the API.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":    schema.StringAttribute{Computed: true, Description: "Attribute name, for example mnt-by."},
						"value":   schema.StringAttribute{Computed: true, Description: "Attribute value."},
						"comment": schema.StringAttribute{Computed: true, Description: "End-of-line comment of the value. It is empty when the value has no comment."},
					},
				},
			},
		},
	}
}

func (d *objectDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *objectDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model objectDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	objType, key := model.Type.ValueString(), model.Key.ValueString()
	if objType == "" || key == "" {
		resp.Diagnostics.AddError("Missing value", "The arguments type and key must not be empty.")
		return
	}
	if d.data == nil || d.data.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has no RIPE Database client. This is a bug in the provider.")
		return
	}
	if len(d.data.unknown) > 0 {
		resp.Diagnostics.AddError("Provider setting is not known yet",
			fmt.Sprintf("The provider setting %q has no value yet, so the provider cannot choose a database. Set it to a value that Terraform knows at this step.", strings.Join(d.data.unknown, `", "`)))
		return
	}

	source := model.Source.ValueString()
	if source == "" {
		source = d.data.source
	}
	obj, err := d.data.client.Get(ctx, source, objType, key)
	if errors.Is(err, ripe.ErrNotFound) {
		resp.Diagnostics.AddError("RIPE object not found", fmt.Sprintf("The source %q has no object of the type %q with the key %q.", source, objType, key))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot read the RIPE object", err.Error())
		return
	}
	addRipeWarnings(&resp.Diagnostics, obj.Warnings)

	items := make([]attr.Value, len(obj.Attributes))
	for i, a := range obj.Attributes {
		items[i] = types.ObjectValueMust(attributeType.AttrTypes, map[string]attr.Value{
			"name":    types.StringValue(a.Name),
			"value":   types.StringValue(a.Value),
			"comment": types.StringValue(apiComment(a)),
		})
	}
	pk := key
	if len(obj.PrimaryKey) > 0 {
		pk = ""
		for _, a := range obj.PrimaryKey {
			pk += a.Value
		}
	}
	model.Source = types.StringValue(source)
	model.ID = types.StringValue(pk)
	model.PrimaryKey = types.StringValue(pk)
	model.Attributes = types.ListValueMust(attributeType, items)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
