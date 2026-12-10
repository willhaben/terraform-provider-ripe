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
	// serverSet attributes are Computed only, but an update sends the state value back, because PUT replaces the whole object and RIPE rejects a removal by a maintainer that is not RIPE NCC.
	serverSet []string
	// replaceOnChange attributes plan a replace when the value changes, because RIPE rejects an update of them. Only single-value attributes work.
	replaceOnChange []string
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

// splitListAttrs are the attributes with an RPSL list syntax. RIPE splits a comma list in one value into one line for each item (tested in TEST for mnt-by).
// Free text such as remarks, descr and address is not in this list, because RIPE keeps its commas.
var splitListAttrs = []string{"mnt-by", "mnt-lower", "mnt-routes", "mnt-domains", "mnt-ref", "mnt-irt", "admin-c", "tech-c", "zone-c", "member-of", "mbrs-by-ref", "members", "mp-members"}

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
	"key-cert":     "Manages a `key-cert` object. It stores a public PGP or X.509 key in the RIPE Database.",
}

const (
	noteHandleReuse  = "RIPE does not let you use the key of a deleted object again. The types `person` and `role` share one `nic-hdl` namespace."
	noteUnreferenced = "RIPE deletes this object when no other object references it for 90 days. After that, Terraform plans a create."
	noteReferenced   = "RIPE does not delete an object that another object references. A literal handle in a configuration gives Terraform no order for the destroy. Use a reference to this resource, or `depends_on`, in the objects that name it."
	noteReadLimit    = "Each read of a `person` or `role` object counts against a daily limit of 1,000 for each IP address or account. At the limit, RIPE blocks all queries until midnight UTC. Each refresh and each data source is a read."
	noteNCC          = "Only RIPE NCC can delete an object that has a RIPE NCC maintainer, or change its `org` attribute."
)

const noteReplaceDelete = "RIPE blocks the delete when more specific objects or other references exist, and then the replace fails. Set `lifecycle { prevent_destroy = true }` to stop an unplanned replace."

// notePersonalData names the attributes of a type that hold personal data.
func notePersonalData(attrs string) string {
	return "The attributes " + attrs + " can hold personal data. The state stores them as plain strings."
}

// resourceNotes are extra paragraphs of the resource descriptions.
var resourceNotes = map[string]string{
	"person":       noteHandleReuse + " " + noteUnreferenced + "\n\n" + noteReferenced + "\n\n" + noteReadLimit + "\n\n" + notePersonalData("`address`, `phone`, `fax_no` and `e_mail`"),
	"role":         noteHandleReuse + " " + noteUnreferenced + "\n\n" + noteReferenced + "\n\n" + noteReadLimit + "\n\n" + notePersonalData("`address`, `phone`, `fax_no` and `e_mail`") + "\n\nYou can make the first role and maintainer pair only together in the RIPE web UI.",
	"mntner":       noteUnreferenced + "\n\n" + noteReferenced + "\n\nYou can make the first role and maintainer pair only together in the RIPE web UI. Each change of the object sends e-mail to `notify` and `mnt_nfy`.",
	"organisation": noteHandleReuse + " " + noteUnreferenced + "\n\n" + noteReferenced + "\n\n" + notePersonalData("`address`, `phone`, `fax_no` and `e_mail`"),
	"irt":          noteReferenced + "\n\n" + notePersonalData("`address`, `phone`, `fax_no` and `e_mail`"),
	"key-cert":     "The provider does not use the key to authenticate. The RIPE REST API accepts only API keys, and it does not accept PGP or X.509 signed updates. A `PGPKEY-<id>` line in `auth` of a maintainer needs an existing key-cert when you make the maintainer. RIPE does not check that the key matches the key ID. You cannot delete the key-cert while a maintainer names it in `auth`.",
	"domain":       "RIPE tests the name servers live. A create or an update fails when a name server does not answer correctly. A create also fails when a parent or a child domain exists. Make one object for each zone, for example with `for_each` over the zones. RIPE NCC can change `ds_rdata` outside Terraform with CDS updates.",
	"as-set":       "A new `as-set` needs a hierarchical name, and its parent `aut-num` must exist.",
	"aut-num":      noteNCC,
	"inetnum":      noteNCC,
	"inet6num":     noteNCC,
}

// dataNotes are extra paragraphs of the data source descriptions.
var dataNotes = map[string]string{
	"person":       noteReadLimit + "\n\n" + notePersonalData("`address`, `phone`, `fax_no` and `e_mail`"),
	"role":         noteReadLimit + "\n\n" + notePersonalData("`address`, `phone`, `fax_no` and `e_mail`"),
	"organisation": notePersonalData("`address`, `phone`, `fax_no` and `e_mail`"),
	"irt":          notePersonalData("`address`, `phone`, `fax_no` and `e_mail`") + "\n\n" + noteAuthRead,
	"mntner":       noteAuthRead,
}

const noteAuthRead = "An authenticated read returns the real `auth` lines of a maintainer that the API key authorises. The state then holds these lines, for example `SSO <email>`, as sensitive values. Without a matching key, RIPE filters the lines."

// attrNotes are extra sentences of the attribute descriptions. A key has the form "attribute" for all types, or "type.attribute" for one type. A type key wins.
var attrNotes = map[string]string{
	"notify":                    "RIPE sends an e-mail to this address on each change of the object.",
	"mntner.mnt-nfy":            "RIPE sends an e-mail to this address on each change of an object that this maintainer protects.",
	"sponsoring-org":            "RIPE NCC sets this value.",
	"aut-num.status":            "RIPE NCC sets this value.",
	"inetnum.status":            "RIPE NCC sets the status of most objects.",
	"inet6num.status":           "RIPE NCC sets the status of most objects.",
	"organisation.org-type":     "Only RIPE NCC sets all values except `OTHER`.",
	"organisation.organisation": "The key starts with `ORG-`.",
	"organisation.org-name":     "RIPE accepts only ASCII characters.",
	"organisation.reg-nr":       "RIPE accepts only latin-1 characters.",
	"address":                   "RIPE accepts only latin-1 characters.",
	"abuse-c":                   "It must name a `role` that has `abuse_mailbox`.",
	"irt.irt":                   "The key starts with `IRT-`.",
	"aut-num.org":               "Only RIPE NCC can change this attribute when the object has a RIPE NCC maintainer.",
	"inetnum.org":               "Only RIPE NCC can change this attribute when the object has a RIPE NCC maintainer.",
	"inet6num.org":              "Only RIPE NCC can change this attribute when the object has a RIPE NCC maintainer.",
	"domain.ds-rdata":           "RIPE NCC CDS updates can change this attribute outside Terraform.",
	"inetnum.inetnum":           "RIPE stores the key as a range, for example `192.0.2.0 - 192.0.2.255`.",
	"inet6num.inet6num":         "RIPE stores the key in canonical form.",
	"as-set.as-set":             "The name needs an element that starts with `AS-`. A hierarchical name has elements that a colon separates, for example `AS64496:AS-EXAMPLE`.",
	"route-set.route-set":       "The name needs an element that starts with `RS-`. A hierarchical name has elements that a colon separates.",
	"rtr-set.rtr-set":           "The name needs an element that starts with `RTRS-`. A hierarchical name has elements that a colon separates.",
	"peering-set.peering-set":   "The name needs an element that starts with `PRNG-`. A hierarchical name has elements that a colon separates.",
	"filter-set.filter-set":     "The name needs an element that starts with `FLTR-`. A hierarchical name has elements that a colon separates.",
}

// resourceAttrNotes are write-side sentences, for example replace and set advice. Only the resource description has them. The keys have the same form as in attrNotes.
var resourceAttrNotes = map[string]string{
	"sponsoring-org":            "An update sends it back unchanged.",
	"aut-num.status":            "An update sends it back unchanged.",
	"inetnum.status":            "Set it only when RIPE allows the value.",
	"inet6num.status":           "Set it only when RIPE allows the value. RIPE does not allow a change of the status, so a change replaces the object. " + noteReplaceDelete,
	"inet6num.assignment-size":  "RIPE does not allow a change of this value, so a change replaces the object. " + noteReplaceDelete,
	"organisation.organisation": "A new organisation needs the key `AUTO-1`.",
	"domain.nserver":            "RIPE tests the name server live.",
	"inetnum.inetnum":           "Write the key in this form. A prefix in the configuration plans a replace after an import.",
	"inet6num.inet6num":         "Write the key in this form. Another form plans a replace after an import.",
}

// attrNote returns the note of an attribute. The type key wins over the general key.
func attrNote(ripeType, ripeName string) string {
	if n, ok := attrNotes[ripeType+"."+ripeName]; ok {
		return n
	}
	return attrNotes[ripeName]
}

// resourceAttrNote returns the resource-only note of an attribute. The type key wins over the general key.
func resourceAttrNote(ripeType, ripeName string) string {
	if n, ok := resourceAttrNotes[ripeType+"."+ripeName]; ok {
		return n
	}
	return resourceAttrNotes[ripeName]
}

// caseSensitiveAttrs are free-text RIPE attributes (Appendix A of the RIPE Database documentation). The drift check keeps the case of their values.
// All other attributes are keys, handles, names, numbers, prefixes and e-mail addresses, which RIPE compares without case.
var caseSensitiveAttrs = []string{"descr", "remarks", "address", "org-name", "person", "role", "certif", "geofeed", "signature", "reg-nr"}

// trailingDotAttrs are attributes whose host name RIPE writes without a trailing dot.
var trailingDotAttrs = []string{"nserver"}

var overrides = map[string]typeOverride{
	"person":       {autoKeys: []string{"nic-hdl"}},
	"role":         {autoKeys: []string{"nic-hdl"}, rules: []func(ObjectSpec) objectRule{func(ObjectSpec) objectRule { return roleSelfContactRule }}},
	"aut-num":      {serverSet: []string{"sponsoring-org", "status"}, valueChecks: map[string]valueCheck{"as-name": asNameCheck}},
	"inetnum":      {serverSet: []string{"sponsoring-org"}},
	"inet6num":     {serverSet: []string{"sponsoring-org"}, replaceOnChange: []string{"status", "assignment-size"}},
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
	out.Notes = resourceNotes[spec.RipeType]
	out.DataNotes = dataNotes[spec.RipeType]
	out.Attrs = slices.Clone(spec.Attrs)
	for i := range out.Attrs {
		a := &out.Attrs[i]
		a.CaseSensitive = slices.Contains(caseSensitiveAttrs, a.RipeName)
		a.TrailingDot = slices.Contains(trailingDotAttrs, a.RipeName)
		a.Note = attrNote(spec.RipeType, a.RipeName)
		a.ResourceNote = resourceAttrNote(spec.RipeType, a.RipeName)
		a.ReplaceOnChange = slices.Contains(o.replaceOnChange, a.RipeName)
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
		case slices.Contains(o.serverSet, a.RipeName):
			a.Computed = true
			a.ComputedOnly = true
			a.SendBack = true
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
		if a.Multiple && slices.Contains(splitListAttrs, a.RipeName) {
			rules = append(rules, valueRule(a.TfName, noCommaItem))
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
