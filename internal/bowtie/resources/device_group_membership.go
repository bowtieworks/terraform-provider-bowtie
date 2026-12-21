package resources

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/bowtieworks/terraform-provider-bowtie/internal/bowtie/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.Resource = &deviceGroupMembershipResource{}
var _ resource.ResourceWithImportState = &deviceGroupMembershipResource{}

type deviceGroupMembershipResource struct {
	client *client.Client
}

type deviceGroupMembershipResourceModel struct {
	ID      types.String `tfsdk:"id"`
	GroupID types.String `tfsdk:"group_id"`
	Devices types.Set    `tfsdk:"devices"`
}

func NewDeviceGroupMembershipResource() resource.Resource {
	return &deviceGroupMembershipResource{}
}

func (r *deviceGroupMembershipResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_device_group_membership"
}

func (r *deviceGroupMembershipResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages which devices are in a device group. It owns the whole membership: devices added to the group elsewhere are removed on the next apply. Use one of these per device group.\n\nIf the group already has other devices, creating this resource fails instead of removing them. Import the membership first, then edit `devices`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The device group ID.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"group_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The ID of the device group.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"devices": schema.SetAttribute{
				ElementType:         types.StringType,
				Required:            true,
				MarkdownDescription: "The IDs of every device in the group.",
			},
		},
	}
}

func (r *deviceGroupMembershipResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Incorrect provider data", "The provider data did not resolve as *client.Client")
		return
	}
	r.client = c
}

// members returns the devices in the group that still exist. The Controller
// leaves deleted devices listed as members and then refuses to remove them, so
// they would otherwise show up as a change that can never be applied.
func (r *deviceGroupMembershipResource) members(groupID string) ([]string, error) {
	listed, err := r.client.ListDevicesInGroup(groupID)
	if err != nil {
		return nil, err
	}
	devices, err := r.client.ListDevices()
	if err != nil {
		return nil, err
	}
	members := []string{}
	for _, id := range listed {
		if _, exists := devices[id]; exists {
			members = append(members, id)
		}
	}
	sort.Strings(members)
	return members, nil
}

// missingFrom returns the values that are not in other.
func missingFrom(other, values []string) []string {
	present := make(map[string]bool, len(other))
	for _, value := range other {
		present[value] = true
	}
	missing := []string{}
	for _, value := range values {
		if !present[value] {
			missing = append(missing, value)
		}
	}
	return missing
}

func (r *deviceGroupMembershipResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan deviceGroupMembershipResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	groupID := plan.GroupID.ValueString()
	wanted := setToStrings(ctx, plan.Devices, &resp.Diagnostics)

	current, err := r.members(groupID)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read device group", "Unexpected error reading device group "+groupID+": "+err.Error())
		return
	}
	if others := missingFrom(wanted, current); len(others) > 0 {
		resp.Diagnostics.AddError(
			"Device group already has other devices",
			fmt.Sprintf("Device group %s has %d devices that are not in this configuration: %s. Creating this resource would remove them. Run `terraform import <address> %s` first, then change the list.", groupID, len(others), strings.Join(others, ", "), groupID),
		)
		return
	}

	if err := r.client.AddDevicesToGroup(groupID, missingFrom(current, wanted)); err != nil {
		resp.Diagnostics.AddError("Failed to add devices to group", "Unexpected error adding devices to group "+groupID+": "+err.Error())
		return
	}

	plan.ID = plan.GroupID
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *deviceGroupMembershipResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state deviceGroupMembershipResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	members, err := r.members(state.GroupID.ValueString())
	if err != nil {
		if isNotFoundError(err) {
			resp.Diagnostics.AddAttributeWarning(
				path.Root("group_id"),
				"Device group not found, removing its membership from state",
				state.GroupID.ValueString(),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read device group", "Unexpected error reading device group "+state.GroupID.ValueString()+": "+err.Error())
		return
	}

	state.ID = state.GroupID
	state.Devices = setFromStrings(ctx, members, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *deviceGroupMembershipResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan deviceGroupMembershipResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.setMembers(plan.GroupID.ValueString(), setToStrings(ctx, plan.Devices, &resp.Diagnostics), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *deviceGroupMembershipResource) setMembers(groupID string, wanted []string, diags *diag.Diagnostics) {
	current, err := r.members(groupID)
	if err != nil {
		diags.AddError("Failed to read device group", "Unexpected error reading device group "+groupID+": "+err.Error())
		return
	}
	if err := r.client.AddDevicesToGroup(groupID, missingFrom(current, wanted)); err != nil {
		diags.AddError("Failed to add devices to group", "Unexpected error adding devices to group "+groupID+": "+err.Error())
		return
	}
	if err := r.client.RemoveDevicesFromGroup(groupID, missingFrom(wanted, current)); err != nil {
		diags.AddError("Failed to remove devices from group", "Unexpected error removing devices from group "+groupID+": "+err.Error())
	}
}

func (r *deviceGroupMembershipResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state deviceGroupMembershipResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	groupID := state.GroupID.ValueString()
	current, err := r.members(groupID)
	if err == nil {
		err = r.client.RemoveDevicesFromGroup(groupID, current)
	}
	if err != nil && !isNotFoundError(err) {
		resp.Diagnostics.AddError("Failed to remove devices from group", "Unexpected error removing devices from group "+groupID+": "+err.Error())
	}
}

func (r *deviceGroupMembershipResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("group_id"), req, resp)
}
