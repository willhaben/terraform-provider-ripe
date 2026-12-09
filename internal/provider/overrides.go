package provider

import "slices"

// typeOverride holds the hand-written changes for one object type.
type typeOverride struct {
	// autoKeys accept AUTO-n on create, and the server makes the real key.
	autoKeys []string
	// writeOnly attributes get the write-only companions <name>_wo and <name>_wo_version.
	writeOnly []string
	// computedOnly attributes are GENERATED, and the user cannot set them.
	computedOnly []string
}

var overrides = map[string]typeOverride{
	"person":       {autoKeys: []string{"nic-hdl"}},
	"role":         {autoKeys: []string{"nic-hdl"}},
	"organisation": {autoKeys: []string{"organisation"}},
	"mntner":       {writeOnly: []string{"auth"}},
	"irt":          {writeOnly: []string{"auth"}},
	"key-cert":     {computedOnly: []string{"method", "owner", "fingerpr"}},
}

// applyOverrides returns a copy of spec with the schema rules and the per-type overrides applied.
func applyOverrides(spec ObjectSpec) ObjectSpec {
	o := overrides[spec.RipeType]
	out := spec
	out.Attrs = slices.Clone(spec.Attrs)
	for i := range out.Attrs {
		a := &out.Attrs[i]
		switch {
		case a.RipeName == sourceAttr:
			// The template says MANDATORY, but the provider setting gives the default.
			a.Required = false
			a.Computed = true
		case a.RipeName == createdAttr || a.RipeName == lastModifiedAttr:
			a.Computed = true
			a.ComputedOnly = true
		case slices.Contains(o.computedOnly, a.RipeName):
			a.Computed = true
			a.ComputedOnly = true
		case slices.Contains(o.autoKeys, a.RipeName):
			a.Required = false
			a.Computed = true
			a.AutoKey = true
		case slices.Contains(o.writeOnly, a.RipeName):
			// A config validator asks for this attribute or its write-only companion.
			a.Required = false
			a.Sensitive = true
			a.WriteOnly = true
		}
	}
	return out
}

// objectSpecs returns all generated specs with overrides applied.
func objectSpecs() []ObjectSpec {
	out := make([]ObjectSpec, len(generatedSpecs))
	for i, s := range generatedSpecs {
		out[i] = applyOverrides(s)
	}
	return out
}
