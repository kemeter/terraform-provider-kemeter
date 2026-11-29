package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kemeter/terraform-provider-kemeter/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = (*applicationResource)(nil)
	_ resource.ResourceWithImportState = (*applicationResource)(nil)
)

// applicationDeleteTimeout bounds the wait for an application's containers and
// routes to be removed after it is deleted.
const applicationDeleteTimeout = 10 * time.Minute

var applicationRuntimes = []string{"docker", "static", "php", "node", "bun", "frankenphp", "python", "go", "rust", "ruby", "java"}

var applicationInstances = []string{"nano", "xs", "s", "m", "l", "xl"}

// NewApplicationResource returns the kemeter_application resource.
func NewApplicationResource() resource.Resource {
	return &applicationResource{}
}

type applicationResource struct {
	client *client.Client
}

type applicationModel struct {
	ID             types.String `tfsdk:"id"`
	OrganizationID types.String `tfsdk:"organization_id"`
	Name           types.String `tfsdk:"name"`
	Runtime        types.String `tfsdk:"runtime"`
	Image          types.String `tfsdk:"image"`
	RepositoryURL  types.String `tfsdk:"repository_url"`
	Path           types.String `tfsdk:"path"`
	DefaultBranch  types.String `tfsdk:"default_branch"`
	Instance       types.String `tfsdk:"instance"`
	Replicas       types.Int64  `tfsdk:"replicas"`
	AutoScaling    types.Bool   `tfsdk:"auto_scaling"`
	MinReplicas    types.Int64  `tfsdk:"min_replicas"`
	MaxReplicas    types.Int64  `tfsdk:"max_replicas"`
	AutoDeploy     types.Bool   `tfsdk:"auto_deploy"`
	ForceHTTPS     types.Bool   `tfsdk:"force_https"`
	ZeroDowntime   types.Bool   `tfsdk:"zero_downtime"`
	Internal       types.Bool   `tfsdk:"internal"`
	Status         types.String `tfsdk:"status"`
}

func (r *applicationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_application"
}

func (r *applicationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	keepInt := []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}
	keepBool := []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}

	resp.Schema = schema.Schema{
		Description: "A Kemeter application: code or an image that Kemeter builds, runs and serves.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "ID of the application.",
				Computed:      true,
				PlanModifiers: keep,
			},
			"organization_id": schema.StringAttribute{
				Description:   "ID of the organization the application belongs to. Changing it creates a new application.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Description: "Name of the application, unique within its organization.",
				Required:    true,
			},
			"runtime": schema.StringAttribute{
				Description: "How the application is built and run: one of `docker`, `static`, `php`, `node`, `bun`, `frankenphp`, `python`, `go`, `rust`, `ruby`, `java`.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.OneOf(applicationRuntimes...)},
			},
			"image": schema.StringAttribute{
				Description: "Docker image to run, for the `docker` runtime, without its tag: the tag is `default_branch`.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"repository_url": schema.StringAttribute{
				Description: "Git repository to build the application from.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"path": schema.StringAttribute{
				Description: "Directory of the repository holding the application, for a repository with several of them.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"default_branch": schema.StringAttribute{
				Description:   "Branch (or image tag, for the `docker` runtime) that is deployed. Defaults to `main`, or `latest` for the `docker` runtime.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keep,
			},
			"instance": schema.StringAttribute{
				Description:   "Size of each instance: one of `nano`, `xs`, `s`, `m`, `l`, `xl`.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keep,
				Validators:    []validator.String{stringvalidator.OneOf(applicationInstances...)},
			},
			"replicas": schema.Int64Attribute{
				Description:   "Number of instances, when auto scaling is off.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepInt,
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
			},
			"auto_scaling": schema.BoolAttribute{
				Description:   "Whether Kemeter adds and removes instances between `min_replicas` and `max_replicas` on its own.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepBool,
			},
			"min_replicas": schema.Int64Attribute{
				Description:   "Fewest instances auto scaling goes down to.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepInt,
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
			},
			"max_replicas": schema.Int64Attribute{
				Description:   "Most instances auto scaling goes up to.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepInt,
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
			},
			"auto_deploy": schema.BoolAttribute{
				Description:   "Whether a push to the deployed branch deploys the application.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepBool,
			},
			"force_https": schema.BoolAttribute{
				Description:   "Whether HTTP requests are redirected to HTTPS.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepBool,
			},
			"zero_downtime": schema.BoolAttribute{
				Description:   "Whether a deployment keeps the running instances until the new ones are up.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepBool,
			},
			"internal": schema.BoolAttribute{
				Description:   "Whether the application is reachable only from the other applications of its organization, with no public domain.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepBool,
			},
			"status": schema.StringAttribute{
				Description: "Status of the application, such as `pending`, `running` or `stopped`.",
				Computed:    true,
			},
		},
	}
}

func (r *applicationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configuredClient(req.ProviderData, &resp.Diagnostics)
}

func (r *applicationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan applicationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := applicationBody(plan)
	body["organization"] = "/organizations/" + plan.OrganizationID.ValueString()

	var created client.Application
	if err := r.client.Post(ctx, "/applications", body, &created); err != nil {
		resp.Diagnostics.AddError("Could not create the application", err.Error())

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, applicationState(created))...)
}

func (r *applicationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state applicationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var application client.Application
	err := r.client.Get(ctx, "/applications/"+state.ID.ValueString(), &application)
	if client.IsNotFound(err) || (err == nil && application.Status == "deleting") {
		resp.State.RemoveResource(ctx)

		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read the application", err.Error())

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, applicationState(application))...)
}

func (r *applicationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan applicationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := applicationBody(plan)
	// Left out of the configuration means cleared, not kept: these have no
	// default the API would put back.
	body["image"] = plan.Image.ValueStringPointer()
	body["repositoryUrl"] = plan.RepositoryURL.ValueStringPointer()
	body["path"] = plan.Path.ValueStringPointer()

	var updated client.Application
	if err := r.client.Patch(ctx, "/applications/"+plan.ID.ValueString(), body, &updated); err != nil {
		resp.Diagnostics.AddError("Could not update the application", err.Error())

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, applicationState(updated))...)
}

func (r *applicationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state applicationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	path := "/applications/" + state.ID.ValueString()
	if err := r.client.Delete(ctx, path); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not delete the application", err.Error())

		return
	}

	// The deletion runs in the background: its containers and routes go first,
	// and the name is free again only once it is done.
	err := waitFor(ctx, applicationDeleteTimeout, func(ctx context.Context) (bool, error) {
		err := r.client.Get(ctx, path, &client.Application{})
		if client.IsNotFound(err) {
			return true, nil
		}

		return false, err
	})
	if err != nil {
		resp.Diagnostics.AddError("The application was not deleted", err.Error())
	}
}

func (r *applicationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// applicationBody is what the configuration sets, in the API's terms. What it
// leaves out is left to the API.
func applicationBody(plan applicationModel) map[string]any {
	body := map[string]any{
		"name":    plan.Name.ValueString(),
		"runtime": plan.Runtime.ValueString(),
	}

	setIfKnown(body, "image", plan.Image, func() any { return plan.Image.ValueString() })
	setIfKnown(body, "repositoryUrl", plan.RepositoryURL, func() any { return plan.RepositoryURL.ValueString() })
	setIfKnown(body, "path", plan.Path, func() any { return plan.Path.ValueString() })
	setIfKnown(body, "defaultBranch", plan.DefaultBranch, func() any { return plan.DefaultBranch.ValueString() })
	setIfKnown(body, "instance", plan.Instance, func() any { return plan.Instance.ValueString() })
	setIfKnown(body, "replicas", plan.Replicas, func() any { return plan.Replicas.ValueInt64() })
	setIfKnown(body, "autoScaling", plan.AutoScaling, func() any { return plan.AutoScaling.ValueBool() })
	setIfKnown(body, "minReplicas", plan.MinReplicas, func() any { return plan.MinReplicas.ValueInt64() })
	setIfKnown(body, "maxReplicas", plan.MaxReplicas, func() any { return plan.MaxReplicas.ValueInt64() })
	setIfKnown(body, "autoDeploy", plan.AutoDeploy, func() any { return plan.AutoDeploy.ValueBool() })
	setIfKnown(body, "forceHttps", plan.ForceHTTPS, func() any { return plan.ForceHTTPS.ValueBool() })
	setIfKnown(body, "zeroDowntime", plan.ZeroDowntime, func() any { return plan.ZeroDowntime.ValueBool() })
	setIfKnown(body, "internal", plan.Internal, func() any { return plan.Internal.ValueBool() })

	return body
}

func applicationState(application client.Application) applicationModel {
	return applicationModel{
		ID:             types.StringValue(application.ID),
		OrganizationID: types.StringValue(application.Organization.ID),
		Name:           types.StringValue(application.Name),
		Runtime:        types.StringValue(application.Runtime),
		Image:          stringOrNull(application.Image),
		RepositoryURL:  stringOrNull(application.RepositoryURL),
		Path:           stringOrNull(application.Path),
		DefaultBranch:  types.StringValue(application.DefaultBranch),
		Instance:       types.StringValue(application.Instance),
		Replicas:       types.Int64Value(application.Replicas),
		AutoScaling:    types.BoolValue(application.AutoScaling),
		MinReplicas:    types.Int64Value(application.MinReplicas),
		MaxReplicas:    types.Int64Value(application.MaxReplicas),
		AutoDeploy:     types.BoolValue(application.AutoDeploy),
		ForceHTTPS:     types.BoolValue(application.ForceHTTPS),
		ZeroDowntime:   types.BoolValue(application.ZeroDowntime),
		Internal:       types.BoolValue(application.Internal),
		Status:         types.StringValue(application.Status),
	}
}
