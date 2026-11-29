// Package provider implements the Kemeter provider for Terraform and OpenTofu.
package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kemeter/terraform-provider-kemeter/internal/client"
)

var _ provider.Provider = (*kemeterProvider)(nil)

type kemeterProvider struct {
	version string
}

type providerModel struct {
	Host  types.String `tfsdk:"host"`
	Token types.String `tfsdk:"token"`
}

// New returns a constructor for the provider, at the given version.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &kemeterProvider{version: version}
	}
}

func (p *kemeterProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "kemeter"
	resp.Version = p.version
}

func (p *kemeterProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manage Kemeter applications and addons.",
		Attributes: map[string]schema.Attribute{
			"host": schema.StringAttribute{
				Description: "URL of the Kemeter API. Defaults to the `KEMETER_HOST` environment variable, then to " + client.DefaultHost + ".",
				Optional:    true,
			},
			"token": schema.StringAttribute{
				Description: "Kemeter access token. Defaults to the `KEMETER_TOKEN` environment variable. " +
					"A token with the `write` scope is needed to create, change or delete resources.",
				Optional:  true,
				Sensitive: true,
			},
		},
	}
}

func (p *kemeterProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if config.Host.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("host"), "Unknown Kemeter API host",
			"The host must be known when the provider is configured: set it to a literal value or a variable.")
	}
	if config.Token.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Unknown Kemeter access token",
			"The token must be known when the provider is configured: set it to a literal value or a variable.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	host := firstNonEmpty(config.Host.ValueString(), os.Getenv("KEMETER_HOST"), client.DefaultHost)
	token := firstNonEmpty(config.Token.ValueString(), os.Getenv("KEMETER_TOKEN"))

	if token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Missing Kemeter access token",
			"Set the token attribute of the provider, or the KEMETER_TOKEN environment variable. "+
				"Create a token from your Kemeter account settings.")

		return
	}

	apiClient := client.New(host, token, p.version)
	resp.DataSourceData = apiClient
	resp.ResourceData = apiClient
}

func (p *kemeterProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewApplicationResource,
		NewAddonResource,
	}
}

func (p *kemeterProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewOrganizationDataSource,
		NewAddonProviderDataSource,
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}

	return ""
}
