package provider

import "slices"

// typeOverride holds the hand-written changes for one object type.
type typeOverride struct {
	// autoKeys accept AUTO-n on create, and the server makes the real key.
	autoKeys []string
	// requiredAutoKeys accept AUTO-n like autoKeys, but stay Required and have no default value.
	requiredAutoKeys []string
	// writeOnly attributes get the write-only companions <name>_wo and <name>_wo_version.
	writeOnly []string
	// computedOnly attributes are GENERATED, and the user cannot set them.
	computedOnly []string
	// valueChecks check each value of the attribute with the RIPE name.
	valueChecks map[string]valueCheck
	// rules are checks that need more than one attribute. They get the spec, to find the key attribute.
	rules []func(spec ObjectSpec) objectRule
}

// attrChecks check the values of each attribute with the RIPE name, in all object types.
var attrChecks = map[string]valueCheck{
	"country":  twoLetters("country code"),
	"language": twoLetters("language code"),
}

// setPrefixes are the set name elements that RIPE needs in the name of each set type.
var setPrefixes = map[string]string{
	"as-set":      "AS-",
	"route-set":   "RS-",
	"rtr-set":     "RTRS-",
	"peering-set": "PRNG-",
	"filter-set":  "FLTR-",
}

// routeRanges checks holes and pingable against the route prefix, which is the first key attribute.
func routeRanges(spec ObjectSpec) objectRule {
	return routeRangeRule(spec.primaryKeyAttrs()[0].TfName)
}

// descriptions are the resource descriptions, one sentence for each object type.
var descriptions = map[string]string{
	"aut-num":      "Manages an `aut-num` object. It describes an autonomous system (AS) and its routing policy.",
	"as-set":       "Manages an `as-set` object. It groups autonomous system numbers and other AS sets under one name.",
	"route":        "Manages a `route` object. It says which AS announces an IPv4 prefix.",
	"route6":       "Manages a `route6` object. It says which AS announces an IPv6 prefix.",
	"route-set":    "Manages a `route-set` object. It groups route prefixes under one name.",
	"filter-set":   "Manages a `filter-set` object. It names a routing policy filter.",
	"peering-set":  "Manages a `peering-set` object. It groups peerings under one name.",
	"rtr-set":      "Manages an `rtr-set` object. It groups routers under one name.",
	"inet-rtr":     "Manages an `inet-rtr` object. It describes a router that takes part in inter-domain routing.",
	"inetnum":      "Manages an `inetnum` object. It describes a range of IPv4 addresses and its assignment status.",
	"inet6num":     "Manages an `inet6num` object. It describes an IPv6 prefix and its assignment status.",
	"domain":       "Manages a `domain` object. It describes a reverse DNS delegation and its name servers.",
	"person":       "Manages a `person` object. It describes a natural person that is a contact for other objects.",
	"role":         "Manages a `role` object. It describes a group of people or a team that is a contact for other objects.",
	"mntner":       "Manages a `mntner` object. It describes a maintainer that holds the authentication data for other objects.",
	"organisation": "Manages an `organisation` object. It describes an organisation that holds resources or has a relation to them.",
	"irt":          "Manages an `irt` object. It describes an incident response team that handles security reports.",
	"key-cert":     "Manages a `key-cert` object. It stores a public PGP or X.509 key that maintainers can use for authentication.",
}

// caseSensitiveAttrs are free-text RIPE attributes (Appendix A of the RIPE Database documentation). The drift check keeps the case of their values.
// All other attributes are keys, handles, names, numbers, prefixes and e-mail addresses, which RIPE compares without case.
var caseSensitiveAttrs = []string{"descr", "remarks", "address", "org-name", "person", "role", "certif", "geofeed", "signature", "reg-nr"}

// trailingDotAttrs are attributes whose host name RIPE writes without a trailing dot.
var trailingDotAttrs = []string{"nserver"}

var overrides = map[string]typeOverride{
	"person":       {autoKeys: []string{"nic-hdl"}},
	"role":         {autoKeys: []string{"nic-hdl"}, rules: []func(ObjectSpec) objectRule{func(ObjectSpec) objectRule { return roleSelfContactRule }}},
	"aut-num":      {valueChecks: map[string]valueCheck{"as-name": asNameCheck}},
	"route":        {rules: []func(ObjectSpec) objectRule{routeRanges}},
	"route6":       {rules: []func(ObjectSpec) objectRule{routeRanges}},
	"filter-set":   {rules: []func(ObjectSpec) objectRule{func(ObjectSpec) objectRule { return exactlyOneRule("filter", "mp_filter") }}},
	"peering-set":  {rules: []func(ObjectSpec) objectRule{func(ObjectSpec) objectRule { return exactlyOneRule("peering", "mp_peering") }}},
	"organisation": {autoKeys: []string{"organisation"}},
	"mntner":       {writeOnly: []string{"auth"}},
	"irt":          {writeOnly: []string{"auth"}},
	"key-cert":     {computedOnly: []string{"method", "owner", "fingerpr"}, requiredAutoKeys: []string{"key-cert"}},
}

// applyOverrides returns a copy of spec with the schema rules and the per-type overrides applied.
func applyOverrides(spec ObjectSpec) ObjectSpec {
	o := overrides[spec.RipeType]
	out := spec
	out.Description = descriptions[spec.RipeType]
	out.Attrs = slices.Clone(spec.Attrs)
	for i := range out.Attrs {
		a := &out.Attrs[i]
		a.CaseSensitive = slices.Contains(caseSensitiveAttrs, a.RipeName)
		a.TrailingDot = slices.Contains(trailingDotAttrs, a.RipeName)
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
		case slices.Contains(o.requiredAutoKeys, a.RipeName):
			// A PGP key-cert needs a real key, so the value stays Required and has no AUTO-1 default.
			a.AutoKey = true
		case slices.Contains(o.writeOnly, a.RipeName):
			// A config validator asks for this attribute or its write-only companion.
			a.Required = false
			a.Sensitive = true
			a.WriteOnly = true
		}
	}
	out.Rules = buildRules(out, o)
	return out
}

// buildRules returns the plan-time rules of the type, in this order: value checks, set name, cross-attribute rules, empty strings.
func buildRules(spec ObjectSpec, o typeOverride) []objectRule {
	var rules []objectRule
	for _, a := range spec.Attrs {
		if check, ok := attrChecks[a.RipeName]; ok {
			rules = append(rules, valueRule(a.TfName, check))
		}
		if check, ok := o.valueChecks[a.RipeName]; ok {
			rules = append(rules, valueRule(a.TfName, check))
		}
		if prefix, ok := setPrefixes[spec.RipeType]; ok && a.PrimaryKey {
			rules = append(rules, valueRule(a.TfName, setNameCheck(prefix)))
		}
	}
	for _, mk := range o.rules {
		rules = append(rules, mk(spec))
	}
	return append(rules, noEmptyStringRule(ruleAttrNames(spec)))
}

// objectSpecs returns all generated specs with overrides applied.
func objectSpecs() []ObjectSpec {
	out := make([]ObjectSpec, len(generatedSpecs))
	for i, s := range generatedSpecs {
		out[i] = applyOverrides(s)
	}
	return out
}
