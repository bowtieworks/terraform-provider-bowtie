package resources

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// unmanagedFields resolves attributes that keep the Controller's value while
// they are left out of the configuration. It collects the ones that changed on
// the Controller between plan and apply, which Terraform cannot accept.
type unmanagedFields struct {
	changed []string
}

// keepUnmanaged returns the value to write for one attribute: the configured
// value, or the Controller's current value when nothing is configured.
func keepUnmanaged[T attr.Value](fields *unmanagedFields, name string, config, plan, current T) T {
	if !config.IsNull() {
		return plan
	}
	if !plan.IsUnknown() && !plan.IsNull() && !plan.Equal(current) {
		fields.changed = append(fields.changed, name)
	}
	return current
}

// fillUnknown replaces an unknown planned value with what the Controller chose.
func fillUnknown[T attr.Value](planned *T, reported T) {
	if (*planned).IsUnknown() {
		*planned = reported
	}
}

// report fails the apply if a setting that Terraform does not manage changed
// after the plan. Writing the planned value back would silently undo that
// change, which for a scoping field can widen access.
func (f *unmanagedFields) report(object string, diags *diag.Diagnostics) {
	if len(f.changed) == 0 {
		return
	}
	diags.AddError(
		"Settings changed since the plan",
		fmt.Sprintf(
			"%s changed on the Controller after this plan was made, in settings that are not part of the configuration: %s. Nothing was written. Run terraform plan again to pick up the change.",
			object, strings.Join(f.changed, ", "),
		),
	)
}

// setFromStrings converts a list from the API. A nil list, which means the
// Controller did not report the field, becomes null.
func setFromStrings(ctx context.Context, values []string, diags *diag.Diagnostics) types.Set {
	if values == nil {
		return types.SetNull(types.StringType)
	}
	set, d := types.SetValueFrom(ctx, types.StringType, values)
	diags.Append(d...)
	return set
}

// setToStrings is the inverse of setFromStrings: null and unknown become nil.
func setToStrings(ctx context.Context, set types.Set, diags *diag.Diagnostics) []string {
	if set.IsNull() || set.IsUnknown() {
		return nil
	}
	values := []string{}
	diags.Append(set.ElementsAs(ctx, &values, false)...)
	return values
}
