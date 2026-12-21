package resources

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestKeepUnmanaged(t *testing.T) {
	null, a, b := types.StringNull(), types.StringValue("a"), types.StringValue("b")

	for _, tt := range []struct {
		name                  string
		config, plan, current types.String
		want                  types.String
		conflict              bool
	}{
		{"configured value wins", a, a, b, a, false},
		{"unconfigured keeps the Controller's", null, b, b, b, false},
		{"unknown takes the Controller's", null, types.StringUnknown(), b, b, false},
		{"changed since the plan", null, a, b, b, true},
	} {
		var fields unmanagedFields
		var diags diag.Diagnostics
		if got := keepUnmanaged(&fields, "field", tt.config, tt.plan, tt.current); !got.Equal(tt.want) {
			t.Errorf("%s: got %s, want %s", tt.name, got, tt.want)
		}
		fields.report("Object", &diags)
		if diags.HasError() != tt.conflict {
			t.Errorf("%s: conflict = %t, want %t", tt.name, diags.HasError(), tt.conflict)
		}
	}
}

func TestDNSStrategyFollowsTheSwitch(t *testing.T) {
	for _, tt := range []struct {
		strategy dnsStrategy
		enabled  bool
		current  string
		want     string
	}{
		{dns64Strategy, true, "", "preferred"},
		{dns64Strategy, true, "fallback", "fallback"},
		{dns64Strategy, false, "fallback", "never"},
		{dns64Strategy, true, "never", "preferred"},
		{resolverStrategy, false, "exclusive", "exclusive"},
		{resolverStrategy, true, "exclusive", "drop"},
		{resolverStrategy, false, "drop", "overlay"},
	} {
		if got := tt.strategy.choose(tt.enabled, tt.current); got != tt.want {
			t.Errorf("%s enabled=%t current=%q: got %q, want %q", tt.strategy.name, tt.enabled, tt.current, got, tt.want)
		}
	}
}

func TestNextOrder(t *testing.T) {
	for _, tt := range []struct {
		planned  types.Int64
		index    int
		previous int64
		want     int64
	}{
		{types.Int64Unknown(), 0, -1, 0},
		{types.Int64Unknown(), 1, 0, 1},
		{types.Int64Unknown(), 1, 7, 8},
		{types.Int64Value(3), 1, 7, 3},
	} {
		if got := nextOrder(tt.planned, tt.index, tt.previous); got != tt.want {
			t.Errorf("nextOrder(%s, %d, %d) = %d, want %d", tt.planned, tt.index, tt.previous, got, tt.want)
		}
	}
}

func TestResourceLocationWithUnknownValues(t *testing.T) {
	set, unknown := types.StringValue("10.0.0.1"), types.StringUnknown()
	for _, tt := range []struct {
		name     string
		location resourceLocationModel
		invalid  bool
	}{
		{"one unknown", resourceLocationModel{IP: unknown}, false},
		{"several unknown", resourceLocationModel{IP: unknown, CIDR: unknown}, false},
		{"one set and one unknown", resourceLocationModel{IP: set, CIDR: unknown}, false},
		{"two set", resourceLocationModel{IP: set, CIDR: set}, true},
		{"none", resourceLocationModel{}, true},
	} {
		if got := validateResourceLocation(&tt.location).HasError(); got != tt.invalid {
			t.Errorf("%s: invalid = %t, want %t", tt.name, got, tt.invalid)
		}
	}
}

func TestAddressValidators(t *testing.T) {
	for _, tt := range []struct {
		validator validator.String
		value     string
		valid     bool
	}{
		{sourceRangeValidator{}, "192.0.2.0/24", true},
		{sourceRangeValidator{}, "192.0.2.7", true},
		{sourceRangeValidator{}, "192.0.2.7/24", false},
		{sourceRangeValidator{}, "example.com", false},
		{sourceRangeValidator{}, "fe80::1%eth0", false},
		{canonicalIPValidator{}, "2001:db8::1", true},
		{canonicalIPValidator{}, "2001:DB8:0::1", false},
		{canonicalIPValidator{}, "192.0.2.0/24", false},
		{durationValidator{}, "10m", true},
		{durationValidator{}, "-1m", false},
		{durationValidator{}, "10", false},
	} {
		var resp validator.StringResponse
		tt.validator.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(tt.value)}, &resp)
		if resp.Diagnostics.HasError() == tt.valid {
			t.Errorf("%T(%q): valid = %t, want %t", tt.validator, tt.value, !tt.valid, tt.valid)
		}
	}
}
