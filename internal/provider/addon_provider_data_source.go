package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kemeter/terraform-provider-kemeter/internal/client"
)

var _ datasource.DataSourceWithConfigure = (*addonProviderDataSource)(nil)

// NewAddonProviderDataSource returns the kemeter_addon_provider data source.
func NewAddonProviderDataSource() datasource.DataSource {
	return &addonProviderDataSource{}
}

type addonProviderDataSource struct {
	client *client.Client
}

type addonProviderModel struct {
	ID       types.String     `tfsdk:"id"`
	Template types.String     `tfsdk:"template"`
	Name     types.String     `tfsdk:"name"`
	Category types.String     `tfsdk:"category"`
	Plans    []addonPlanModel `tfsdk:"plans"`
}

type addonPlanModel struct {
	ID              types.String  `tfsdk:"id"`
	Name            types.String  `tfsdk:"name"`
	Dedicated       types.Bool    `tfsdk:"dedicated"`
	MaxStorageBytes types.Int64   `tfsdk:"max_storage_bytes"`
	MaxConnections  types.Int64   `tfsdk:"max_connections"`
	MemoryBytes     types.Int64   `tfsdk:"memory_bytes"`
	PricePerDay     types.Float64 `tfsdk:"price_per_day"`
}

func (d *addonProviderDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_addon_provider"
}

func (d *addonProviderDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A kind of addon and the plans it offers.",
		Attributes: map[string]schema.Attribute{
			"template": schema.StringAttribute{
				Description: "Template of the provider: `postgresql`, `mysql`, `valkey` or `volume`.",
				Required:    true,
			},
			"id": schema.StringAttribute{
				Description: "ID of the provider.",
				Computed:    true,
			},
			"name": schema.StringAttribute{
				Description: "Name of the provider.",
				Computed:    true,
			},
			"category": schema.StringAttribute{
				Description: "Category of the provider, such as `database` or `storage`.",
				Computed:    true,
			},
			"plans": schema.ListNestedAttribute{
				Description: "Plans of the provider.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                schema.StringAttribute{Computed: true, Description: "ID of the plan."},
						"name":              schema.StringAttribute{Computed: true, Description: "Name of the plan."},
						"dedicated":         schema.BoolAttribute{Computed: true, Description: "Whether the addon gets an instance of its own rather than a share of a server."},
						"max_storage_bytes": schema.Int64Attribute{Computed: true, Description: "Storage the plan includes, in bytes. Null when unlimited."},
						"max_connections":   schema.Int64Attribute{Computed: true, Description: "Concurrent connections the plan allows. Null when unlimited."},
						"memory_bytes":      schema.Int64Attribute{Computed: true, Description: "Memory of a dedicated plan, in bytes."},
						"price_per_day":     schema.Float64Attribute{Computed: true, Description: "Price per day of a dedicated plan."},
					},
				},
			},
		},
	}
}

func (d *addonProviderDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configuredClient(req.ProviderData, &resp.Diagnostics)
}

func (d *addonProviderDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config addonProviderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var providers []client.AddonProvider
	if err := d.client.Get(ctx, "/addon_providers", &providers); err != nil {
		resp.Diagnostics.AddError("Could not list the addon providers", err.Error())

		return
	}

	provider, err := findProvider(providers, config.Template.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Addon provider not found", err.Error())

		return
	}

	plans := make([]addonPlanModel, 0, len(provider.Plans))
	for _, plan := range provider.Plans {
		plans = append(plans, addonPlanModel{
			ID:              types.StringValue(plan.ID),
			Name:            types.StringValue(plan.Name),
			Dedicated:       types.BoolValue(plan.Dedicated),
			MaxStorageBytes: int64OrNull(plan.MaxStorageBytes),
			MaxConnections:  types.Int64PointerValue(plan.MaxConnections),
			MemoryBytes:     int64OrNull(plan.MemoryBytes),
			PricePerDay:     types.Float64PointerValue(plan.PricePerDay),
		})
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, addonProviderModel{
		ID:       types.StringValue(provider.ID),
		Template: config.Template,
		Name:     types.StringValue(provider.Name),
		Category: types.StringValue(provider.Category),
		Plans:    plans,
	})...)
}

func int64OrNull(value *client.Int64) types.Int64 {
	if value == nil {
		return types.Int64Null()
	}

	return types.Int64Value(int64(*value))
}
