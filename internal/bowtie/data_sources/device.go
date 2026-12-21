package data_sources

import (
	"context"
	"fmt"

	"github.com/bowtieworks/terraform-provider-bowtie/internal/bowtie/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource                     = &deviceDataSource{}
	_ datasource.DataSourceWithConfigure        = &deviceDataSource{}
	_ datasource.DataSourceWithConfigValidators = &deviceDataSource{}
)

func NewDeviceDataSource() datasource.DataSource {
	return &deviceDataSource{}
}

type deviceDataSource struct {
	client *client.Client
}

type deviceDataSourceModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	IPV6            types.String `tfsdk:"ipv6"`
	PublicKey       types.String `tfsdk:"public_key"`
	Serial          types.String `tfsdk:"serial"`
	State           types.String `tfsdk:"state"`
	ControllerID    types.String `tfsdk:"controller_id"`
	AssignedToUser  types.String `tfsdk:"assigned_to_user"`
	DeviceType      types.String `tfsdk:"device_type"`
	DeviceOS        types.String `tfsdk:"device_os"`
	LastSeen        types.String `tfsdk:"last_seen"`
	LastSeenVersion types.String `tfsdk:"last_seen_version"`
}

func (d *deviceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_device"
}

func (d *deviceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "The device's unique identifier.",
		},
		"name": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "The device name. Devices choose their own names, so prefer `id` or `serial` when the result grants access. The lookup fails if several devices share it.",
		},
		"serial": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "The device serial number, used for pre-approval.",
		},
	}
	for name, attribute := range deviceDetailAttributes() {
		attributes[name] = attribute
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up an enrolled device by ID, name, or serial number, for example to read its enrollment state or reference it in a policy source. Set exactly one of `id`, `name`, or `serial`.",
		Attributes:          attributes,
	}
}

func deviceDetailAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"ipv6":              schema.StringAttribute{Computed: true, MarkdownDescription: "The device's assigned IPv6 prefix."},
		"public_key":        schema.StringAttribute{Computed: true, MarkdownDescription: "The device's VPN public key."},
		"state":             schema.StringAttribute{Computed: true, MarkdownDescription: "Enrollment state: `pending`, `accepted`, or `rejected`."},
		"controller_id":     schema.StringAttribute{Computed: true, MarkdownDescription: "The Controller this device belongs to, when it is a Controller's own device."},
		"assigned_to_user":  schema.StringAttribute{Computed: true, MarkdownDescription: "The user this device is assigned to, if any."},
		"device_type":       schema.StringAttribute{Computed: true, MarkdownDescription: "The device type."},
		"device_os":         schema.StringAttribute{Computed: true, MarkdownDescription: "The device operating system."},
		"last_seen":         schema.StringAttribute{Computed: true, MarkdownDescription: "When the device was last seen."},
		"last_seen_version": schema.StringAttribute{Computed: true, MarkdownDescription: "The client version last reported by the device."},
	}
}

func (d *deviceDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name"), path.MatchRoot("serial")),
	}
}

func (d *deviceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configuration Type",
			fmt.Sprintf("Expected *client.Client, got: %T, please report this to the provider.", req.ProviderData),
		)
		return
	}
	d.client = c
}

func (d *deviceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state deviceDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	devices, err := d.client.ListDevices()
	if err != nil {
		resp.Diagnostics.AddError("Failed to read devices", err.Error())
		return
	}

	all := make([]client.Device, 0, len(devices))
	for _, device := range devices {
		all = append(all, device)
	}

	by := "ID"
	wanted := state.ID.ValueString()
	key := func(device client.Device) string { return device.ID }
	switch {
	case !state.Name.IsNull():
		by = "name"
		wanted = state.Name.ValueString()
		key = func(device client.Device) string { return device.Name }
	case !state.Serial.IsNull():
		by = "serial number"
		wanted = state.Serial.ValueString()
		key = func(device client.Device) string { return device.Serial }
	}

	device, err := findOne(all, "device", by, wanted, key)
	if err != nil {
		resp.Diagnostics.AddError("Device lookup failed", err.Error())
		return
	}

	state = deviceToModel(device)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func deviceToModel(device client.Device) deviceDataSourceModel {
	return deviceDataSourceModel{
		ID:              types.StringValue(device.ID),
		Name:            types.StringValue(device.Name),
		IPV6:            types.StringValue(device.IPV6),
		PublicKey:       types.StringValue(device.PublicKey),
		Serial:          types.StringValue(device.Serial),
		State:           types.StringValue(device.State),
		ControllerID:    types.StringValue(device.ControllerID),
		AssignedToUser:  types.StringValue(device.AssignedToUser),
		DeviceType:      types.StringValue(device.DeviceType),
		DeviceOS:        types.StringValue(device.DeviceOS),
		LastSeen:        types.StringValue(device.LastSeen),
		LastSeenVersion: types.StringValue(device.LastSeenVersion),
	}
}
