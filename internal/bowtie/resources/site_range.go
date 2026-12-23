package resources

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/bowtieworks/terraform-provider-bowtie/internal/bowtie/client"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &siteRangeResource{}
var _ resource.ResourceWithImportState = &siteRangeResource{}
var _ resource.ResourceWithModifyPlan = &siteRangeResource{}
var _ resource.ResourceWithValidateConfig = &siteRangeResource{}

type siteRangeResource struct {
	client *client.Client
}

type siteRangeResourceModel struct {
	ID          types.String `tfsdk:"id"`
	SiteID      types.String `tfsdk:"site_id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	IPV4Range   types.String `tfsdk:"ipv4_range"`
	IPV6Range   types.String `tfsdk:"ipv6_range"`
	Weight      types.Int64  `tfsdk:"weight"`
	Metric      types.Int64  `tfsdk:"metric"`
	LastUpdated types.String `tfsdk:"last_updated"`

	NextHop                 types.String `tfsdk:"next_hop"`
	AllowNAT64              types.Bool   `tfsdk:"allow_nat64"`
	IncludeOnlySites        types.Set    `tfsdk:"include_only_sites"`
	ApplyStrategy           types.String `tfsdk:"apply_strategy"`
	ApplyStrategyPercentage types.Int64  `tfsdk:"apply_strategy_percentage"`
	MatchOnlyDeviceOS       types.String `tfsdk:"match_only_device_os"`
	MatchOnlyDeviceType     types.String `tfsdk:"match_only_device_type"`
	MatchOnlyOwnership      types.String `tfsdk:"match_only_ownership"`
	MatchOnlyDeviceGroups   types.Set    `tfsdk:"match_only_device_groups"`
	MatchOnlyUserGroups     types.Set    `tfsdk:"match_only_user_groups"`
}

func NewSiteRangeResource() resource.Resource {
	return &siteRangeResource{}
}

func (sr *siteRangeResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_site_range"
}

func (sr *siteRangeResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: `
Site *ranges* declare which addresses, if any, a given site is capable of serving.

A given site may be associated with more than one range.

A range applies to every device unless it is limited with ` + "`apply_strategy`" + ` or a ` + "`match_only_`" + ` attribute. These attributes, and ` + "`include_only_sites`" + `, ` + "`next_hop`" + `, and ` + "`allow_nat64`" + `, keep the value set on the Controller while they are left out of the configuration.
`,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Internal resource ID.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"last_updated": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Provider metadata for when the last update was performed via Terraform for this resource.",
			},
			"site_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The Site ID that this range should be associated with.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The human readable name of this range.",
			},
			"description": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Long-form description for this site.",
			},
			"ipv4_range": schema.StringAttribute{
				MarkdownDescription: "The IPv4 CIDR range for this site range. **Mutually exclusive with `ipv6_range`**.",
				Optional:            true,
			},
			"ipv6_range": schema.StringAttribute{
				MarkdownDescription: "The IPv6 CIDR range for this site range. **Mutually exclusive with `ipv4_range`**.",
				Optional:            true,
			},
			"weight": schema.Int64Attribute{
				MarkdownDescription: "The weight for this range. Currently unused but may be in future updates.",
				Computed:            true,
				Optional:            true,
				Default:             int64default.StaticInt64(1),
			},
			"metric": schema.Int64Attribute{
				MarkdownDescription: "The metric for this range. Currently unused but may be in future updates.",
				Computed:            true,
				Optional:            true,
				Default:             int64default.StaticInt64(255),
			},
			"next_hop": schema.StringAttribute{
				MarkdownDescription: "Where the Controller sends traffic for this range: an IP address, or the name of a network interface. Set to `\"\"` for no next hop.",
				Optional:            true,
				Computed:            true,
				Validators:          []validator.String{nextHopValidator{}},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"allow_nat64": schema.BoolAttribute{
				MarkdownDescription: "Whether this range can be reached through NAT64. New ranges allow it.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"include_only_sites": schema.SetAttribute{
				MarkdownDescription: "For site-to-site routing, the IDs of the sites whose Controllers use this route. Set to `[]` for every site.",
				ElementType:         types.StringType,
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
				},
			},
			"apply_strategy": schema.StringAttribute{
				MarkdownDescription: "Rollout strategy: `always`, `never` (staged but inactive), `percentage_user_match`, or `percentage_device_match`. New ranges use `always`.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.OneOf(strategyAlways, strategyNever, strategyPercentageUserMatch, strategyPercentageDeviceMatch),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"apply_strategy_percentage": schema.Int64Attribute{
				MarkdownDescription: "The share of users or devices to match, from 0 through 255 in ~0.4% increments. Required when `apply_strategy` is `percentage_user_match` or `percentage_device_match`.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.Int64{
					int64validator.Between(0, 255),
				},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"match_only_device_os": schema.StringAttribute{
				MarkdownDescription: "Apply only to devices with this OS: `windows`, `macos`, `linux`, `ios`, `android`, `chromeos`, `bowtie_controller`, or `unknown`. Set to `\"\"` for any OS.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.OneOf("", "windows", "macos", "linux", "ios", "android", "chromeos", "bowtie_controller", "unknown"),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"match_only_device_type": schema.StringAttribute{
				MarkdownDescription: "Apply only to devices of this type: `laptop`, `desktop`, `mobile`, `server`, or `other`. Set to `\"\"` for any type.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.OneOf("", "laptop", "desktop", "mobile", "server", "other"),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"match_only_ownership": schema.StringAttribute{
				MarkdownDescription: "Apply only to devices owned by this organization ID. Set to `\"\"` for any owner.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"match_only_device_groups": schema.SetAttribute{
				MarkdownDescription: "Apply only to devices in these device group IDs. Set to `[]` for no limit.",
				ElementType:         types.StringType,
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
				},
			},
			"match_only_user_groups": schema.SetAttribute{
				MarkdownDescription: "Apply only to devices whose user is in these user group IDs. Set to `[]` for no limit.",
				ElementType:         types.StringType,
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func isPercentageStrategy(strategy string) bool {
	return strategy == strategyPercentageUserMatch || strategy == strategyPercentageDeviceMatch
}

func (sr *siteRangeResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var strategy types.String
	var percentage types.Int64
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("apply_strategy"), &strategy)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("apply_strategy_percentage"), &percentage)...)
	if resp.Diagnostics.HasError() || strategy.IsUnknown() || percentage.IsUnknown() {
		return
	}

	switch {
	case isPercentageStrategy(strategy.ValueString()) && percentage.IsNull():
		resp.Diagnostics.AddAttributeError(
			path.Root("apply_strategy_percentage"),
			"Missing percentage",
			"apply_strategy_percentage is required when apply_strategy is a percentage strategy.",
		)
	case !isPercentageStrategy(strategy.ValueString()) && !percentage.IsNull():
		resp.Diagnostics.AddAttributeError(
			path.Root("apply_strategy_percentage"),
			"Unexpected percentage",
			"apply_strategy_percentage is only valid when apply_strategy is a percentage strategy.",
		)
	}
}

// ModifyPlan drops a percentage left over from an earlier strategy.
func (sr *siteRangeResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}

	var strategy types.String
	var percentage types.Int64
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("apply_strategy"), &strategy)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("apply_strategy_percentage"), &percentage)...)
	if resp.Diagnostics.HasError() || strategy.IsNull() || strategy.IsUnknown() || !percentage.IsNull() {
		return
	}
	if !isPercentageStrategy(strategy.ValueString()) {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("apply_strategy_percentage"), types.Int64Null())...)
	}
}

// nextHopValidator mirrors how the Controller tells an address from an
// interface name.
type nextHopValidator struct{}

func (v nextHopValidator) Description(ctx context.Context) string {
	return "value must be an IP address or an interface name"
}

func (v nextHopValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v nextHopValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	value := req.ConfigValue.ValueString()
	if !strings.ContainsAny(value, ".:") {
		return
	}
	if addr, err := netip.ParseAddr(value); err != nil || addr.Zone() != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid next hop", fmt.Sprintf("%q is not a valid IP address. Interface names cannot contain a dot or a colon.", value))
	}
}

func (sr *siteRangeResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(
			path.MatchRoot("ipv4_range"),
			path.MatchRoot("ipv6_range"),
		),
	}
}

func (sr *siteRangeResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unknown provider data, not of expected type",
			"Casting the ProviderData to *client.Client failed. Please contact provider maintainers to report this bug",
		)
	}

	sr.client = client
}

// writeFields builds the part of an upsert that is always configured.
func (m siteRangeResourceModel) writeFields() map[string]any {
	cidr := m.IPV4Range
	if cidr.IsNull() {
		cidr = m.IPV6Range
	}
	return map[string]any{
		"id":          m.ID.ValueString(),
		"name":        m.Name.ValueString(),
		"description": m.Description.ValueString(),
		"range":       cidr.ValueString(),
		"is_v4":       !m.IPV4Range.IsNull(),
		"is_v6":       !m.IPV6Range.IsNull(),
		"weight":      m.Weight.ValueInt64(),
		"metric":      m.Metric.ValueInt64(),
	}
}

// addOptionalFields adds every attribute with a known value to an upsert. The
// empty string is how the configuration spells "none", which the API spells
// null.
func (m siteRangeResourceModel) addOptionalFields(ctx context.Context, fields map[string]any, diags *diag.Diagnostics) {
	for name, value := range map[string]types.String{
		"next_hop":               m.NextHop,
		"match_only_device_os":   m.MatchOnlyDeviceOS,
		"match_only_device_type": m.MatchOnlyDeviceType,
		"match_only_ownership":   m.MatchOnlyOwnership,
	} {
		if value.IsNull() || value.IsUnknown() {
			continue
		}
		if value.ValueString() == "" {
			fields[name] = nil
			continue
		}
		fields[name] = value.ValueString()
	}

	for name, value := range map[string]types.Set{
		"include_only_sites":       m.IncludeOnlySites,
		"match_only_device_groups": m.MatchOnlyDeviceGroups,
		"match_only_user_groups":   m.MatchOnlyUserGroups,
	} {
		if values := setToStrings(ctx, value, diags); values != nil {
			fields[name] = values
		}
	}

	if isSetBool(m.AllowNAT64) {
		fields["allow_nat64"] = m.AllowNAT64.ValueBool()
	}
	if isSet(m.ApplyStrategy) {
		strategy, d := applyStrategyToClient(m.ApplyStrategy.ValueString(), m.ApplyStrategyPercentage)
		diags.Append(d...)
		fields["apply_strategy"] = strategy
	}
}

// hasDeviceScope reports whether the range is limited to some devices.
func (m siteRangeResourceModel) hasDeviceScope() bool {
	return (isSet(m.ApplyStrategy) && m.ApplyStrategy.ValueString() != strategyAlways) ||
		m.MatchOnlyDeviceOS.ValueString() != "" ||
		m.MatchOnlyDeviceType.ValueString() != "" ||
		m.MatchOnlyOwnership.ValueString() != "" ||
		len(m.MatchOnlyDeviceGroups.Elements()) > 0 ||
		len(m.MatchOnlyUserGroups.Elements()) > 0
}

// unsupportedScope names the limits in the model that a Controller, judging by
// the range it reported, does not know about. It would accept them without an
// error and apply the range to everyone.
func (m siteRangeResourceModel) unsupportedScope(reported *client.SiteRange) []string {
	var unsupported []string
	if m.hasDeviceScope() && reported.ApplyStrategy == nil {
		unsupported = append(unsupported, "apply_strategy and match_only attributes")
	}
	if len(m.IncludeOnlySites.Elements()) > 0 && reported.IncludeOnlySites == nil {
		unsupported = append(unsupported, "include_only_sites")
	}
	return unsupported
}

// optionalFromRange reads the attributes that keep the Controller's value while
// they are not configured. Null means the Controller did not report the field.
func optionalFromRange(ctx context.Context, info *client.SiteRange, diags *diag.Diagnostics) siteRangeResourceModel {
	model := siteRangeResourceModel{
		NextHop:               types.StringValue(stringOrEmpty(info.NextHop)),
		AllowNAT64:            boolFromPtr(info.AllowNAT64),
		IncludeOnlySites:      setFromStrings(ctx, info.IncludeOnlySites, diags),
		MatchOnlyDeviceOS:     types.StringValue(stringOrEmpty(info.MatchOnlyDeviceOS)),
		MatchOnlyDeviceType:   types.StringValue(stringOrEmpty(info.MatchOnlyDeviceType)),
		MatchOnlyOwnership:    types.StringValue(stringOrEmpty(info.MatchOnlyOwnership)),
		MatchOnlyDeviceGroups: setFromStrings(ctx, info.MatchOnlyDeviceGroups, diags),
		MatchOnlyUserGroups:   setFromStrings(ctx, info.MatchOnlyUserGroups, diags),
	}
	if info.ApplyStrategy != nil {
		strategy, percentage := applyStrategyToModel(*info.ApplyStrategy)
		model.ApplyStrategy = types.StringValue(strategy)
		model.ApplyStrategyPercentage = percentage
	}
	return model
}

// setOptional copies the attributes optionalFromRange read.
func (m *siteRangeResourceModel) setOptional(from siteRangeResourceModel) {
	m.NextHop = from.NextHop
	m.AllowNAT64 = from.AllowNAT64
	m.IncludeOnlySites = from.IncludeOnlySites
	m.ApplyStrategy = from.ApplyStrategy
	m.ApplyStrategyPercentage = from.ApplyStrategyPercentage
	m.MatchOnlyDeviceOS = from.MatchOnlyDeviceOS
	m.MatchOnlyDeviceType = from.MatchOnlyDeviceType
	m.MatchOnlyOwnership = from.MatchOnlyOwnership
	m.MatchOnlyDeviceGroups = from.MatchOnlyDeviceGroups
	m.MatchOnlyUserGroups = from.MatchOnlyUserGroups
}

func stringOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// sameNetwork compares addresses or prefixes by meaning, because the Controller
// returns them in canonical form.
func sameNetwork(a, b string) bool {
	if a == b {
		return true
	}
	if x, err := netip.ParsePrefix(a); err == nil {
		y, err := netip.ParsePrefix(b)
		return err == nil && x == y
	}
	x, errX := netip.ParseAddr(a)
	y, errY := netip.ParseAddr(b)
	return errX == nil && errY == nil && x == y
}

// keepSpelling returns the prior spelling of a network when it still means the
// same thing.
func keepSpelling(prior types.String, current string) types.String {
	if !prior.IsNull() && !prior.IsUnknown() && sameNetwork(prior.ValueString(), current) {
		return prior
	}
	return types.StringValue(current)
}

func (sr *siteRangeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan siteRangeResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if plan.ID.ValueString() == "" {
		plan.ID = types.StringValue(uuid.NewString())
	}

	fields := plan.writeFields()
	plan.addOptionalFields(ctx, fields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	saved, err := sr.client.UpsertSiteRange(plan.SiteID.ValueString(), fields)
	if err != nil {
		resp.Diagnostics.AddError(
			"Failed to create the site range",
			"Unexpected error calling the bowtie api: "+err.Error(),
		)
		return
	}

	if unsupported := plan.unsupportedScope(saved); len(unsupported) > 0 {
		detail := fmt.Sprintf("The Controller ignored %s, so the range would have applied more widely than configured. It was deleted again. Upgrade the Controller to use these settings.", strings.Join(unsupported, " and "))
		if err := sr.client.DeleteSiteRange(plan.SiteID.ValueString(), plan.ID.ValueString()); err != nil {
			detail = fmt.Sprintf("The Controller ignored %s, so range %s applies more widely than configured, and deleting it again failed: %s", strings.Join(unsupported, " and "), plan.ID.ValueString(), err.Error())
		}
		resp.Diagnostics.AddError("Range limits not supported", detail)
		return
	}

	reported := optionalFromRange(ctx, saved, &resp.Diagnostics)
	fillUnknown(&plan.NextHop, reported.NextHop)
	fillUnknown(&plan.AllowNAT64, reported.AllowNAT64)
	fillUnknown(&plan.IncludeOnlySites, reported.IncludeOnlySites)
	fillUnknown(&plan.ApplyStrategy, reported.ApplyStrategy)
	fillUnknown(&plan.ApplyStrategyPercentage, reported.ApplyStrategyPercentage)
	fillUnknown(&plan.MatchOnlyDeviceOS, reported.MatchOnlyDeviceOS)
	fillUnknown(&plan.MatchOnlyDeviceType, reported.MatchOnlyDeviceType)
	fillUnknown(&plan.MatchOnlyOwnership, reported.MatchOnlyOwnership)
	fillUnknown(&plan.MatchOnlyDeviceGroups, reported.MatchOnlyDeviceGroups)
	fillUnknown(&plan.MatchOnlyUserGroups, reported.MatchOnlyUserGroups)
	plan.LastUpdated = types.StringValue(time.Now().Format(time.RFC850))

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (sr *siteRangeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state siteRangeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	info, err := sr.client.GetSiteRange(state.SiteID.ValueString(), state.ID.ValueString())
	if err != nil {
		if isNotFoundError(err) {
			resp.Diagnostics.AddAttributeWarning(
				path.Root("id"),
				"resource not found, removing from state",
				state.ID.ValueString(),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Failed retrieving site range from bowtie",
			"Unexpected error retrieving site range info from bowtie server: "+err.Error(),
		)
		return
	}

	state.Name = types.StringValue(info.Name)
	if info.Description != "" || !state.Description.IsNull() {
		state.Description = types.StringValue(info.Description)
	}
	state.Weight = types.Int64Value(info.Weight)
	state.Metric = types.Int64Value(info.Metric)

	if info.IsV6 {
		state.IPV6Range = keepSpelling(state.IPV6Range, info.Range)
		state.IPV4Range = types.StringNull()
	} else {
		state.IPV4Range = keepSpelling(state.IPV4Range, info.Range)
		state.IPV6Range = types.StringNull()
	}

	optional := optionalFromRange(ctx, info, &resp.Diagnostics)
	optional.NextHop = keepSpelling(state.NextHop, optional.NextHop.ValueString())
	state.setOptional(optional)

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (sr *siteRangeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, config siteRangeResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	info, err := sr.client.GetSiteRange(plan.SiteID.ValueString(), plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Failed updating site range info",
			"Unexpected error reading the site range before updating it: "+err.Error(),
		)
		return
	}

	var unmanaged unmanagedFields
	current := optionalFromRange(ctx, info, &resp.Diagnostics)
	current.NextHop = keepSpelling(plan.NextHop, current.NextHop.ValueString())
	plan.NextHop = keepUnmanaged(&unmanaged, "next_hop", config.NextHop, plan.NextHop, current.NextHop)
	plan.AllowNAT64 = keepUnmanaged(&unmanaged, "allow_nat64", config.AllowNAT64, plan.AllowNAT64, current.AllowNAT64)
	plan.IncludeOnlySites = keepUnmanaged(&unmanaged, "include_only_sites", config.IncludeOnlySites, plan.IncludeOnlySites, current.IncludeOnlySites)
	if config.ApplyStrategy.IsNull() {
		plan.ApplyStrategyPercentage = keepUnmanaged(&unmanaged, "apply_strategy_percentage", config.ApplyStrategyPercentage, plan.ApplyStrategyPercentage, current.ApplyStrategyPercentage)
	}
	plan.ApplyStrategy = keepUnmanaged(&unmanaged, "apply_strategy", config.ApplyStrategy, plan.ApplyStrategy, current.ApplyStrategy)
	plan.MatchOnlyDeviceOS = keepUnmanaged(&unmanaged, "match_only_device_os", config.MatchOnlyDeviceOS, plan.MatchOnlyDeviceOS, current.MatchOnlyDeviceOS)
	plan.MatchOnlyDeviceType = keepUnmanaged(&unmanaged, "match_only_device_type", config.MatchOnlyDeviceType, plan.MatchOnlyDeviceType, current.MatchOnlyDeviceType)
	plan.MatchOnlyOwnership = keepUnmanaged(&unmanaged, "match_only_ownership", config.MatchOnlyOwnership, plan.MatchOnlyOwnership, current.MatchOnlyOwnership)
	plan.MatchOnlyDeviceGroups = keepUnmanaged(&unmanaged, "match_only_device_groups", config.MatchOnlyDeviceGroups, plan.MatchOnlyDeviceGroups, current.MatchOnlyDeviceGroups)
	plan.MatchOnlyUserGroups = keepUnmanaged(&unmanaged, "match_only_user_groups", config.MatchOnlyUserGroups, plan.MatchOnlyUserGroups, current.MatchOnlyUserGroups)
	unmanaged.report("Site range "+plan.ID.ValueString(), &resp.Diagnostics)

	fields := plan.writeFields()
	plan.addOptionalFields(ctx, fields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if unsupported := plan.unsupportedScope(info); len(unsupported) > 0 {
		resp.Diagnostics.AddError(
			"Range limits not supported",
			fmt.Sprintf("This Controller does not support %s on site ranges. Nothing was changed. Upgrade the Controller to use these settings.", strings.Join(unsupported, " and ")),
		)
		return
	}

	// A range such as "all-v4-and-v6" reports only its IPv4 half as a CIDR.
	// Writing that CIDR back would shrink the range.
	if strings.HasPrefix(info.RangeType, "all-") && sameNetwork(fields["range"].(string), info.Range) {
		fields["range"] = info.RangeType
	}

	if _, err := sr.client.UpsertSiteRange(plan.SiteID.ValueString(), fields); err != nil {
		resp.Diagnostics.AddError(
			"Failed updating site range info",
			"Unexpected error updating site range. error: "+err.Error(),
		)
		return
	}

	plan.LastUpdated = types.StringValue(time.Now().Format(time.RFC850))

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (sr *siteRangeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state siteRangeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := sr.client.DeleteSiteRange(state.SiteID.ValueString(), state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Failed deleting site range",
			"Unexpected error communicating with bowtie during delete site range error: "+err.Error(),
		)
	}
}

func (sr *siteRangeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	idParts := strings.Split(req.ID, ":")

	if len(idParts) != 2 || idParts[0] == "" || idParts[1] == "" {
		resp.Diagnostics.AddError(
			"Unexpected Import Identifier",
			fmt.Sprintf("Expected import identifier with format: site_id:id. Got: %q", req.ID),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("site_id"), idParts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), idParts[1])...)
}
