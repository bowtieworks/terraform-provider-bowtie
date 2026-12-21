package resources

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/bowtieworks/terraform-provider-bowtie/internal/bowtie/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type cidrPrefixValidator struct {
	version int
}

func (v cidrPrefixValidator) Description(ctx context.Context) string {
	if v.version == 4 || v.version == 6 {
		return fmt.Sprintf("value must be an IPv%d CIDR prefix", v.version)
	}
	return "value must be a CIDR prefix"
}

func (v cidrPrefixValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v cidrPrefixValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	prefix, err := netip.ParsePrefix(req.ConfigValue.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid CIDR prefix",
			"Value must be a valid CIDR prefix: "+err.Error(),
		)
		return
	}

	switch v.version {
	case 4:
		if !prefix.Addr().Is4() {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid IPv4 CIDR prefix", "Value must be an IPv4 CIDR prefix.")
		}
	case 6:
		if !prefix.Addr().Is6() {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid IPv6 CIDR prefix", "Value must be an IPv6 CIDR prefix.")
		}
	}
}

func stringSetToMap(ctx context.Context, value types.Set, attrPath path.Path, allowed map[string]struct{}, diags *diag.Diagnostics) map[string]bool {
	out := map[string]bool{}
	if value.IsNull() || value.IsUnknown() {
		return out
	}

	var values []string
	diags.Append(value.ElementsAs(ctx, &values, false)...)
	if diags.HasError() {
		return out
	}

	for _, item := range values {
		if _, ok := allowed[item]; !ok {
			diags.AddAttributeError(
				attrPath,
				"Unsupported clear field",
				fmt.Sprintf("%q is not a supported clear field.", item),
			)
			continue
		}
		out[item] = true
	}
	return out
}

func validateClearConflicts(ctx context.Context, value types.Set, attrPath path.Path, allowed map[string]struct{}, configured map[string]bool, diags *diag.Diagnostics) {
	clear := stringSetToMap(ctx, value, attrPath, allowed, diags)
	for field := range clear {
		if configured[field] {
			diags.AddAttributeError(
				attrPath,
				"Clear field conflicts with configured value",
				fmt.Sprintf("%q is listed for clearing and is also configured. Remove one of the two settings.", field),
			)
		}
	}
}

func isNotFoundError(err error) bool {
	return client.IsNotFound(err)
}

// sourceRangeValidator accepts what the policy engine does: a CIDR prefix
// without host bits, or a bare address.
type sourceRangeValidator struct{}

func (v sourceRangeValidator) Description(ctx context.Context) string {
	return "value must be an IP address or a CIDR prefix"
}

func (v sourceRangeValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v sourceRangeValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	value := req.ConfigValue.ValueString()
	if addr, err := netip.ParseAddr(value); err == nil && addr.Zone() == "" {
		return
	}
	prefix, err := netip.ParsePrefix(value)
	if err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid source range", "Value must be an IP address or a CIDR prefix: "+err.Error())
		return
	}
	if masked := prefix.Masked(); masked != prefix {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid source range", fmt.Sprintf("%s has host bits set. Did you mean %s?", value, masked))
	}
}

// canonicalIPValidator accepts an address only as the Controller spells it, so
// that reading it back does not look like a change.
type canonicalIPValidator struct{}

func (v canonicalIPValidator) Description(ctx context.Context) string {
	return "value must be an IP address"
}

func (v canonicalIPValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v canonicalIPValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueString()
	addr, err := netip.ParseAddr(value)
	if err != nil || addr.Zone() != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid IP address", fmt.Sprintf("%q is not a valid IP address.", value))
		return
	}
	if addr.String() != value {
		resp.Diagnostics.AddAttributeError(req.Path, "IP address not in canonical form", fmt.Sprintf("Write %q as %q.", value, addr.String()))
	}
}

type taggedValueValueModifier struct {
	typePath      path.Path
	requiresValue map[string]bool
}

func clearWhenTaggedTypeHasNoValue(typePath path.Path, requiresValue map[string]bool) planmodifier.String {
	return taggedValueValueModifier{
		typePath:      typePath,
		requiresValue: requiresValue,
	}
}

func (m taggedValueValueModifier) Description(ctx context.Context) string {
	return "Clears the value when the selected tagged enum variant does not carry one."
}

func (m taggedValueValueModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m taggedValueValueModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	var typeValue types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, m.typePath, &typeValue)...)
	if resp.Diagnostics.HasError() || typeValue.IsNull() || typeValue.IsUnknown() {
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, m.typePath, &typeValue)...)
	}
	if resp.Diagnostics.HasError() || typeValue.IsNull() || typeValue.IsUnknown() {
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, m.typePath, &typeValue)...)
	}
	if resp.Diagnostics.HasError() || typeValue.IsNull() || typeValue.IsUnknown() {
		return
	}
	if !m.requiresValue[typeValue.ValueString()] {
		resp.PlanValue = types.StringNull()
	}
}
