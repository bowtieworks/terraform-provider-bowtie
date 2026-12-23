package resources

import (
	"context"
	"net/http"

	"github.com/bowtieworks/terraform-provider-bowtie/internal/bowtie/client"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &UserResource{}
var _ resource.ResourceWithImportState = &TemplateResource{}

type UserResource struct {
	client *client.Client
}

type UserResourceModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Email             types.String `tfsdk:"email"`
	AuthzDevices      types.Bool   `tfsdk:"authz_devices"`
	AuthzPolicies     types.Bool   `tfsdk:"authz_policies"`
	AuthzControlPlane types.Bool   `tfsdk:"authz_control_plane"`
	AuthzUsers        types.Bool   `tfsdk:"authz_users"`
	Enabled           types.Bool   `tfsdk:"enabled"`
	Role              types.String `tfsdk:"role"`
	DeviceLimit       types.Int64  `tfsdk:"device_limit"`
}

// organizationDeviceLimit is how the configuration spells "no limit of its
// own", which the API spells null.
const organizationDeviceLimit = -1

func deviceLimitToModel(limit *int64) types.Int64 {
	if limit == nil {
		return types.Int64Value(organizationDeviceLimit)
	}
	return types.Int64Value(*limit)
}

func deviceLimitToClient(limit types.Int64) *int64 {
	if !isSetInt(limit) || limit.ValueInt64() == organizationDeviceLimit {
		return nil
	}
	value := limit.ValueInt64()
	return &value
}

func NewUserResource() resource.Resource {
	return &UserResource{}
}

func (u *UserResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (u *UserResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage users, including individual user permissions and status.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Internal resource ID.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The user's name.",
			},
			"email": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The user's email.",
			},
			"authz_devices": schema.BoolAttribute{
				Computed: true,
				Optional: true,
				Default:  booldefault.StaticBool(false),
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
				MarkdownDescription: "Grants the user access to the Devices UI and API.",
			},
			"authz_policies": schema.BoolAttribute{
				Computed: true,
				Optional: true,
				Default:  booldefault.StaticBool(false),
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
				MarkdownDescription: "Grants the user access to the Policies UI and API.",
			},
			"authz_users": schema.BoolAttribute{
				Computed: true,
				Optional: true,
				Default:  booldefault.StaticBool(false),
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
				MarkdownDescription: "Grants the user access to the Users UI and API.",
			},
			"authz_control_plane": schema.BoolAttribute{
				Computed: true,
				Optional: true,
				Default:  booldefault.StaticBool(false),
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
				MarkdownDescription: "Grants the user access to the Control Plane UI and API.",
			},
			"role": schema.StringAttribute{
				Computed:            true,
				Optional:            true,
				Default:             stringdefault.StaticString("User"),
				MarkdownDescription: "What role the user is assigned. Value must be one of `Owner`, `User`, `FullAdministrator`, or `LimitedAdministrator`.",
				Validators: []validator.String{
					stringvalidator.OneOf("Owner", "User", "LimitedAdministrator", "FullAdministrator"),
				},
			},
			"enabled": schema.BoolAttribute{
				Computed:            true,
				Optional:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Configures if the user is `Active` or `Disabled`.",
			},
			"device_limit": schema.Int64Attribute{
				Computed:            true,
				Optional:            true,
				MarkdownDescription: "How many devices the user may have. Set to `-1` to use the organization default. When omitted, the limit set on the Controller is kept.",
				Validators: []validator.Int64{
					int64validator.AtLeast(organizationDeviceLimit),
				},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (u *UserResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Incorrect provider data",
			"The provider data was not appropiate and failed to resolve as *client.Client",
		)
	}

	u.client = client
}

func (u *UserResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan UserResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if plan.ID.ValueString() == "" {
		plan.ID = types.StringValue(uuid.NewString())
	}

	_, err := u.client.UpsertUser(
		plan.ID.ValueString(),
		plan.Name.ValueString(),
		plan.Email.ValueString(),
		plan.Role.ValueString(),
		plan.AuthzPolicies.ValueBool(),
		plan.AuthzUsers.ValueBool(),
		plan.AuthzControlPlane.ValueBool(),
		plan.AuthzDevices.ValueBool(),
		plan.Enabled.ValueBool(),
		deviceLimitToClient(plan.DeviceLimit),
	)

	if err != nil {
		resp.Diagnostics.AddError(
			"Failed creating user",
			"Unexpected error creating the user: "+err.Error(),
		)
		return
	}
	fillUnknown(&plan.DeviceLimit, types.Int64Value(organizationDeviceLimit))

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (u *UserResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state UserResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	user, err := u.client.GetUser(state.ID.ValueString())
	if err != nil {
		if isNotFoundError(err) {
			resp.Diagnostics.AddAttributeWarning(
				path.Root("id"),
				"User not found, removing from state",
				state.ID.ValueString(),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Failed reading the user: "+state.ID.ValueString(),
			"Unexpected error reading the user: "+err.Error(),
		)
		return
	}

	state.Name = types.StringValue(user.Name)
	state.Email = types.StringValue(user.Email)
	state.Role = types.StringValue(user.Role)

	state.Enabled = types.BoolValue(user.Status == "Active")

	state.AuthzControlPlane = types.BoolValue(user.AuthzControlPlane != nil && *user.AuthzControlPlane)
	state.AuthzDevices = types.BoolValue(user.AuthzDevices != nil && *user.AuthzDevices)
	state.AuthzPolicies = types.BoolValue(user.AuthzPolicies != nil && *user.AuthzPolicies)
	state.AuthzUsers = types.BoolValue(user.AuthzUsers != nil && *user.AuthzUsers)

	state.DeviceLimit = deviceLimitToModel(user.DeviceLimit)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (u *UserResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan UserResourceModel
	var configLimit types.Int64
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("device_limit"), &configLimit)...)
	if resp.Diagnostics.HasError() {
		return
	}

	current, err := u.client.GetUser(plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Failed to update the user: "+plan.ID.ValueString(),
			"Unexpected error reading the user before updating it: "+err.Error(),
		)
		return
	}

	var unmanaged unmanagedFields
	plan.DeviceLimit = keepUnmanaged(&unmanaged, "device_limit", configLimit, plan.DeviceLimit, deviceLimitToModel(current.DeviceLimit))
	unmanaged.report("User "+plan.ID.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	_, err = u.client.UpsertUser(
		plan.ID.ValueString(),
		plan.Name.ValueString(),
		plan.Email.ValueString(),
		plan.Role.ValueString(),
		plan.AuthzPolicies.ValueBool(),
		plan.AuthzUsers.ValueBool(),
		plan.AuthzControlPlane.ValueBool(),
		plan.AuthzDevices.ValueBool(),
		plan.Enabled.ValueBool(),
		deviceLimitToClient(plan.DeviceLimit),
	)
	if err != nil {
		resp.Diagnostics.AddError(
			"Failed to update the user: "+plan.ID.ValueString(),
			"Unexpected error updating the user: "+err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (u *UserResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var plan UserResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := u.deleteUser(ctx, plan.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Failed to delete user: "+plan.ID.ValueString(),
			"Unexpected error deleting user: "+err.Error(),
		)
	}
}

// deleteUser removes a user. The Controller refuses to delete one that is still
// active, so disable it first when that is what stands in the way. Deleting an
// Owner is refused for another reason, and must not lock that Owner out.
func (u *UserResource) deleteUser(ctx context.Context, id string) error {
	refused := u.client.DeleteUser(ctx, id)
	if !client.HasStatus(refused, http.StatusConflict) {
		return refused
	}

	user, err := u.client.GetUser(id)
	if err != nil {
		if isNotFoundError(err) {
			return nil
		}
		return err
	}
	if user.Status != "Active" || user.Role == "Owner" {
		return refused
	}

	if err := u.client.DisableUser(ctx, id); err != nil {
		return err
	}
	return u.client.DeleteUser(ctx, id)
}

func (u *UserResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
