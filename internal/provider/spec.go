package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// AttrSpec describes one attribute of a RIPE object type.
type AttrSpec struct {
	// RipeName is the attribute name in the RIPE Database, for example "mnt-by".
	RipeName string
	// TfName is the Terraform attribute name, for example "mnt_by".
	TfName string
	// Required is true when the template requirement is MANDATORY.
	Required bool
	// Multiple is true when the template cardinality is MULTIPLE.
	Multiple bool
	// PrimaryKey is true when the attribute is part of the primary key.
	PrimaryKey bool
	// Computed is true when the server sets the value (template requirement GENERATED).
	Computed bool
	// Sensitive is true when the value must not show in output. Overrides set it.
	Sensitive bool
	// ComputedOnly is true when the user cannot set the value. Overrides set it.
	ComputedOnly bool
	// SendBack is true when the server sets the value and the update request must send the state value back unchanged. Overrides set it.
	SendBack bool
	// AutoKey is true when the value accepts AUTO-n and the server makes the real key. Overrides set it.
	AutoKey bool
	// WriteOnly is true when the attribute has write-only companions <name>_wo and <name>_wo_version. Overrides set it.
	WriteOnly bool
	// CaseSensitive is true when the value is free text, so the drift check keeps the case. Overrides set it.
	CaseSensitive bool
	// TrailingDot is true when RIPE removes the trailing dot of the host name in the value. Overrides set it.
	TrailingDot bool
	// ReplaceOnChange is true when RIPE rejects a change of the value, so a change replaces the object. Only single-value attributes support it. Overrides set it.
	ReplaceOnChange bool
	// Note is extra text for the attribute description. Overrides set it.
	Note string
	// ResourceNote is write-side text that only the resource description has.
	ResourceNote string
}

// ObjectSpec describes one RIPE object type.
type ObjectSpec struct {
	// RipeType is the RIPE object type, for example "aut-num".
	RipeType string
	// TfType is the Terraform resource type, for example "ripe_aut_num".
	TfType string
	// Description is the resource description. Overrides set it.
	Description string
	// Attrs are the attributes in template order. The provider writes them in this order.
	Attrs []AttrSpec
	// Notes is extra text for the resource description. Overrides set it.
	Notes string
	// DataNotes is extra text for the data source description. Overrides set it.
	DataNotes string
	// Rules check the configuration at plan time. Overrides set them.
	Rules []objectRule
}

const (
	idAttr               = "id"
	sourceAttr           = "source"
	createdAttr          = "created"
	lastModifiedAttr     = "last-modified"
	writeOnlySuffix      = "_wo"
	writeOnlyVersionTail = "_wo_version"
)

// primaryKeyAttrs returns the primary key attributes in template order.
func (s ObjectSpec) primaryKeyAttrs() []AttrSpec {
	var out []AttrSpec
	for _, a := range s.Attrs {
		if a.PrimaryKey {
			out = append(out, a)
		}
	}
	return out
}

// buildSchema returns the Terraform schema of the object type. Apply overrides to the spec first.
func (s ObjectSpec) buildSchema() schema.Schema {
	attrs := map[string]schema.Attribute{
		idAttr: schema.StringAttribute{
			Description: "The primary key of the object as the server returns it, for example `AS64500`, or `192.0.2.0/24AS64500` for a route. Use this value for import.",
			Computed:    true,
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
	}
	for _, a := range s.Attrs {
		attrs[a.TfName] = attrSchema(a)
		if a.WriteOnly {
			attrs[a.TfName+writeOnlySuffix] = schema.ListAttribute{
				Description: fmt.Sprintf("Write-only values of the RIPE attribute `%s`, for example `SSO <email>`. Terraform does not store them in the plan or the state. The provider sends them after the values of `%s`. Set `%s` to a new number when you change these values. This attribute needs Terraform 1.11 or later.", a.RipeName, a.TfName, a.TfName+writeOnlyVersionTail),
				ElementType: types.StringType,
				Optional:    true,
				Sensitive:   true,
				WriteOnly:   true,
			}
			attrs[a.TfName+writeOnlyVersionTail] = schema.Int64Attribute{
				Description: fmt.Sprintf("Change this number to send the values of `%s` to the server again. A change causes an in-place update.", a.TfName+writeOnlySuffix),
				Optional:    true,
			}
		}
	}
	desc := s.Description
	if desc == "" {
		desc = fmt.Sprintf("Manages a RIPE Database `%s` object.", s.RipeType)
	}
	if s.Notes != "" {
		desc += "\n\n" + s.Notes
	}
	return schema.Schema{
		Description: desc,
		Attributes:  attrs,
	}
}

func attrSchema(a AttrSpec) schema.Attribute {
	optional := !a.Required && !a.ComputedOnly
	// The server can change created only when the object is made again, but it changes last-modified on each update.
	keepState := a.Computed && a.RipeName != lastModifiedAttr && (!a.ComputedOnly || a.RipeName == createdAttr || a.SendBack)
	replace := a.PrimaryKey || a.RipeName == sourceAttr
	desc := attrDescription(a)

	if a.Multiple {
		var mods []planmodifier.List
		if keepState {
			mods = append(mods, listplanmodifier.UseStateForUnknown())
		}
		if replace {
			mods = append(mods, listplanmodifier.RequiresReplace())
		}
		return schema.ListAttribute{
			Description:   desc,
			ElementType:   types.StringType,
			Required:      a.Required,
			Optional:      optional,
			Computed:      a.Computed,
			Sensitive:     a.Sensitive,
			PlanModifiers: mods,
		}
	}
	var mods []planmodifier.String
	if keepState {
		mods = append(mods, stringplanmodifier.UseStateForUnknown())
	}
	if replace {
		mods = append(mods, stringplanmodifier.RequiresReplace())
	}
	if a.ReplaceOnChange {
		mods = append(mods, stringplanmodifier.RequiresReplaceIf(func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			// The state keeps the user value when RIPE only changes case or spacing, so compare the normalised values.
			resp.RequiresReplace = normalise(req.PlanValue.ValueString(), a) != normalise(req.StateValue.ValueString(), a) || req.PlanValue.IsNull() != req.StateValue.IsNull()
		}, "RIPE does not allow a change of this attribute, so a change replaces the object.", "RIPE does not allow a change of this attribute, so a change replaces the object."))
	}
	return schema.StringAttribute{
		Description:   desc,
		Required:      a.Required,
		Optional:      optional,
		Computed:      a.Computed,
		Sensitive:     a.Sensitive,
		PlanModifiers: mods,
	}
}

func attrDescription(a AttrSpec) string {
	switch a.RipeName {
	case sourceAttr:
		return "The RIPE Database source of the object, for example `RIPE` or `TEST`. If you do not set it, the provider uses its `default_source` setting. Only the sources `RIPE` and `TEST` accept writes. The GRS sources are read-only. A change replaces the object."
	case createdAttr:
		return "The time when the server made the object. The server sets this value."
	case lastModifiedAttr:
		return "The time of the last change to the object. The server sets this value."
	}
	d := fmt.Sprintf("The RIPE attribute `%s`.", a.RipeName)
	if a.Multiple {
		d += " The provider keeps the order of the items."
	}
	if a.PrimaryKey {
		d += " This attribute is part of the primary key. A change replaces the object."
	}
	switch {
	case a.AutoKey && a.Required:
		d += " For a PGP key, set `PGPKEY-<id>`. For an X.509 certificate, set `AUTO-1`, and the server makes the key `X509-<n>`. Then the `id` attribute holds the key from the server, and the state keeps `AUTO-1`."
	case a.AutoKey:
		d += " Do not set it, and the server makes the key. Then the `id` attribute holds the key from the server. Use `id` in references. If you set `AUTO-1` in the configuration, the state keeps `AUTO-1` and not the real key, so a reference to this attribute does not give the real key." + autoInitialsNote(a)
	case a.WriteOnly:
		d += fmt.Sprintf(" Use it for values that are not secret, for example `SSO <email>` or `PGPKEY-<id>`. Put secret values in `%s`. Set at least one of the two. The provider does not read this value from the server, because the server filters it without a matching API key.", a.TfName+writeOnlySuffix)
	case a.SendBack:
		d += " You cannot set it. The server sets this value, and an update sends it back unchanged."
	case a.ComputedOnly:
		d += " The server sets this value."
	case a.Computed:
		d += " If you do not set it, the server sets it."
	}
	if a.Note != "" {
		d += " " + a.Note
	}
	if a.ResourceNote != "" {
		d += " " + a.ResourceNote
	}
	return d
}

// autoInitialsNote explains the letters after AUTO-1 for a nic-hdl.
func autoInitialsNote(a AttrSpec) string {
	if a.RipeName != "nic-hdl" {
		return ""
	}
	return " If you set `AUTO-1XY`, the server makes a handle with the initials `XY`."
}
