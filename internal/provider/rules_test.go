package provider

import (
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func one(s string) ruleValue { return ruleValue{items: []string{s}} }

func many(s ...string) ruleValue { return ruleValue{items: s} }

// issues runs all rules of the type and returns the issue texts, each as attribute plus detail.
func issues(t *testing.T, ripeType string, in ruleInput) []string {
	t.Helper()
	var out []string
	for _, rule := range specFor(t, ripeType).Rules {
		for _, i := range rule(in) {
			out = append(out, i.attr+": "+i.detail)
		}
	}
	return out
}

func TestRules(t *testing.T) {
	unknown := ruleValue{unknown: true}
	tests := []struct {
		name     string
		ripeType string
		in       ruleInput
		want     string // substring of the one expected issue, or empty for none
	}{
		{"country ok", "inetnum", ruleInput{"country": many("NL", "eu # comment")}, ""},
		{"country long", "inetnum", ruleInput{"country": many("NLD")}, "country code"},
		{"country digit", "organisation", ruleInput{"country": one("N1")}, "country code"},
		{"country unknown", "inetnum", ruleInput{"country": ruleValue{unknown: true}}, ""},
		{"language ok", "inetnum", ruleInput{"language": many("de", "EN")}, ""},
		{"language bad", "inet6num", ruleInput{"language": many("german")}, "language code"},
		{"filter only", "filter-set", ruleInput{"filter": one("ANY")}, ""},
		{"mp-filter only", "filter-set", ruleInput{"mp_filter": one("ANY")}, ""},
		{"filter both", "filter-set", ruleInput{"filter": one("ANY"), "mp_filter": one("ANY")}, "only one"},
		{"filter none", "filter-set", ruleInput{}, "Set one of"},
		{"filter unknown", "filter-set", ruleInput{"filter": unknown}, ""},
		{"peering only", "peering-set", ruleInput{"mp_peering": many("AS1")}, ""},
		{"peering both", "peering-set", ruleInput{"peering": many("AS1"), "mp_peering": many("AS2")}, "only one"},
		{"peering empty list", "peering-set", ruleInput{"peering": {}, "mp_peering": many("AS2")}, ""},
		{"hole inside", "route", ruleInput{"route": one("192.0.2.0/24"), "holes": many("192.0.2.128/25, 192.0.2.0/26")}, ""},
		{"hole outside", "route", ruleInput{"route": one("192.0.2.0/24"), "holes": many("198.51.100.0/25")}, "not inside"},
		{"hole too large", "route", ruleInput{"route": one("192.0.2.0/24"), "holes": many("192.0.0.0/16")}, "not inside"},
		{"hole v6", "route6", ruleInput{"route6": one("2001:db8::/32"), "holes": many("2001:db8:1::/48", "2001:db9::/48")}, "2001:db9::/48"},
		{"ping inside", "route", ruleInput{"route": one("192.0.2.0/24"), "pingable": many("192.0.2.7")}, ""},
		{"ping outside", "route", ruleInput{"route": one("192.0.2.0/24"), "pingable": many("192.0.3.7")}, "not inside"},
		{"route unknown", "route", ruleInput{"route": unknown, "pingable": many("192.0.3.7")}, ""},
		{"role self", "role", ruleInput{"nic_hdl": one("ab1-test"), "tech_c": many("AB1-TEST # me")}, "own nic-hdl"},
		{"role other", "role", ruleInput{"nic_hdl": one("AB1-TEST"), "admin_c": many("CD2-TEST")}, ""},
		{"role auto", "role", ruleInput{"nic_hdl": one("AUTO-1"), "admin_c": many("AUTO-1")}, ""},
		{"as-name ok", "aut-num", ruleInput{"as_name": one("EXAMPLE-AS_1")}, ""},
		{"as-name digit", "aut-num", ruleInput{"as_name": one("1EXAMPLE")}, "AS name"},
		{"as-name space", "aut-num", ruleInput{"as_name": one("EXAMPLE AS")}, "AS name"},
		{"as-name reserved", "aut-num", ruleInput{"as_name": one("Accept")}, "reserved"},
		{"as-set ok", "as-set", ruleInput{"as_set": one("as-example")}, ""},
		{"as-set hierarchical", "as-set", ruleInput{"as_set": one("AS64496:AS-EXAMPLE:AS65000")}, ""},
		{"as-set no prefix", "as-set", ruleInput{"as_set": one("EXAMPLE")}, "start with"},
		{"as-set only numbers", "as-set", ruleInput{"as_set": one("AS64496")}, "no component"},
		{"as-set wrong element", "as-set", ruleInput{"as_set": one("AS-A:RS-B")}, "RS-B"},
		{"route-set", "route-set", ruleInput{"route_set": one("AS1:RS-X")}, ""},
		{"rtr-set bad", "rtr-set", ruleInput{"rtr_set": one("RS-X")}, "RTRS-"},
		{"peering-set name", "peering-set", ruleInput{"peering_set": one("PRNG-X"), "peering": many("AS1")}, ""},
		{"filter-set name", "filter-set", ruleInput{"filter_set": one("FLTR-X-"), "filter": one("ANY")}, "FLTR-X-"},
		{"list one item", "person", ruleInput{"mnt_by": many("A-MNT", "B-MNT # one, two")}, ""},
		{"list comma", "person", ruleInput{"mnt_by": many("A-MNT, B-MNT")}, "own list item"},
		{"list comma admin-c", "mntner", ruleInput{"admin_c": many("AB1-TEST,CD2-TEST")}, "own list item"},
		{"list comma members", "as-set", ruleInput{"members": many("AS1, AS2")}, "own list item"},
		{"mnt-routes prefix list", "route", ruleInput{"mnt_routes": many("A-MNT { 192.0.2.0/24, 198.51.100.0/24 }")}, ""},
		{"free text comma", "person", ruleInput{"remarks": many("a, b"), "address": many("Street 1, Vienna")}, ""},
		{"empty string", "aut-num", ruleInput{"descr": many("ok", "")}, "empty string"},
		{"empty certif line", "key-cert", ruleInput{"certif": many("-----BEGIN", "", "abc")}, ""},
		{"empty country", "inetnum", ruleInput{"country": many("")}, "empty string"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := issues(t, tc.ripeType, tc.in)
			if tc.want == "" {
				if len(got) != 0 {
					t.Errorf("issues = %q, want none", got)
				}
				return
			}
			if len(got) != 1 || !strings.Contains(got[0], tc.want) {
				t.Errorf("issues = %q, want one with %q", got, tc.want)
			}
		})
	}
}

func TestRulesRejectInPlan(t *testing.T) {
	f := newFakeRIPE(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{{
			Config:      autNumConfig("1BAD"),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`not a valid AS name`),
		}},
	})
	if f.count() != 0 {
		t.Errorf("fake has %d objects", f.count())
	}
}
