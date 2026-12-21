package resources

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/bowtieworks/terraform-provider-bowtie/internal/bowtie/client"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &dnsBlockListResource{}
var _ resource.ResourceWithImportState = &dnsBlockListResource{}
var _ resource.ResourceWithValidateConfig = &dnsBlockListResource{}

type dnsBlockListResource struct {
	client *client.Client
}

type dnsBlockListResourceModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	LastUpdated     types.String `tfsdk:"last_updated"`
	Upstream        types.String `tfsdk:"upstream"`
	OverrideToAllow types.List   `tfsdk:"override_to_allow"`
	IsAllowlist     types.Bool   `tfsdk:"is_allowlist"`
}

func NewDNSBlockListResource() resource.Resource {
	return &dnsBlockListResource{}
}

func (bl *dnsBlockListResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dns_block_list"
}

type urlValidator struct{}

func (v urlValidator) Description(ctx context.Context) string {
	return "Ensures that the given string forms a proper URL"
}

func (v urlValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v urlValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	_, err := url.Parse(req.ConfigValue.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Malformed URL",
			"Value is not a valid URL: "+req.ConfigValue.String()+": "+err.Error(),
		)
	}
}

func (bl *dnsBlockListResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: `
Manage lists of DNS names that Controllers will reference to perform DNS-level blocking.

Names may be given as upstream URLs which will be retrieved periodically.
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
				MarkdownDescription: "The last time this object was change by Terraform. This field is _not part of the Bowtie API_ but rather extra provider metadata.",
				Computed:            true,
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The human readable name of the block list.",
			},
			"upstream": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "An upstream URL that returns a DNS block list. The Controller needs one to create or change a list.",
				Validators: []validator.String{
					&urlValidator{},
				},
			},
			"override_to_allow": schema.ListAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Optional list of DNS names to exclude from any retrieved DNS block lists. An allow list cannot have any.",
			},
			"is_allowlist": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether the names in this list are allowed instead of blocked. New lists block. Changing this recreates the list.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
					boolplanmodifier.RequiresReplaceIfConfigured(),
				},
			},
		},
	}
}

func (bl *dnsBlockListResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config dnsBlockListResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if config.IsAllowlist.ValueBool() && len(config.OverrideToAllow.Elements()) > 0 {
		resp.Diagnostics.AddAttributeError(
			path.Root("override_to_allow"),
			"Allow lists have no exceptions",
			"override_to_allow must be empty when is_allowlist is true. The Controller discards it.",
		)
	}
}

func (bl *dnsBlockListResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Incorrect provider data",
			"The provider data was not appropriate and failed to resolve as *client.Client",
		)
	}

	bl.client = client
	// When creating block lists, they are fetched to confirm validity,
	// and so we increase the timeout to ensure that the server has time
	// to perform any requisite GETs for our blocklist URL.
	bl.client.HTTPClient.Timeout = 30 * time.Second
}

// requireUpstream explains what the Controller answers with a bare HTTP 500.
func requireUpstream(upstream types.String, diags *diag.Diagnostics) {
	if upstream.ValueString() == "" {
		diags.AddAttributeError(
			path.Root("upstream"),
			"Missing upstream",
			"A DNS block list needs an upstream URL. Lists with contents pasted into the Control Plane cannot be created or changed with Terraform.",
		)
	}
}

func (bl *dnsBlockListResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dnsBlockListResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	overrides := listToStrings(ctx, plan.OverrideToAllow, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	requireUpstream(plan.Upstream, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if plan.ID.ValueString() == "" {
		plan.ID = types.StringValue(uuid.NewString())
	}

	err := bl.client.UpsertDNSBlockList(
		plan.ID.ValueString(),
		plan.Name.ValueString(),
		plan.Upstream.ValueString(),
		strings.Join(overrides, "\n"),
		plan.IsAllowlist.ValueBool(),
	)

	if err != nil {
		resp.Diagnostics.AddError(
			"Failed to create DNS block list",
			"Unexpected error calling the Bowtie API: "+err.Error(),
		)
		return
	}
	fillUnknown(&plan.IsAllowlist, types.BoolValue(false))

	plan.LastUpdated = types.StringValue(time.Now().Format(time.RFC850))

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (bl *dnsBlockListResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state dnsBlockListResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Pull in the list of blocklists from the API; failures here
	// indicate API-level errors like 400s or 500s
	blocklists, err := bl.client.GetDNSBlockLists()
	if err != nil {
		resp.Diagnostics.AddError(
			"Failed retrieving DNS block list",
			"Unexpected error retrieving DNS block list from Bowtie API: "+err.Error(),
		)
		return
	}

	blocklist, present := blocklists[state.ID.ValueString()]
	if !present {
		resp.Diagnostics.AddAttributeWarning(
			path.Root("id"),
			"resource not found, removing from state",
			state.ID.ValueString(),
		)
		resp.State.RemoveResource(ctx)
		return
	}

	state.Name = types.StringValue(blocklist.Name)
	if blocklist.Upstream != "" || !state.Upstream.IsNull() {
		state.Upstream = types.StringValue(blocklist.Upstream)
	}
	state.IsAllowlist = types.BoolValue(blocklist.IsAllowlist)

	names := []string{}
	if blocklist.OverrideToAllow != "" {
		names = strings.Split(blocklist.OverrideToAllow, "\n")
	}
	if len(names) > 0 || !state.OverrideToAllow.IsNull() {
		overrides, diags := types.ListValueFrom(ctx, types.StringType, names)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		state.OverrideToAllow = overrides
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (bl *dnsBlockListResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan dnsBlockListResourceModel
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	overrides := listToStrings(ctx, plan.OverrideToAllow, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	requireUpstream(plan.Upstream, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Only a plan made without a refresh leaves this unknown.
	if plan.IsAllowlist.IsUnknown() {
		blocklists, err := bl.client.GetDNSBlockLists()
		if err != nil {
			resp.Diagnostics.AddError(
				"Failed updating the DNS block list",
				"Unexpected error reading the DNS block list before updating it: "+err.Error(),
			)
			return
		}
		plan.IsAllowlist = types.BoolValue(blocklists[plan.ID.ValueString()].IsAllowlist)
	}

	err := bl.client.UpsertDNSBlockList(
		plan.ID.ValueString(),
		plan.Name.ValueString(),
		plan.Upstream.ValueString(),
		strings.Join(overrides, "\n"),
		plan.IsAllowlist.ValueBool(),
	)
	if err != nil {
		resp.Diagnostics.AddError(
			"Failed updating the DNS block list",
			"Unexpected error communicating with the Bowtie API: "+err.Error(),
		)
		return
	}

	plan.LastUpdated = types.StringValue(time.Now().Format(time.RFC850))

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (bl *dnsBlockListResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state dnsBlockListResourceModel
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := bl.client.DeleteDNSBlockList(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Failed deleting DNS block list",
			"Unexpected failure deleting DNS block list "+state.ID.ValueString()+": error: "+err.Error(),
		)
	}
}

func (bl *dnsBlockListResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
