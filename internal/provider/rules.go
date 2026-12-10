package provider

import (
	"context"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ruleValue is the configured value of one attribute.
type ruleValue struct {
	// items are the known string values. A string attribute has at most one.
	items []string
	// unknown is true when Terraform does not know the value or one of the list items yet.
	unknown bool
}

// isSet reports whether the user gave at least one value, or the value is not known yet.
func (v ruleValue) isSet() bool { return len(v.items) > 0 || v.unknown }

// ruleInput holds the configured values of one object, by Terraform attribute name. A null attribute is absent.
type ruleInput map[string]ruleValue

// ruleIssue is one rule violation. Attr is the Terraform attribute name.
type ruleIssue struct {
	attr   string
	detail string
}

// objectRule checks the configured values of one object. It needs no database data.
type objectRule func(in ruleInput) []ruleIssue

// valueCheck checks one value, without its comment. It returns an error text, or an empty string when the value is correct.
type valueCheck func(value string) string

// valueRule applies check to each known value of the attribute tfName.
func valueRule(tfName string, check valueCheck) objectRule {
	return func(in ruleInput) []ruleIssue {
		var out []ruleIssue
		for _, item := range in[tfName].items {
			// An empty string has its own rule.
			if item == "" {
				continue
			}
			if msg := check(stripComment(item)); msg != "" {
				out = append(out, ruleIssue{tfName, msg})
			}
		}
		return out
	}
}

// exactlyOneRule needs exactly one of two attributes. It skips the check while one of them is unknown.
func exactlyOneRule(first, second string) objectRule {
	return func(in ruleInput) []ruleIssue {
		a, b := in[first], in[second]
		if a.unknown || b.unknown || a.isSet() != b.isSet() {
			return nil
		}
		if a.isSet() {
			return []ruleIssue{{second, fmt.Sprintf("Set only one of %q and %q, not both.", first, second)}}
		}
		return []ruleIssue{{first, fmt.Sprintf("Set one of %q and %q.", first, second)}}
	}
}

// noEmptyStringRule rejects an empty string in the attributes tfNames, because RIPE answers with a syntax error.
func noEmptyStringRule(tfNames []string) objectRule {
	return func(in ruleInput) []ruleIssue {
		var out []ruleIssue
		for _, n := range tfNames {
			if slices.Contains(in[n].items, "") {
				out = append(out, ruleIssue{n, "The value must not be an empty string."})
			}
		}
		return out
	}
}

// stripComment removes the end-of-line comment, which starts at the first #, and the space around the value.
func stripComment(s string) string {
	value, _, _ := strings.Cut(s, "#")
	return strings.TrimSpace(value)
}

// noCommaItem rejects a comma outside braces in one list item. RIPE splits such an item into several lines, so the state would differ from the stored lines.
// A comma inside braces is part of a value, for example a prefix list in mnt-routes.
func noCommaItem(v string) string {
	depth := 0
	for _, r := range v {
		switch r {
		case '{':
			depth++
		case '}':
			depth--
		case ',':
			if depth <= 0 {
				return fmt.Sprintf("The item %q has a comma. RIPE splits it into several lines. Put each value in its own list item.", v)
			}
		}
	}
	return ""
}

// twoLetters checks a value that RIPE writes as two letters, for example a country code. The check has no code list.
func twoLetters(what string) valueCheck {
	return func(v string) string {
		if !twoLetterPattern.MatchString(v) {
			return fmt.Sprintf("The value %q is not a %s. Use two letters.", v, what)
		}
		return ""
	}
}

// twoLetterPattern matches exactly two ASCII letters, in any case.
var twoLetterPattern = regexp.MustCompile(`^[A-Za-z]{2}$`)

// asNamePattern matches a word that starts with a letter and has only letters, digits, underscores and hyphens.
var asNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// reservedWords are the words that RPSL reserves, so a name cannot use them.
var reservedWords = []string{"any", "as-any", "rs-any", "peeras", "and", "or", "not", "atomic", "from", "to", "at", "action",
	"accept", "announce", "except", "refine", "networks", "into", "inbound", "outbound"}

func asNameCheck(v string) string {
	switch {
	case !asNamePattern.MatchString(v):
		return fmt.Sprintf("The value %q is not a valid AS name. Use one word that starts with a letter and has only letters, digits, underscores and hyphens.", v)
	case slices.Contains(reservedWords, strings.ToLower(v)):
		return fmt.Sprintf("The value %q is a reserved RPSL word. Use a different name.", v)
	}
	return ""
}

// setComponentPattern matches one component of a set name: it starts with a letter, ends with a letter or a digit, and has only letters, digits, underscores and hyphens.
var setComponentPattern = regexp.MustCompile(`^[A-Za-z]([A-Za-z0-9_-]*[A-Za-z0-9])?$`)

// asNumberPattern matches an AS number, in any case, for example AS64500.
var asNumberPattern = regexp.MustCompile(`(?i)^AS[0-9]+$`)

// setNameCheck checks a set name. Components are separated by colons. Each component is an AS number or a set name with the prefix.
// At least one component must have the prefix.
func setNameCheck(prefix string) valueCheck {
	return func(v string) string {
		hasPrefix := false
		for c := range strings.SplitSeq(v, ":") {
			switch {
			case asNumberPattern.MatchString(c):
			case strings.HasPrefix(strings.ToUpper(c), prefix) && setComponentPattern.MatchString(c):
				hasPrefix = true
			default:
				return fmt.Sprintf("The component %q of the name %q is not an AS number and does not start with %q.", c, v, prefix)
			}
		}
		if !hasPrefix {
			return fmt.Sprintf("The name %q has no component that starts with %q.", v, prefix)
		}
		return ""
	}
}

// routeRangeRule needs each value of holes to be a prefix inside the route prefix. It needs each value of pingable to be an address inside it.
// A value can hold several items that a comma separates. Values that are not valid are left to RIPE.
func routeRangeRule(routeAttr string) objectRule {
	return func(in ruleInput) []ruleIssue {
		route := in[routeAttr]
		if route.unknown || len(route.items) != 1 {
			return nil
		}
		prefix, err := netip.ParsePrefix(stripComment(route.items[0]))
		if err != nil {
			return nil
		}
		prefix = prefix.Masked()
		var out []ruleIssue
		for _, item := range in["holes"].items {
			for h := range commaItems(stripComment(item)) {
				p, err := netip.ParsePrefix(h)
				if err == nil && (p.Addr().Is4() != prefix.Addr().Is4() || p.Bits() < prefix.Bits() || !prefix.Contains(p.Addr())) {
					out = append(out, ruleIssue{"holes", fmt.Sprintf("The hole %q is not inside the route prefix %q.", h, prefix)})
				}
			}
		}
		for _, item := range in["pingable"].items {
			for h := range commaItems(stripComment(item)) {
				a, err := netip.ParseAddr(h)
				if err == nil && !prefix.Contains(a) {
					out = append(out, ruleIssue{"pingable", fmt.Sprintf("The address %q is not inside the route prefix %q.", h, prefix)})
				}
			}
		}
		return out
	}
}

// commaItems splits s at commas and gives each item without space around it. It skips empty items.
func commaItems(s string) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		for p := range strings.SplitSeq(s, ",") {
			if p = strings.TrimSpace(p); p != "" && !yield(p) {
				return
			}
		}
	}
}

// roleSelfContactRule rejects a role that names its own nic-hdl in admin-c or tech-c. It skips AUTO keys, because the real handle is not known yet.
func roleSelfContactRule(in ruleInput) []ruleIssue {
	hdl := in["nic_hdl"]
	if hdl.unknown || len(hdl.items) != 1 || autoKeyPattern.MatchString(stripComment(hdl.items[0])) {
		return nil
	}
	self := strings.ToUpper(stripComment(hdl.items[0]))
	var out []ruleIssue
	for _, name := range []string{"admin_c", "tech_c"} {
		for _, item := range in[name].items {
			if strings.ToUpper(stripComment(item)) == self {
				out = append(out, ruleIssue{name, fmt.Sprintf("A role must not name its own nic-hdl %q in %s.", hdl.items[0], strings.ReplaceAll(name, "_", "-"))})
			}
		}
	}
	return out
}

// readRuleInput reads the configured values of all attributes, and of the write-only companions.
func readRuleInput(ctx context.Context, cfg attrGetter, spec ObjectSpec) (ruleInput, diag.Diagnostics) {
	var diags diag.Diagnostics
	in := ruleInput{}
	for _, a := range spec.Attrs {
		names := []string{a.TfName}
		if a.WriteOnly {
			names = append(names, a.TfName+writeOnlySuffix)
		}
		for _, n := range names {
			if a.Multiple || n != a.TfName {
				var l types.List
				diags.Append(cfg.GetAttribute(ctx, path.Root(n), &l)...)
				in[n] = listRuleValue(l)
				continue
			}
			var s types.String
			diags.Append(cfg.GetAttribute(ctx, path.Root(n), &s)...)
			switch {
			case s.IsUnknown():
				in[n] = ruleValue{unknown: true}
			case !s.IsNull():
				in[n] = ruleValue{items: []string{s.ValueString()}}
			}
		}
	}
	return in, diags
}

func listRuleValue(l types.List) ruleValue {
	if l.IsUnknown() {
		return ruleValue{unknown: true}
	}
	var v ruleValue
	for _, e := range l.Elements() {
		s, ok := e.(types.String)
		switch {
		case !ok || s.IsUnknown():
			v.unknown = true
		case !s.IsNull():
			v.items = append(v.items, s.ValueString())
		}
	}
	return v
}

// checkRules runs the rules of the spec on the configuration. Each issue becomes an attribute error.
func checkRules(ctx context.Context, cfg attrGetter, spec ObjectSpec) diag.Diagnostics {
	in, diags := readRuleInput(ctx, cfg, spec)
	if diags.HasError() {
		return diags
	}
	for _, rule := range spec.Rules {
		for _, issue := range rule(in) {
			diags.AddAttributeError(path.Root(issue.attr), "Invalid value for the RIPE rules", issue.detail)
		}
	}
	return diags
}

// emptyValueAttrs are attributes where an empty line is part of the value: the armored PGP block of a key-cert has one.
var emptyValueAttrs = []string{"certif"}

// ruleAttrNames returns the Terraform names of the attributes that must not hold an empty string, with the write-only companions.
func ruleAttrNames(spec ObjectSpec) []string {
	var out []string
	for _, a := range spec.Attrs {
		if slices.Contains(emptyValueAttrs, a.RipeName) {
			continue
		}
		out = append(out, a.TfName)
		if a.WriteOnly {
			out = append(out, a.TfName+writeOnlySuffix)
		}
	}
	return out
}
