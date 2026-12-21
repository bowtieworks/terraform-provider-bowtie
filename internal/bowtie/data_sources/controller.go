package data_sources

import (
	"context"

	"github.com/bowtieworks/terraform-provider-bowtie/internal/bowtie/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource                     = &controllerDataSource{}
	_ datasource.DataSourceWithConfigure        = &controllerDataSource{}
	_ datasource.DataSourceWithConfigValidators = &controllerDataSource{}
)

func NewControllerDataSource() datasource.DataSource {
	return &controllerDataSource{}
}

type controllerDataSource struct {
	client *client.Client
}

type controllerDataSourceModel struct {
	ID             types.String `tfsdk:"id"`
	PublicAddress  types.String `tfsdk:"public_address"`
	HTTPSEndpoint  types.String `tfsdk:"https_endpoint"`
	SiteID         types.String `tfsdk:"site_id"`
	DeviceID       types.String `tfsdk:"device_id"`
	PublicKey      types.String `tfsdk:"public_key"`
	IPV6           types.String `tfsdk:"ipv6"`
	CurrentVersion types.String `tfsdk:"current_version"`
}

func (d *controllerDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_controller"
}

func (d *controllerDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up a Controller, for example to find the ID to import it by. Set exactly one of `id`, `public_address`, or `https_endpoint`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The Controller ID.",
			},
			"public_address": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The address other Controllers and clients use to reach this Controller, exactly as the Control Plane shows it.",
			},
			"https_endpoint": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The Controller's HTTPS endpoint, exactly as the Control Plane shows it.",
			},
			"site_id":         schema.StringAttribute{Computed: true, MarkdownDescription: "The site the Controller belongs to."},
			"device_id":       schema.StringAttribute{Computed: true, MarkdownDescription: "The ID of the Controller's own device."},
			"public_key":      schema.StringAttribute{Computed: true, MarkdownDescription: "The Controller's VPN public key."},
			"ipv6":            schema.StringAttribute{Computed: true, MarkdownDescription: "The Controller's address in the tunnel."},
			"current_version": schema.StringAttribute{Computed: true, MarkdownDescription: "The software version the Controller is running."},
		},
	}
}

func (d *controllerDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("public_address"), path.MatchRoot("https_endpoint")),
	}
}

func (d *controllerDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configuredClient(req, resp)
}

func (d *controllerDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state controllerDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	controllers, err := d.client.ListControllers()
	if err != nil {
		resp.Diagnostics.AddError("Failed to read Controllers", err.Error())
		return
	}

	by := "ID"
	wanted := state.ID.ValueString()
	key := func(c client.ControllerSettings) string { return c.ID }
	switch {
	case !state.PublicAddress.IsNull():
		by = "public address"
		wanted = state.PublicAddress.ValueString()
		key = func(c client.ControllerSettings) string { return c.PublicAddress }
	case !state.HTTPSEndpoint.IsNull():
		by = "HTTPS endpoint"
		wanted = state.HTTPSEndpoint.ValueString()
		key = func(c client.ControllerSettings) string { return c.HTTPSEndpoint }
	}

	controller, err := findOne(controllers, "Controller", by, wanted, key)
	if err != nil {
		resp.Diagnostics.AddError("Controller lookup failed", err.Error())
		return
	}

	state.ID = types.StringValue(controller.ID)
	state.PublicAddress = types.StringValue(controller.PublicAddress)
	state.HTTPSEndpoint = types.StringValue(controller.HTTPSEndpoint)
	state.SiteID = types.StringPointerValue(controller.SiteID)
	state.DeviceID = types.StringPointerValue(controller.DeviceID)
	state.PublicKey = types.StringValue(controller.PublicKey)
	state.IPV6 = types.StringPointerValue(controller.IPV6)
	state.CurrentVersion = types.StringPointerValue(controller.CurrentVersion)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
