package resources

import (
	"context"
	"fmt"
	"regexp"

	"github.com/bowtieworks/terraform-provider-bowtie/internal/bowtie/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	deviceAccepted = "accepted"
	deviceRejected = "rejected"
)

var keyFingerprint = regexp.MustCompile(`^[0-9a-f]{64}$`)

var _ resource.Resource = &deviceApprovalResource{}
var _ resource.ResourceWithImportState = &deviceApprovalResource{}

type deviceApprovalResource struct {
	client *client.Client
}

type deviceApprovalResourceModel struct {
	ID                   types.String `tfsdk:"id"`
	DeviceID             types.String `tfsdk:"device_id"`
	State                types.String `tfsdk:"state"`
	PublicKeyFingerprint types.String `tfsdk:"public_key_fingerprint"`
}

func NewDeviceApprovalResource() resource.Resource {
	return &deviceApprovalResource{}
}

func (r *deviceApprovalResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_device_approval"
}

func (r *deviceApprovalResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: `
Accepts or rejects a device that has enrolled. The device must have contacted a Controller already, so that it has an ID.

**Destroying this resource rejects the device**, which takes it off the network. To stop managing a device without cutting it off, use a ` + "`removed`" + ` block with ` + "`destroy = false`" + `, or ` + "`terraform state rm`" + `.

~> Do not drive this resource from a ` + "`bowtie_devices`" + ` lookup of pending devices. That accepts any device that asks. A device also leaves the pending list once it is accepted, so the next apply would destroy its approval and reject it. List the device IDs you trust instead.

Use ` + "`bowtie_controller_approval`" + ` for a Controller that is joining.
`,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The device ID.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"device_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The ID of the device to accept or reject.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"state": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(deviceAccepted),
				MarkdownDescription: "`accepted` or `rejected`. Defaults to `accepted`.",
				Validators: []validator.String{
					stringvalidator.OneOf(deviceAccepted, deviceRejected),
				},
			},
			"public_key_fingerprint": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The fingerprint of the key the device must hold: the SHA-256 of its base64 public key, in lowercase hex. The change is refused if the device holds another key. It is checked whenever Terraform changes the state, and not in between.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(keyFingerprint, "must be 64 lowercase hex characters"),
				},
			},
		},
	}
}

func (r *deviceApprovalResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func addControllerDeviceError(diags *diag.Diagnostics, id string) {
	diags.AddAttributeError(path.Root("device_id"), "Device belongs to a Controller", fmt.Sprintf("Device %s is a Controller. Use bowtie_controller_approval for it.", id))
}

func (r *deviceApprovalResource) apply(plan *deviceApprovalResourceModel, diags *diag.Diagnostics) {
	id := plan.DeviceID.ValueString()
	devices, err := r.client.ListDevices()
	if err != nil {
		diags.AddError("Failed to read devices", err.Error())
		return
	}
	device, ok := devices[id]
	if !ok {
		diags.AddAttributeError(path.Root("device_id"), "Device not found", fmt.Sprintf("No device has the ID %q. A device appears once it has contacted a Controller.", id))
		return
	}
	if device.IsController() {
		addControllerDeviceError(diags, id)
		return
	}

	wantedKey := plan.PublicKeyFingerprint.ValueString()
	if wantedKey != "" && device.KeyFingerprint() != wantedKey {
		diags.AddAttributeError(
			path.Root("public_key_fingerprint"),
			"Device holds another key",
			fmt.Sprintf("Device %s holds a key with the fingerprint %q. Nothing was changed.", id, device.KeyFingerprint()),
		)
		return
	}

	if err := r.client.SetDeviceState(id, plan.State.ValueString(), wantedKey); err != nil {
		diags.AddError("Failed to change device state", fmt.Sprintf("Unexpected error setting device %s to %s: %s", id, plan.State.ValueString(), err.Error()))
		return
	}
	plan.ID = plan.DeviceID
}

func (r *deviceApprovalResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan deviceApprovalResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(&plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *deviceApprovalResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state deviceApprovalResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	devices, err := r.client.ListDevices()
	if err != nil {
		resp.Diagnostics.AddError("Failed to read devices", err.Error())
		return
	}
	device, ok := devices[state.DeviceID.ValueString()]
	if !ok {
		resp.Diagnostics.AddAttributeWarning(path.Root("device_id"), "Device not found, removing its approval from state", state.DeviceID.ValueString())
		resp.State.RemoveResource(ctx)
		return
	}
	// Without this, importing a Controller's device and destroying it would
	// reject the Controller.
	if device.IsController() {
		addControllerDeviceError(&resp.Diagnostics, device.ID)
		return
	}

	state.ID = state.DeviceID
	state.State = types.StringValue(device.State)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *deviceApprovalResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan deviceApprovalResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(&plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *deviceApprovalResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state deviceApprovalResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.DeviceID.ValueString()
	if err := r.client.SetDeviceState(id, deviceRejected, ""); err != nil && !isNotFoundError(err) {
		resp.Diagnostics.AddError("Failed to reject device", fmt.Sprintf("Unexpected error rejecting device %s: %s", id, err.Error()))
	}
}

func (r *deviceApprovalResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("device_id"), req, resp)
}
