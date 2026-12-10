package provider

import (
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/willhaben/terraform-provider-ripe/internal/ripe"
)

func specFor(t *testing.T, ripeType string) ObjectSpec {
	t.Helper()
	for _, s := range objectSpecs() {
		if s.RipeType == ripeType {
			return s
		}
	}
	t.Fatalf("no spec for %s", ripeType)
	return ObjectSpec{}
}

func strList(items ...string) types.List {
	vals := make([]attr.Value, len(items))
	for i, s := range items {
		vals[i] = types.StringValue(s)
	}
	return types.ListValueMust(types.StringType, vals)
}

func TestNormalise(t *testing.T) {
	tests := map[string]string{
		"  AS64500 ":           "as64500",
		"a\t b   c":            "a b c",
		"Hello # World  Again": "hello # world again",
		"":                     "",
	}
	for in, want := range tests {
		if got := normalise(in, AttrSpec{}); got != want {
			t.Errorf("normalise(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAPIValueRebuildsComment(t *testing.T) {
	if got := apiValue(ripe.Attribute{Value: "AS64500", Comment: "upstream"}); got != "AS64500 # upstream" {
		t.Errorf("got %q", got)
	}
	if got := apiValue(ripe.Attribute{Value: "AS64500"}); got != "AS64500" {
		t.Errorf("got %q", got)
	}
}

func TestMergeString(t *testing.T) {
	tests := []struct {
		name  string
		prior types.String
		api   []string
		want  types.String
	}{
		{"equal after normalisation keeps state", types.StringValue("as64500"), []string{"AS64500"}, types.StringValue("as64500")},
		{"spacing keeps state", types.StringValue("a  b"), []string{"a b"}, types.StringValue("a  b")},
		{"drift takes api", types.StringValue("AS64500"), []string{"AS64501"}, types.StringValue("AS64501")},
		{"null prior takes api", types.StringNull(), []string{"x"}, types.StringValue("x")},
		{"missing in api gives null", types.StringValue("x"), nil, types.StringNull()},
		{"empty prior and missing in api keeps empty", types.StringValue(""), nil, types.StringValue("")},
		{"comment keeps state", types.StringValue("x #  note"), []string{apiValue(ripe.Attribute{Value: "x", Comment: "note"})}, types.StringValue("x #  note")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mergeString(tt.prior, tt.api, AttrSpec{}); !got.Equal(tt.want) {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestMergeList(t *testing.T) {
	tests := []struct {
		name  string
		prior types.List
		api   []string
		want  types.List
	}{
		{"item by item keeps state", strList("as1", "B  c"), []string{"AS1", "b c"}, strList("as1", "B  c")},
		{"order change is drift", strList("a", "b"), []string{"b", "a"}, strList("b", "a")},
		{"one item differs", strList("a", "b"), []string{"A", "x"}, strList("a", "x")},
		{"api is longer", strList("a"), []string{"A", "b"}, strList("a", "b")},
		{"api is shorter", strList("a", "b"), []string{"A"}, strList("a")},
		{"null prior takes api", types.ListNull(types.StringType), []string{"a"}, strList("a")},
		{"empty prior and none in api keeps empty", strList(), nil, strList()},
		{"none in api gives null", strList("a"), nil, types.ListNull(types.StringType)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mergeList(tt.prior, tt.api, AttrSpec{}); !got.Equal(tt.want) {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestFromAttributesAutoKeyAndAuth(t *testing.T) {
	person := specFor(t, "person")
	api := []ripe.Attribute{{Name: "person", Value: "John Doe"}, {Name: "nic-hdl", Value: "JD1-TEST"}}

	got := fromAttributes(person, api, values{"nic_hdl": types.StringValue("AUTO-1")})
	if v := got["nic_hdl"]; !v.Equal(types.StringValue("AUTO-1")) {
		t.Errorf("AUTO-1 in state: nic_hdl = %s, want AUTO-1", v)
	}
	got = fromAttributes(person, api, values{})
	if v := got["nic_hdl"]; !v.Equal(types.StringValue("JD1-TEST")) {
		t.Errorf("empty state: nic_hdl = %s, want JD1-TEST", v)
	}

	mntner := specFor(t, "mntner")
	api = []ripe.Attribute{{Name: "auth", Value: "MD5-PW", Comment: "Filtered"}}
	got = fromAttributes(mntner, api, values{"auth": strList("SSO a@example.net")})
	if v := got["auth"]; !v.Equal(strList("SSO a@example.net")) {
		t.Errorf("auth = %s, want the state value", v)
	}
	got = fromAttributes(mntner, api, values{})
	if v := got["auth"]; !v.IsNull() {
		t.Errorf("auth after import = %s, want null", v)
	}
}

func TestToAttributes(t *testing.T) {
	mntner := specFor(t, "mntner")
	vals := values{
		"mntner":  types.StringValue("EXAMPLE-MNT"),
		"admin_c": strList("A1-TEST"),
		"upd_to":  strList("a@example.net"),
		"auth":    strList("SSO a@example.net"),
		"remarks": strList("one", "two"),
		"mnt_by":  strList("EXAMPLE-MNT"),
		"created": types.StringUnknown(),
		"source":  types.StringValue("TEST"),
	}
	got := toAttributes(mntner, vals, map[string][]string{"auth": {"MD5-PW $1$x"}})
	want := []ripe.Attribute{
		{Name: "mntner", Value: "EXAMPLE-MNT"},
		{Name: "admin-c", Value: "A1-TEST"},
		{Name: "upd-to", Value: "a@example.net"},
		{Name: "auth", Value: "SSO a@example.net"},
		{Name: "auth", Value: "MD5-PW $1$x"},
		{Name: "remarks", Value: "one"},
		{Name: "remarks", Value: "two"},
		{Name: "mnt-by", Value: "EXAMPLE-MNT"},
		{Name: "source", Value: "TEST"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

func TestToAttributesAutoKey(t *testing.T) {
	person := specFor(t, "person")
	nicHdl := func(got []ripe.Attribute) string {
		for _, a := range got {
			if a.Name == "nic-hdl" {
				return a.Value
			}
		}
		return ""
	}
	tests := []struct {
		name   string
		nicHdl types.String
		id     types.String
		want   string
	}{
		{"unknown on create sends AUTO-1", types.StringUnknown(), types.StringUnknown(), "AUTO-1"},
		{"AUTO-2 on create is sent", types.StringValue("AUTO-2"), types.StringUnknown(), "AUTO-2"},
		{"AUTO-1 on update sends the id", types.StringValue("AUTO-1"), types.StringValue("JD1-TEST"), "JD1-TEST"},
		{"a real key is sent", types.StringValue("JD2-TEST"), types.StringValue("JD2-TEST"), "JD2-TEST"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := toAttributes(person, values{"nic_hdl": tt.nicHdl, idAttr: tt.id}, nil)
			if v := nicHdl(got); v != tt.want {
				t.Errorf("nic-hdl = %q, want %q", v, tt.want)
			}
		})
	}
}

func TestToAttributesSkipsComputedOnly(t *testing.T) {
	keyCert := specFor(t, "key-cert")
	vals := values{
		"key_cert":      types.StringValue("PGPKEY-12345678"),
		"method":        types.StringValue("PGP"),
		"owner":         strList("someone"),
		"fingerpr":      types.StringValue("AAAA"),
		"created":       types.StringValue("2026-01-01T00:00:00Z"),
		"last_modified": types.StringValue("2026-01-01T00:00:00Z"),
	}
	for _, a := range toAttributes(keyCert, vals, nil) {
		switch a.Name {
		case "method", "owner", "fingerpr", "created", "last-modified":
			t.Errorf("computed-only attribute %s is in the request", a.Name)
		}
	}
}

func TestPrimaryKey(t *testing.T) {
	route := specFor(t, "route")
	obj := &ripe.Object{Attributes: []ripe.Attribute{{Name: "route", Value: "192.0.2.0/24"}, {Name: "descr", Value: "x"}, {Name: "origin", Value: "AS64500"}}}
	if got := primaryKey(route, obj); got != "192.0.2.0/24AS64500" {
		t.Errorf("from attributes: got %q", got)
	}
	obj.PrimaryKey = []ripe.Attribute{{Name: "route", Value: "192.0.2.0/24"}, {Name: "origin", Value: "AS64501"}}
	if got := primaryKey(route, obj); got != "192.0.2.0/24AS64501" {
		t.Errorf("from primary-key: got %q", got)
	}
}

func TestRouteKeyPattern(t *testing.T) {
	tests := map[string][]string{
		"192.0.2.0/24AS64500":   {"192.0.2.0/24", "AS64500"},
		"2001:db8::/32as64500":  {"2001:db8::/32", "as64500"},
		"192.0.2.0/24":          nil,
		"AS64500":               nil,
		"192.0.2.0/24AS64500AS": nil,
	}
	for in, want := range tests {
		m := routeKeyPattern.FindStringSubmatch(in)
		var got []string
		if m != nil {
			got = m[1:]
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestNormaliseRIPERewrites(t *testing.T) {
	free := AttrSpec{CaseSensitive: true}
	dot := AttrSpec{TrailingDot: true}
	tests := []struct {
		name string
		a    AttrSpec
		in   string
		want string
	}{
		{"NFC composes", AttrSpec{}, "cafe\u0301", "caf\u00e9"},
		{"non-break space", AttrSpec{}, "a\u00a0b", "a b"},
		{"soft hyphen", AttrSpec{}, "a\u00adb", "a-b"},
		{"nserver trailing dot", dot, "ns1.example.net.", "ns1.example.net"},
		{"nserver trailing dot with glue", dot, "NS1.example.net. 192.0.2.1", "ns1.example.net 192.0.2.1"},
		{"other attribute keeps the dot", AttrSpec{}, "ns1.example.net.", "ns1.example.net."},
		{"key ignores case", AttrSpec{}, "AS64500", "as64500"},
		{"free text keeps case", free, "Hello  World", "Hello World"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalise(tt.in, tt.a); got != tt.want {
				t.Errorf("normalise(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestMergeStringFreeTextCase(t *testing.T) {
	free := AttrSpec{CaseSensitive: true}
	if got := mergeString(types.StringValue("Hello"), []string{"hello"}, free); got.ValueString() != "hello" {
		t.Errorf("a case change in free text must show as drift, got %s", got)
	}
	if got := mergeString(types.StringValue("Hello"), []string{"Hello"}, free); got.ValueString() != "Hello" {
		t.Errorf("got %s", got)
	}
	if got := mergeString(types.StringValue("AS1"), []string{"as1"}, AttrSpec{}); got.ValueString() != "AS1" {
		t.Errorf("a case change in a key must keep the state, got %s", got)
	}
}

func TestCaseSensitiveOverrides(t *testing.T) {
	want := map[string]bool{"descr": true, "remarks": true, "certif": true, "mnt-by": false, "as-name": false, "e-mail": false}
	seen := map[string]bool{}
	for _, spec := range objectSpecs() {
		for _, a := range spec.Attrs {
			if w, ok := want[a.RipeName]; ok {
				seen[a.RipeName] = true
				if a.CaseSensitive != w {
					t.Errorf("%s %s: CaseSensitive = %v, want %v", spec.RipeType, a.RipeName, a.CaseSensitive, w)
				}
			}
			if a.TrailingDot != (a.RipeName == "nserver") {
				t.Errorf("%s %s: TrailingDot = %v", spec.RipeType, a.RipeName, a.TrailingDot)
			}
		}
	}
	if len(seen) != len(want) {
		t.Errorf("missing attributes: seen %v", seen)
	}
}
