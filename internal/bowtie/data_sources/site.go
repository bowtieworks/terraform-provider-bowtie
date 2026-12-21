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
	_ datasource.DataSource                     = &siteDataSource{}
	_ datasource.DataSourceWithConfigure        = &siteDataSource{}
	_ datasource.DataSourceWithConfigValidators = &siteDataSource{}
)

func NewSiteDataSource() datasource.DataSource {
	return &siteDataSource{}
}

type siteDataSource struct {
	client *client.Client
}

type siteDataSourceModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
}

func (d *siteDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_site"
}

func (d *siteDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up an existing site by name or ID, for example to add a range to a site that Terraform does not manage. Set exactly one of `name` or `id`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The site ID.",
			},
			"name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The site name. The lookup fails if several sites share it.",
			},
		},
	}
}

func (d *siteDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *siteDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configuredClient(req, resp)
}

func (d *siteDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state siteDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	sites, err := d.client.GetSites()
	if err != nil {
		resp.Diagnostics.AddError("Failed to read sites", err.Error())
		return
	}

	by := "ID"
	wanted := state.ID.ValueString()
	key := func(site client.Site) string { return site.ID }
	if state.ID.IsNull() {
		by = "name"
		wanted = state.Name.ValueString()
		key = func(site client.Site) string { return site.Name }
	}

	site, err := findOne(sites, "site", by, wanted, key)
	if err != nil {
		resp.Diagnostics.AddError("Site lookup failed", err.Error())
		return
	}

	state.ID = types.StringValue(site.ID)
	state.Name = types.StringValue(site.Name)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// findOne returns the only item whose key is wanted.
func findOne[T any](items []T, kind, by, wanted string, key func(T) string) (T, error) {
	var match T
	found := 0
	for _, item := range items {
		if key(item) == wanted {
			match = item
			found++
		}
	}
	switch {
	case found == 0:
		return match, fmt.Errorf("no %s has the %s %q", kind, by, wanted)
	case found > 1:
		return match, fmt.Errorf("%d %ss have the %s %q; look it up by ID instead", found, kind, by, wanted)
	}
	return match, nil
}

func configuredClient(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.Client {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configuration Type",
			fmt.Sprintf("Expected *client.Client, got: %T, please report this to the provider.", req.ProviderData),
		)
	}
	return c
}
