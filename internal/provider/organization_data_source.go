package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kemeter/terraform-provider-kemeter/internal/client"
)

var (
	_ datasource.DataSourceWithConfigure        = (*organizationDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*organizationDataSource)(nil)
)

// NewOrganizationDataSource returns the kemeter_organization data source.
func NewOrganizationDataSource() datasource.DataSource {
	return &organizationDataSource{}
}

type organizationDataSource struct {
	client *client.Client
}

type organizationModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
	Slug types.String `tfsdk:"slug"`
}

func (d *organizationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization"
}

func (d *organizationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "An organization the access token can reach, found by its slug or its name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "ID of the organization.",
				Computed:    true,
			},
			"slug": schema.StringAttribute{
				Description: "Slug of the organization, as in its URLs.",
				Optional:    true,
				Computed:    true,
			},
			"name": schema.StringAttribute{
				Description: "Name of the organization.",
				Optional:    true,
				Computed:    true,
			},
		},
	}
}

func (d *organizationDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("slug"), path.MatchRoot("name")),
	}
}

func (d *organizationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configuredClient(req.ProviderData, &resp.Diagnostics)
}

func (d *organizationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config organizationModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var organizations []client.Organization
	if err := d.client.Get(ctx, "/organizations", &organizations); err != nil {
		resp.Diagnostics.AddError("Could not list the organizations", err.Error())

		return
	}

	for _, organization := range organizations {
		matches := organization.Slug == config.Slug.ValueString()
		if config.Slug.IsNull() {
			matches = strings.EqualFold(organization.Name, config.Name.ValueString())
		}

		if matches {
			resp.Diagnostics.Append(resp.State.Set(ctx, organizationModel{
				ID:   types.StringValue(organization.ID),
				Name: types.StringValue(organization.Name),
				Slug: types.StringValue(organization.Slug),
			})...)

			return
		}
	}

	wanted := config.Slug.ValueString()
	if config.Slug.IsNull() {
		wanted = config.Name.ValueString()
	}
	resp.Diagnostics.AddError("Organization not found",
		fmt.Sprintf("No organization %q among the %d the access token can reach.", wanted, len(organizations)))
}
