package provider

import (
	"context"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/willhaben/terraform-provider-ripe/internal/ripe"
	"golang.org/x/text/unicode/norm"
)

// autoKeyPattern matches AUTO- followed by one or more digits and then optional letters, in any case, for example AUTO-1 or AUTO-1JS.
var autoKeyPattern = regexp.MustCompile(`(?i)^AUTO-[0-9]+[a-z]*$`)

const autoKeyValue = "AUTO-1"

// values holds the attribute values of one object, by Terraform name.
type values map[string]attr.Value

type attrGetter interface {
	GetAttribute(ctx context.Context, p path.Path, target any) diag.Diagnostics
}

type attrSetter interface {
	SetAttribute(ctx context.Context, p path.Path, val any) diag.Diagnostics
}

// normalise makes the API form and the user form of a value comparable. It applies the conversions that RIPE makes to a value:
// NFC, a soft hyphen to a hyphen, and a non-break space to a space. A is the attribute that holds the value.
func normalise(s string, a AttrSpec) string {
	s = strings.ReplaceAll(norm.NFC.String(s), "\u00ad", "-")
	// Fields also splits on a non-break space, so it turns that space into a normal one.
	s = strings.Join(strings.Fields(s), " ")
	if a.TrailingDot {
		// RIPE removes the trailing dot of the host name in the value.
		host, rest, found := strings.Cut(s, " ")
		s = strings.TrimSuffix(host, ".")
		if found {
			s += " " + rest
		}
	}
	if a.CaseSensitive {
		return s
	}
	return strings.ToLower(s)
}

// filteredComment is the end-of-line comment that RIPE adds to source when it filters an object on read.
const filteredComment = "Filtered"

// apiComment returns the end-of-line comment of an attribute. It drops the Filtered mark on source, because it is not part of the value.
func apiComment(a ripe.Attribute) string {
	if a.Name == sourceAttr && a.Comment == filteredComment {
		return ""
	}
	return a.Comment
}

// apiValue puts an end-of-line comment back into the value, as the user writes it.
func apiValue(a ripe.Attribute) string {
	if c := apiComment(a); c != "" {
		return a.Value + " # " + c
	}
	return a.Value
}

// readValues reads every spec attribute and the id from a plan, state or config.
func readValues(ctx context.Context, src attrGetter, spec ObjectSpec) (values, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := values{}
	var id types.String
	diags.Append(src.GetAttribute(ctx, path.Root(idAttr), &id)...)
	out[idAttr] = id
	for _, a := range spec.Attrs {
		if a.Multiple {
			var v types.List
			diags.Append(src.GetAttribute(ctx, path.Root(a.TfName), &v)...)
			out[a.TfName] = v
		} else {
			var v types.String
			diags.Append(src.GetAttribute(ctx, path.Root(a.TfName), &v)...)
			out[a.TfName] = v
		}
	}
	return out, diags
}

// writeValues writes the values to a state. It does not touch attributes that are not in vals.
func writeValues(ctx context.Context, dst attrSetter, vals values) diag.Diagnostics {
	var diags diag.Diagnostics
	for name, v := range vals {
		diags.Append(dst.SetAttribute(ctx, path.Root(name), v)...)
	}
	return diags
}

// readWriteOnly reads the write-only companions from the config. A null or unknown list gives no lines.
func readWriteOnly(ctx context.Context, config attrGetter, spec ObjectSpec) (map[string][]string, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := map[string][]string{}
	for _, a := range spec.Attrs {
		if !a.WriteOnly {
			continue
		}
		var v types.List
		diags.Append(config.GetAttribute(ctx, path.Root(a.TfName+writeOnlySuffix), &v)...)
		out[a.RipeName] = listStrings(v)
	}
	return out, diags
}

// listStrings returns the known, non-null items of a list.
func listStrings(l types.List) []string {
	if l.IsNull() || l.IsUnknown() {
		return nil
	}
	var out []string
	for _, e := range l.Elements() {
		s, ok := e.(types.String)
		if ok && !s.IsNull() && !s.IsUnknown() {
			out = append(out, s.ValueString())
		}
	}
	return out
}

// toAttributes builds the RIPE attribute list in template order. writeOnly lines follow the normal lines of the same attribute.
func toAttributes(spec ObjectSpec, vals values, writeOnly map[string][]string) []ripe.Attribute {
	var out []ripe.Attribute
	for _, a := range spec.Attrs {
		if a.ComputedOnly && !a.SendBack {
			continue
		}
		v := vals[a.TfName]
		if a.Multiple {
			l, _ := v.(types.List)
			for _, s := range listStrings(l) {
				out = append(out, ripe.Attribute{Name: a.RipeName, Value: s})
			}
		} else {
			s, _ := v.(types.String)
			id, _ := vals[idAttr].(types.String)
			if a.AutoKey && (s.IsNull() || s.IsUnknown() || autoKeyPattern.MatchString(s.ValueString())) && !id.IsNull() && !id.IsUnknown() && id.ValueString() != "" {
				// After create, the id holds the key that the server made from AUTO-n.
				s = id
			}
			switch {
			case !s.IsNull() && !s.IsUnknown():
				out = append(out, ripe.Attribute{Name: a.RipeName, Value: s.ValueString()})
			case a.AutoKey && !a.Required:
				out = append(out, ripe.Attribute{Name: a.RipeName, Value: autoKeyValue})
			}
		}
		for _, s := range writeOnly[a.RipeName] {
			out = append(out, ripe.Attribute{Name: a.RipeName, Value: s})
		}
	}
	return out
}

// fromAttributes turns the API attributes into values. It keeps a prior value when it is equal to the API value after normalisation. It always keeps a prior primary key value.
func fromAttributes(spec ObjectSpec, attrs []ripe.Attribute, prior values) values {
	byName := map[string][]string{}
	for _, a := range attrs {
		byName[a.Name] = append(byName[a.Name], apiValue(a))
	}
	out := values{}
	for _, a := range spec.Attrs {
		api := byName[a.RipeName]
		if a.Multiple {
			p, _ := prior[a.TfName].(types.List)
			if a.WriteOnly {
				// The API filters these values, so the state value is the only good one.
				out[a.TfName] = knownListOrNull(p)
				continue
			}
			out[a.TfName] = mergeList(p, api, a)
			continue
		}
		p, _ := prior[a.TfName].(types.String)
		if a.AutoKey && !p.IsNull() && !p.IsUnknown() && autoKeyPattern.MatchString(p.ValueString()) {
			// The config holds AUTO-n, and the id holds the key from the server.
			out[a.TfName] = p
			continue
		}
		if a.WriteOnly {
			out[a.TfName] = knownStringOrNull(p)
			continue
		}
		if a.PrimaryKey && !p.IsNull() && !p.IsUnknown() {
			// RIPE can rewrite a key, for example a prefix to a range. Read finds the object by id, so the state value is still the same key.
			out[a.TfName] = p
			continue
		}
		out[a.TfName] = mergeString(p, api, a)
	}
	return out
}

func knownListOrNull(l types.List) types.List {
	if l.IsUnknown() || l.IsNull() {
		return types.ListNull(types.StringType)
	}
	return l
}

func knownStringOrNull(s types.String) types.String {
	if s.IsUnknown() {
		return types.StringNull()
	}
	return s
}

// mergeString takes the first API value of a single-valued attribute.
func mergeString(prior types.String, api []string, a AttrSpec) types.String {
	if len(api) == 0 {
		if !prior.IsNull() && !prior.IsUnknown() && normalise(prior.ValueString(), a) == "" {
			return prior
		}
		return types.StringNull()
	}
	if !prior.IsNull() && !prior.IsUnknown() && normalise(prior.ValueString(), a) == normalise(api[0], a) {
		return prior
	}
	return types.StringValue(api[0])
}

// mergeList compares item by item, in order. The API decides the length.
func mergeList(prior types.List, api []string, a AttrSpec) types.List {
	var priorItems []attr.Value
	if !prior.IsNull() && !prior.IsUnknown() {
		priorItems = prior.Elements()
	}
	if len(api) == 0 {
		if !prior.IsNull() && !prior.IsUnknown() && len(priorItems) == 0 {
			return prior
		}
		return types.ListNull(types.StringType)
	}
	items := make([]attr.Value, len(api))
	for i, v := range api {
		items[i] = types.StringValue(v)
		if i < len(priorItems) {
			if p, ok := priorItems[i].(types.String); ok && !p.IsNull() && !p.IsUnknown() && normalise(p.ValueString(), a) == normalise(v, a) {
				items[i] = p
			}
		}
	}
	return types.ListValueMust(types.StringType, items)
}

// primaryKey returns the id of an object: the primary key values joined, as the API shows them.
func primaryKey(spec ObjectSpec, obj *ripe.Object) string {
	var b strings.Builder
	if len(obj.PrimaryKey) > 0 {
		for _, a := range obj.PrimaryKey {
			b.WriteString(a.Value)
		}
		return b.String()
	}
	for _, k := range spec.primaryKeyAttrs() {
		for _, a := range obj.Attributes {
			if a.Name == k.RipeName {
				b.WriteString(a.Value)
				break
			}
		}
	}
	return b.String()
}

// fillUnknown replaces each unknown value with the value from the API response.
func fillUnknown(spec ObjectSpec, vals values, obj *ripe.Object) {
	api := fromAttributes(spec, obj.Attributes, nil)
	for name, v := range vals {
		if !v.IsUnknown() {
			continue
		}
		if name == idAttr {
			vals[name] = types.StringValue(primaryKey(spec, obj))
			continue
		}
		vals[name] = api[name]
	}
}
