package data_sources

import (
	"context"
	"sort"

	"github.com/bowtieworks/terraform-provider-bowtie/internal/bowtie/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &devicesDataSource{}
	_ datasource.DataSourceWithConfigure = &devicesDataSource{}
)

func NewDevicesDataSource() datasource.DataSource {
	return &devicesDataSource{}
}

type devicesDataSource struct {
	client *client.Client
}

type devicesDataSourceModel struct {
	State              types.String            `tfsdk:"state"`
	DeviceOS           types.String            `tfsdk:"device_os"`
	DeviceType         types.String            `tfsdk:"device_type"`
	AssignedToUser     types.String            `tfsdk:"assigned_to_user"`
	IncludeControllers types.Bool              `tfsdk:"include_controllers"`
	IDs                []string                `tfsdk:"ids"`
	Devices            []deviceDataSourceModel `tfsdk:"devices"`
}

func (d *devicesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_devices"
}

func (d *devicesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := map[string]schema.Attribute{
		"id":     schema.StringAttribute{Computed: true, MarkdownDescription: "The device's unique identifier."},
		"name":   schema.StringAttribute{Computed: true, MarkdownDescription: "The device name."},
		"serial": schema.StringAttribute{Computed: true, MarkdownDescription: "The device serial number, used for pre-approval."},
	}
	for name, attribute := range deviceDetailAttributes() {
		attributes[name] = attribute
	}

	resp.Schema = schema.Schema{
		MarkdownDescription: "List enrolled devices, optionally filtered. A device must match every filter that is set. Controllers have devices of their own, which are left out unless `include_controllers` is set.",
		Attributes: map[string]schema.Attribute{
			"state": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only devices in this enrollment state: `pending`, `accepted`, or `rejected`.",
				Validators:          []validator.String{stringvalidator.OneOf("pending", "accepted", "rejected")},
			},
			"device_os": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only devices with this operating system, such as `macos`.",
			},
			"device_type": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only devices of this type, such as `laptop`.",
			},
			"assigned_to_user": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only devices assigned to this user ID.",
			},
			"include_controllers": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Whether to include the Controllers' own devices.",
			},
			"ids": schema.ListAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "The IDs of the matching devices, sorted.",
			},
			"devices": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The matching devices, in the order of `ids`.",
				NestedObject:        schema.NestedAttributeObject{Attributes: attributes},
			},
		},
	}
}

func (d *devicesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configuredClient(req, resp)
}

func (d *devicesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state devicesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	devices, err := d.client.ListDevices()
	if err != nil {
		resp.Diagnostics.AddError("Failed to read devices", err.Error())
		return
	}

	state.IDs = []string{}
	for id, device := range devices {
		if state.matches(device) {
			state.IDs = append(state.IDs, id)
		}
	}
	sort.Strings(state.IDs)

	state.Devices = []deviceDataSourceModel{}
	for _, id := range state.IDs {
		state.Devices = append(state.Devices, deviceToModel(devices[id]))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (m devicesDataSourceModel) matches(device client.Device) bool {
	if device.IsController() && !m.IncludeControllers.ValueBool() {
		return false
	}
	for _, filter := range []struct {
		wanted types.String
		value  string
	}{
		{m.State, device.State},
		{m.DeviceOS, device.DeviceOS},
		{m.DeviceType, device.DeviceType},
		{m.AssignedToUser, device.AssignedToUser},
	} {
		if !filter.wanted.IsNull() && filter.wanted.ValueString() != filter.value {
			return false
		}
	}
	return true
}
