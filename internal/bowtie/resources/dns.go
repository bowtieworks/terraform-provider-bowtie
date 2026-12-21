package resources

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/bowtieworks/terraform-provider-bowtie/internal/bowtie/client"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &dnsResource{}
var _ resource.ResourceWithImportState = &dnsResource{}
var _ resource.ResourceWithModifyPlan = &dnsResource{}
var _ resource.ResourceWithValidateConfig = &dnsResource{}

type dnsResource struct {
	client *client.Client
}

type dnsResourceModel struct {
	ID               types.String              `tfsdk:"id"`
	LastUpdated      types.String              `tfsdk:"last_updated"`
	Name             types.String              `tfsdk:"name"`
	Servers          []dnsServersResourceModel `tfsdk:"servers"`
	IncludeOnlySites types.List                `tfsdk:"include_only_sites"`
	IsCounted        types.Bool                `tfsdk:"is_counted"`
	IsDNS64          types.Bool                `tfsdk:"is_dns64"`
	IsLog            types.Bool                `tfsdk:"is_log"`
	IsDropA          types.Bool                `tfsdk:"is_drop_a"`
	IsDropAll        types.Bool                `tfsdk:"is_drop_all"`
	IsSearchDomain   types.Bool                `tfsdk:"is_search_domain"`
	DNS64Exclude     []dnsExcludeResourceModel `tfsdk:"excludes"`

	StrategyDNS64     types.String `tfsdk:"strategy_dns64"`
	StrategyResolver  types.String `tfsdk:"strategy_resolver"`
	SearchDomainOrder types.Int64  `tfsdk:"search_domain_order"`
}

// dnsStrategy ties one of the older on/off settings to the strategy that
// supersedes it.
type dnsStrategy struct {
	name     string
	boolName string
	// enabled reports the on/off value a strategy stands for.
	enabled func(strategy string) bool
	// fallback is the strategy to use for an on/off value when no strategy that
	// matches it is known.
	fallback func(enabled bool) string
}

var dns64Strategy = dnsStrategy{
	name:     "strategy_dns64",
	boolName: "is_dns64",
	enabled:  func(strategy string) bool { return strategy != "never" },
	fallback: func(enabled bool) string {
		if enabled {
			return "preferred"
		}
		return "never"
	},
}

var resolverStrategy = dnsStrategy{
	name:     "strategy_resolver",
	boolName: "is_drop_all",
	enabled:  func(strategy string) bool { return strategy == "drop" },
	fallback: func(enabled bool) string {
		if enabled {
			return "drop"
		}
		return "overlay"
	},
}

var dnsStrategies = []dnsStrategy{dns64Strategy, resolverStrategy}

// choose picks the strategy for an on/off value, keeping the current one when
// it already means the same.
func (s dnsStrategy) choose(enabled bool, current string) string {
	if current != "" && s.enabled(current) == enabled {
		return current
	}
	return s.fallback(enabled)
}

func (s dnsStrategy) conflict(diags *diag.Diagnostics, strategy string, enabled bool) {
	diags.AddAttributeError(
		path.Root(s.name),
		"Conflicting DNS settings",
		fmt.Sprintf("%s = %q contradicts %s = %t. Set only %s.", s.name, strategy, s.boolName, enabled, s.name),
	)
}

type dnsServersResourceModel struct {
	ID    types.String `tfsdk:"id"`
	Addr  types.String `tfsdk:"addr"`
	Order types.Int64  `tfsdk:"order"`
}

type dnsExcludeResourceModel struct {
	ID    types.String `tfsdk:"id"`
	Name  types.String `tfsdk:"name"`
	Order types.Int64  `tfsdk:"order"`
}

func NewDNSResource() resource.Resource {
	return &dnsResource{}
}

func (d *dnsResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dns"
}

func (d *dnsResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: `
Used to control organization DNS settings. ` + "`{{ .Name }}`" + ` can enable resolution for internal names reachable over the private network tunnel.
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
				MarkdownDescription: "Metadata about the last time a write API was called by this provider for this resource.",
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The DNS zone name you wish to target. Example: `example.com`",
			},
			"servers": schema.ListNestedAttribute{
				MarkdownDescription: "Provider Metadata storing extra API data about the upstream servers for this domain",
				Required:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							MarkdownDescription: "Internal resource ID.",
							Computed:            true,
							PlanModifiers: []planmodifier.String{
								stringplanmodifier.UseStateForUnknown(),
							},
						},
						"addr": schema.StringAttribute{
							MarkdownDescription: "The IP address for this DNS server.",
							Required:            true,
						},
						"order": schema.Int64Attribute{
							MarkdownDescription: "The order for this DNS server.",
							Computed:            true,
							PlanModifiers: []planmodifier.Int64{
								int64planmodifier.UseStateForUnknown(),
							},
						},
					},
				},
			},
			"include_only_sites": schema.ListAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Limit name resolution for this domain only to these site IDs. When omitted, the sites already set on the Controller are kept. Set to `[]` to remove the limit.",
				PlanModifiers: []planmodifier.List{
					listplanmodifier.UseStateForUnknown(),
				},
			},
			"is_dns64": schema.BoolAttribute{
				Default:             booldefault.StaticBool(true),
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether to resolve names using DNS64. Use `strategy_dns64` for finer control.",
			},
			"strategy_dns64": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "When to translate IPv4 answers with DNS64: `preferred`, `fallback` (only when there is no IPv6 answer), or `never`. When omitted, it follows `is_dns64` and keeps a matching strategy set on the Controller.",
				Validators: []validator.String{
					stringvalidator.OneOf("preferred", "fallback", "never"),
				},
			},
			"is_counted": schema.BoolAttribute{
				Default:             booldefault.StaticBool(true),
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether to only log metrics for this domain and not all requests.",
			},
			"is_log": schema.BoolAttribute{
				Default:             booldefault.StaticBool(false),
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether to log all requests for names in this domain.",
			},
			"is_drop_a": schema.BoolAttribute{
				Default:             booldefault.StaticBool(true),
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether to drop A record responses from requests for this domain. Current Controllers always drop them, whatever this is set to.",
			},
			"is_drop_all": schema.BoolAttribute{
				Default:             booldefault.StaticBool(false),
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether all record responses for this domain should be dropped. Use `strategy_resolver` for finer control.",
			},
			"strategy_resolver": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "How answers from these servers combine with public DNS: `overlay`, `exclusive`, or `drop`. When omitted, it follows `is_drop_all` and keeps a matching strategy set on the Controller.",
				Validators: []validator.String{
					stringvalidator.OneOf("overlay", "exclusive", "drop"),
				},
			},
			"is_search_domain": schema.BoolAttribute{
				Default:             booldefault.StaticBool(false),
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether this domain should be treated as a search domain.",
			},
			"search_domain_order": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The position of this domain among the search domains, lowest first. When omitted, the value set on the Controller is kept.",
				Validators: []validator.Int64{
					int64validator.Between(0, 65535),
				},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"excludes": schema.ListNestedAttribute{
				MarkdownDescription: "Names under this domain to exclude from resolution.",
				Optional:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							MarkdownDescription: "Internal resource ID.",
							Computed:            true,
							PlanModifiers: []planmodifier.String{
								stringplanmodifier.UseStateForUnknown(),
							},
						},
						"name": schema.StringAttribute{
							MarkdownDescription: "Name to exclude sending to the upstream server for resolution.",
							Required:            true,
						},
						"order": schema.Int64Attribute{
							MarkdownDescription: "Order when presented with other excluded names in the web interface",
							Computed:            true,
							PlanModifiers: []planmodifier.Int64{
								int64planmodifier.UseStateForUnknown(),
							},
						},
					},
				},
			},
		},
	}
}

func (d *dnsResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configuration Type",
			fmt.Sprintf("Expected *client.Client, got: %T, please report this to the provider.", req.ProviderData),
		)
	}

	d.client = client
}

func (d *dnsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	for _, s := range dnsStrategies {
		var strategy types.String
		var enabled types.Bool
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(s.name), &strategy)...)
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(s.boolName), &enabled)...)
		if isSet(strategy) && isSetBool(enabled) && s.enabled(strategy.ValueString()) != enabled.ValueBool() {
			s.conflict(&resp.Diagnostics, strategy.ValueString(), enabled.ValueBool())
		}
	}
}

// ModifyPlan keeps each strategy and its on/off setting in agreement. A
// configured strategy decides the on/off value, and otherwise the on/off value
// decides the strategy.
func (d *dnsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}

	for _, s := range dnsStrategies {
		var configStrategy, stateStrategy types.String
		var configEnabled, enabled types.Bool
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(s.name), &configStrategy)...)
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(s.boolName), &configEnabled)...)
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(s.boolName), &enabled)...)
		if !req.State.Raw.IsNull() {
			resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(s.name), &stateStrategy)...)
		}
		if resp.Diagnostics.HasError() {
			return
		}

		if !configStrategy.IsNull() {
			if configEnabled.IsNull() {
				enabled = types.BoolUnknown()
				if !configStrategy.IsUnknown() {
					enabled = types.BoolValue(s.enabled(configStrategy.ValueString()))
				}
				resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(s.boolName), enabled)...)
			}
			continue
		}

		strategy := types.StringUnknown()
		if !enabled.IsUnknown() {
			strategy = types.StringValue(s.choose(enabled.ValueBool(), stateStrategy.ValueString()))
		}
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(s.name), strategy)...)
	}

	if req.State.Raw.IsNull() {
		return
	}

	// The framework decided whether anything changes, and so whether
	// last_updated does, before the settings above were brought into agreement.
	var updated types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("last_updated"), &updated)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("last_updated"), updated)...)
	if !resp.Plan.Raw.Equal(req.State.Raw) {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("last_updated"), types.StringUnknown())...)
	}
}

// resolve settles the values that were still unknown when the plan was made.
func (s dnsStrategy) resolve(strategy *types.String, enabled *types.Bool, current string, diags *diag.Diagnostics) {
	if strategy.IsUnknown() || strategy.IsNull() {
		*strategy = types.StringValue(s.choose(enabled.ValueBool(), current))
	}
	if enabled.IsUnknown() || enabled.IsNull() {
		*enabled = types.BoolValue(s.enabled(strategy.ValueString()))
	}
	if s.enabled(strategy.ValueString()) != enabled.ValueBool() {
		s.conflict(diags, strategy.ValueString(), enabled.ValueBool())
	}
}

// nextOrder numbers a new list entry after the one before it.
func nextOrder(planned types.Int64, index int, previous int64) int64 {
	if isSetInt(planned) {
		return planned.ValueInt64()
	}
	if previous+1 > int64(index) {
		return previous + 1
	}
	return int64(index)
}

// toClient builds the DNS configuration to send, assigning IDs and orders to
// new servers and excludes.
func (m *dnsResourceModel) toClient(ctx context.Context, diags *diag.Diagnostics) client.DNS {
	servers := map[string]client.Server{}
	previous := int64(-1)
	for i := range m.Servers {
		server := &m.Servers[i]
		if !isSet(server.ID) {
			server.ID = types.StringValue(uuid.NewString())
		}
		previous = nextOrder(server.Order, i, previous)
		server.Order = types.Int64Value(previous)
		servers[server.ID.ValueString()] = client.Server{
			ID:    server.ID.ValueString(),
			Addr:  server.Addr.ValueString(),
			Order: previous,
		}
	}

	excludes := map[string]client.DNSExclude{}
	previous = -1
	for i := range m.DNS64Exclude {
		exclude := &m.DNS64Exclude[i]
		if !isSet(exclude.ID) {
			exclude.ID = types.StringValue(uuid.NewString())
		}
		previous = nextOrder(exclude.Order, i, previous)
		exclude.Order = types.Int64Value(previous)
		excludes[exclude.ID.ValueString()] = client.DNSExclude{
			ID:    exclude.ID.ValueString(),
			Name:  exclude.Name.ValueString(),
			Order: previous,
		}
	}

	dns := client.DNS{
		ID:               m.ID.ValueString(),
		Name:             m.Name.ValueString(),
		IsDNS64:          m.IsDNS64.ValueBool(),
		Servers:          servers,
		IsCounted:        m.IsCounted.ValueBool(),
		IsLog:            m.IsLog.ValueBool(),
		IsDropA:          m.IsDropA.ValueBool(),
		IsDropAll:        m.IsDropAll.ValueBool(),
		IsSearchDomain:   m.IsSearchDomain.ValueBool(),
		DNS64Exclude:     excludes,
		StrategyDNS64:    m.StrategyDNS64.ValueString(),
		StrategyResolver: m.StrategyResolver.ValueString(),
	}
	if !m.IncludeOnlySites.IsNull() && !m.IncludeOnlySites.IsUnknown() {
		dns.IncludeOnlySites = listToStrings(ctx, m.IncludeOnlySites, diags)
	}
	if isSetInt(m.SearchDomainOrder) {
		order := m.SearchDomainOrder.ValueInt64()
		dns.SearchDomainOrder = &order
	}
	return dns
}

// sitesFromDNS keeps the configured spelling of the site list when it holds the
// same sites. A nil list, from a Controller that does not report it, is null.
func sitesFromDNS(ctx context.Context, sites []string, prior types.List, diags *diag.Diagnostics) types.List {
	if sites == nil {
		return types.ListNull(types.StringType)
	}
	if !prior.IsNull() && !prior.IsUnknown() && sameStrings(listToStrings(ctx, prior, diags), sites) {
		return prior
	}
	list, d := types.ListValueFrom(ctx, types.StringType, sites)
	diags.Append(d...)
	return list
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	a, b = append([]string{}, a...), append([]string{}, b...)
	sort.Strings(a)
	sort.Strings(b)
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (d *dnsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dnsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if plan.ID.ValueString() == "" {
		plan.ID = types.StringValue(uuid.NewString())
	}

	dns64Strategy.resolve(&plan.StrategyDNS64, &plan.IsDNS64, "", &resp.Diagnostics)
	resolverStrategy.resolve(&plan.StrategyResolver, &plan.IsDropAll, "", &resp.Diagnostics)
	dns := plan.toClient(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	saved, err := d.client.UpsertDNS(dns)
	if err != nil {
		resp.Diagnostics.AddError(
			"Failed talking to bowtie server",
			"Unexpected error creating dns setting: "+err.Error(),
		)
		return
	}

	fillUnknown(&plan.IncludeOnlySites, sitesFromDNS(ctx, saved.IncludeOnlySites, plan.IncludeOnlySites, &resp.Diagnostics))
	fillUnknown(&plan.SearchDomainOrder, int64FromPtr(saved.SearchDomainOrder))
	plan.LastUpdated = types.StringValue(time.Now().Format(time.RFC850))

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (d *dnsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state dnsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	dnss, err := d.client.GetDNS()
	if err != nil {
		resp.Diagnostics.AddError(
			"Failed communicating with the bowtie api",
			"Unexpected error reading DNS settings: "+err.Error(),
		)
		return
	}

	dns, present := dnss[state.ID.ValueString()]
	if !present {
		resp.Diagnostics.AddAttributeWarning(
			path.Root("id"),
			"resource not found, removing from state",
			state.ID.ValueString(),
		)
		resp.State.RemoveResource(ctx)
		return
	}

	state.Servers = []dnsServersResourceModel{}
	for _, v := range dns.Servers {
		state.Servers = append(state.Servers, dnsServersResourceModel{
			ID:    types.StringValue(v.ID),
			Addr:  types.StringValue(v.Addr),
			Order: types.Int64Value(v.Order),
		})
	}

	sort.Slice(state.Servers, func(i, j int) bool {
		return state.Servers[i].Order.ValueInt64() < state.Servers[j].Order.ValueInt64()
	})

	// Leaving excludes out and setting it to an empty list mean the same to the
	// Controller, but Terraform tells them apart.
	if state.DNS64Exclude != nil || len(dns.DNS64Exclude) > 0 {
		state.DNS64Exclude = []dnsExcludeResourceModel{}
	}
	for _, v := range dns.DNS64Exclude {
		state.DNS64Exclude = append(state.DNS64Exclude, dnsExcludeResourceModel{
			ID:    types.StringValue(v.ID),
			Name:  types.StringValue(v.Name),
			Order: types.Int64Value(v.Order),
		})
	}

	sort.Slice(state.DNS64Exclude, func(i, j int) bool {
		return state.DNS64Exclude[i].Order.ValueInt64() < state.DNS64Exclude[j].Order.ValueInt64()
	})

	state.IncludeOnlySites = sitesFromDNS(ctx, dns.IncludeOnlySites, state.IncludeOnlySites, &resp.Diagnostics)

	state.Name = types.StringValue(dns.Name)

	state.IsCounted = types.BoolValue(dns.IsCounted)
	// The Controller always reports true, so refreshing a configured false would
	// show a change on every plan.
	if state.IsDropA.IsNull() {
		state.IsDropA = types.BoolValue(dns.IsDropA)
	}
	state.IsDropAll = types.BoolValue(dns.IsDropAll)
	state.IsDNS64 = types.BoolValue(dns.IsDNS64)
	state.StrategyDNS64 = types.StringValue(dns64Strategy.choose(dns.IsDNS64, dns.StrategyDNS64))
	state.StrategyResolver = types.StringValue(resolverStrategy.choose(dns.IsDropAll, dns.StrategyResolver))
	state.SearchDomainOrder = int64FromPtr(dns.SearchDomainOrder)
	state.IsLog = types.BoolValue(dns.IsLog)
	state.IsSearchDomain = types.BoolValue(dns.IsSearchDomain)

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (d *dnsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, config dnsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	all, err := d.client.GetDNS()
	if err != nil {
		resp.Diagnostics.AddError(
			"Failed updating the dns settings",
			"Unexpected error reading the dns settings before updating them: "+err.Error(),
		)
		return
	}
	current, present := all[plan.ID.ValueString()]
	if !present {
		resp.Diagnostics.AddError(
			"Failed updating the dns settings",
			"The dns settings "+plan.ID.ValueString()+" were deleted after this plan was made. Run terraform plan again.",
		)
		return
	}

	var unmanaged unmanagedFields
	currentSites := sitesFromDNS(ctx, current.IncludeOnlySites, plan.IncludeOnlySites, &resp.Diagnostics)
	plan.IncludeOnlySites = keepUnmanaged(&unmanaged, "include_only_sites", config.IncludeOnlySites, plan.IncludeOnlySites, currentSites)
	plan.SearchDomainOrder = keepUnmanaged(&unmanaged, "search_domain_order", config.SearchDomainOrder, plan.SearchDomainOrder, int64FromPtr(current.SearchDomainOrder))

	dns64Strategy.resolve(&plan.StrategyDNS64, &plan.IsDNS64, current.StrategyDNS64, &resp.Diagnostics)
	resolverStrategy.resolve(&plan.StrategyResolver, &plan.IsDropAll, current.StrategyResolver, &resp.Diagnostics)
	dns64Strategy.checkUnmanaged(&unmanaged, config.StrategyDNS64, plan.StrategyDNS64, current.StrategyDNS64)
	resolverStrategy.checkUnmanaged(&unmanaged, config.StrategyResolver, plan.StrategyResolver, current.StrategyResolver)
	unmanaged.report("DNS settings "+plan.ID.ValueString(), &resp.Diagnostics)

	dns := plan.toClient(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := d.client.UpsertDNS(dns); err != nil {
		resp.Diagnostics.AddError(
			"Failed updating the dns settings",
			"Unexpected Error updating the dns: "+err.Error(),
		)
		return
	}

	plan.LastUpdated = types.StringValue(time.Now().Format(time.RFC850))
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// checkUnmanaged records a strategy that changed on the Controller since the
// plan, to one that also matches the on/off setting.
func (s dnsStrategy) checkUnmanaged(fields *unmanagedFields, config, plan types.String, current string) {
	if config.IsNull() && current != "" && plan.ValueString() != current && s.enabled(plan.ValueString()) == s.enabled(current) {
		fields.changed = append(fields.changed, s.name)
	}
}

func (d *dnsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var plan dnsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := d.client.DeleteDNS(plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Failed to delete the dns settings",
			"Unexpected error communicating with bowtie api: "+err.Error(),
		)
	}
}

func (d *dnsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func mergeServerDetails(serverList []types.String, serverDetails []dnsServersResourceModel) []client.Server {
	var result []client.Server = []client.Server{}
	for index, addr := range serverList {
		id := uuid.NewString()
		if len(serverDetails) >= index+1 {
			id = serverDetails[index].ID.ValueString()
		}
		result = append(result, client.Server{
			ID:    id,
			Addr:  addr.ValueString(),
			Order: int64(index),
		})
	}
	return result
}

func mergeExcludeDNSDetails(excludeList []types.String, excludeDetails []dnsExcludeResourceModel) []client.DNSExclude {
	var result []client.DNSExclude = []client.DNSExclude{}

	for index, name := range excludeList {
		id := uuid.NewString()
		if len(excludeDetails) >= index+1 {
			id = excludeDetails[index].ID.ValueString()
		}
		result = append(result, client.DNSExclude{
			ID:    id,
			Name:  name.ValueString(),
			Order: int64(index),
		})
	}
	return result
}
