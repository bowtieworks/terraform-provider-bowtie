package resources

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/bowtieworks/terraform-provider-bowtie/internal/bowtie/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// enrollmentPoll is a variable so that tests need not wait.
var enrollmentPoll = 5 * time.Second

var _ resource.Resource = &controllerApprovalResource{}

// unknownSite is what a Controller is listed under from its approval until it
// has restarted as a member and reported its own site.
const unknownSite = "00000000-0000-0000-0000-000000000000"

type controllerApprovalResource struct {
	client *client.Client
}

type controllerApprovalResourceModel struct {
	ID                   types.String `tfsdk:"id"`
	PublicKeyFingerprint types.String `tfsdk:"public_key_fingerprint"`
	WaitFor              types.String `tfsdk:"wait_for"`
	RemoveOnDestroy      types.Bool   `tfsdk:"remove_on_destroy"`
	ControllerID         types.String `tfsdk:"controller_id"`
	DeviceID             types.String `tfsdk:"device_id"`
	SiteID               types.String `tfsdk:"site_id"`
	PublicAddress        types.String `tfsdk:"public_address"`
}

func NewControllerApprovalResource() resource.Resource {
	return &controllerApprovalResource{}
}

func (r *controllerApprovalResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_controller_approval"
}

func (r *controllerApprovalResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: `
Approves a Controller that is asking to join, by the fingerprint of its key.

The new Controller logs its fingerprint about once a minute while it waits. Read it there (` + "`journalctl --unit bowtie-server`" + `), and not from the Control Plane, so that you approve the machine you started and not another one that asked.

The provider must sign in as an Owner, to the Controller that the new one contacts. A request is only visible there, and is dropped an hour after the new Controller last asked. If the Controller is a member already, this resource takes over its approval.

Destroying this resource leaves the Controller in place unless ` + "`remove_on_destroy`" + ` is set.
`,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The Controller ID.",
				PlanModifiers:       keep,
			},
			"public_key_fingerprint": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The fingerprint of the joining Controller's key, in lowercase hex.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(keyFingerprint, "must be 64 lowercase hex characters"),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"wait_for": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("10m"),
				MarkdownDescription: "How long to wait for the Controller to ask, such as `90s` or `10m`. Defaults to `10m`.",
				Validators:          []validator.String{durationValidator{}},
			},
			"remove_on_destroy": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether destroying this resource also rejects the Controller and deletes it from the organization. Apply this setting before you destroy.",
			},
			"controller_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The Controller ID, for example to import it as a `bowtie_controller`.",
				PlanModifiers:       keep,
			},
			"device_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The ID of the Controller's own device.",
				PlanModifiers:       keep,
			},
			"site_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The site the Controller belongs to. Empty until the Controller has finished joining, which it does shortly after its approval.",
			},
			"public_address": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The Controller's public address.",
			},
		},
	}
}

type durationValidator struct{}

func (v durationValidator) Description(ctx context.Context) string {
	return "value must be a duration such as 90s or 10m"
}

func (v durationValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v durationValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if d, err := time.ParseDuration(req.ConfigValue.ValueString()); err != nil || d < 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid duration", fmt.Sprintf("%q is not a duration such as 90s or 10m.", req.ConfigValue.ValueString()))
	}
}

func (r *controllerApprovalResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// member finds the Controller device that holds the key, if any.
func (r *controllerApprovalResource) member(fingerprint string) (*client.Device, error) {
	devices, err := r.client.ListDevices()
	if err != nil {
		return nil, err
	}
	for _, device := range devices {
		if device.IsController() && device.KeyFingerprint() == fingerprint {
			device := device
			return &device, nil
		}
	}
	return nil, nil
}

// approve accepts the Controller if it is asking now. It reports false when
// there is nothing to approve yet.
func (r *controllerApprovalResource) approve(fingerprint string) (bool, error) {
	waiting, err := r.client.ListControllerEnrollments()
	if err != nil {
		switch {
		case client.HasStatus(err, http.StatusForbidden):
			return false, fmt.Errorf("only an Owner can approve a Controller, and the provider is not signed in as one: %w", err)
		case isNotFoundError(err):
			return false, fmt.Errorf("this Controller does not hold requests to join for approval; upgrade it to use bowtie_controller_approval: %w", err)
		}
		return false, err
	}

	var match *client.ControllerEnrollment
	for i := range waiting {
		if waiting[i].Fingerprint != fingerprint {
			continue
		}
		if match != nil && match.DeviceID != waiting[i].DeviceID {
			return false, fmt.Errorf("more than one Controller is asking to join with the key %s; reject the ones you do not recognize in the Control Plane", fingerprint)
		}
		match = &waiting[i]
	}

	if match != nil {
		return true, r.client.SetDeviceState(match.DeviceID, deviceAccepted, fingerprint)
	}

	device, err := r.member(fingerprint)
	if err != nil || device == nil {
		return false, err
	}
	if device.State != deviceAccepted {
		return false, fmt.Errorf("Controller %s holds this key but is %s; accept it again in the Control Plane if that is intended", device.ControllerID, device.State)
	}
	return true, nil
}

func (r *controllerApprovalResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan controllerApprovalResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	fingerprint := plan.PublicKeyFingerprint.ValueString()
	wait, err := time.ParseDuration(plan.WaitFor.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("wait_for"), "Invalid duration", err.Error())
		return
	}

	deadline := time.Now().Add(wait)
	for {
		approved, err := r.approve(fingerprint)
		if err != nil {
			resp.Diagnostics.AddError("Failed to approve the Controller", err.Error())
			return
		}
		if approved {
			break
		}
		if !time.Now().Add(enrollmentPoll).Before(deadline) {
			resp.Diagnostics.AddError(
				"No Controller asked to join with this key",
				fmt.Sprintf("Waited %s for a Controller with the key %s. Check that it is running, that its entrypoint is the Controller this provider talks to, and that the fingerprint matches the one in its log.", plan.WaitFor.ValueString(), fingerprint),
			)
			return
		}
		select {
		case <-ctx.Done():
			resp.Diagnostics.AddError("Stopped waiting for the Controller", ctx.Err().Error())
			return
		case <-time.After(enrollmentPoll):
		}
	}

	found, err := r.refresh(&plan)
	if err == nil && !found {
		err = fmt.Errorf("the Controller was approved but is not listed as a member")
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read the approved Controller", err.Error()+". Apply again to pick it up.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// refresh fills in what the Controller reports, or returns false when no
// accepted Controller holds the key.
func (r *controllerApprovalResource) refresh(model *controllerApprovalResourceModel) (bool, error) {
	device, err := r.member(model.PublicKeyFingerprint.ValueString())
	if err != nil {
		return false, err
	}
	if device == nil || device.State != deviceAccepted {
		return false, nil
	}

	controller, err := r.client.GetController(device.ControllerID)
	if err != nil {
		if isNotFoundError(err) {
			return false, nil
		}
		return false, err
	}

	model.ID = types.StringValue(controller.ID)
	model.ControllerID = types.StringValue(controller.ID)
	model.DeviceID = types.StringValue(device.ID)
	model.SiteID = stringFromPtr(controller.SiteID)
	if model.SiteID.ValueString() == unknownSite {
		model.SiteID = types.StringNull()
	}
	model.PublicAddress = types.StringValue(controller.PublicAddress)
	return true, nil
}

func (r *controllerApprovalResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state controllerApprovalResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	found, err := r.refresh(&state)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read the approved Controller", err.Error())
		return
	}
	if !found {
		resp.Diagnostics.AddWarning(
			"Controller is no longer approved, removing its approval from state",
			fmt.Sprintf("Controller %s was removed or rejected, or its key changed.", state.ControllerID.ValueString()),
		)
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update only records wait_for and remove_on_destroy: anything else about an
// approval requires a new one.
func (r *controllerApprovalResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan controllerApprovalResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := r.refresh(&plan)
	if err == nil && !found {
		err = fmt.Errorf("the Controller is no longer a member")
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read the approved Controller", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *controllerApprovalResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state controllerApprovalResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ControllerID.ValueString()
	if !state.RemoveOnDestroy.ValueBool() {
		resp.Diagnostics.AddWarning(
			"Controller not removed from Bowtie",
			fmt.Sprintf("Controller %s is still a member. Set remove_on_destroy and apply before destroying to remove it, or remove it in the Control Plane.", id),
		)
		return
	}

	if err := r.client.SetDeviceState(state.DeviceID.ValueString(), deviceRejected, ""); err != nil && !isNotFoundError(err) {
		resp.Diagnostics.AddError("Failed to reject the Controller", fmt.Sprintf("Unexpected error rejecting Controller %s: %s", id, err.Error()))
		return
	}
	if err := r.client.DeleteController(id); err != nil {
		resp.Diagnostics.AddError("Failed to delete the Controller", fmt.Sprintf("Controller %s was rejected but not deleted: %s", id, err.Error()))
	}
}
