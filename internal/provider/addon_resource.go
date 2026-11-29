package provider

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kemeter/terraform-provider-kemeter/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = (*addonResource)(nil)
	_ resource.ResourceWithImportState = (*addonResource)(nil)
)

const (
	// addonCreateTimeout bounds the wait for a new addon's database, volume or
	// instance to be ready.
	addonCreateTimeout = 15 * time.Minute
	// addonDeleteTimeout bounds the wait for an addon's data to be removed.
	addonDeleteTimeout = 15 * time.Minute
)

// readyAddonStatuses are the statuses of an addon that serves its data. An
// addon over its storage plan still does, read-only.
var readyAddonStatuses = []string{"running", "quota_exceeded"}

// failedAddonStatuses end the wait for a new addon: it will not become ready on
// its own.
var failedAddonStatuses = []string{"provisioning_failed", "configuration_error"}

// NewAddonResource returns the kemeter_addon resource.
func NewAddonResource() resource.Resource {
	return &addonResource{}
}

type addonResource struct {
	client *client.Client
}

type addonModel struct {
	ID             types.String `tfsdk:"id"`
	OrganizationID types.String `tfsdk:"organization_id"`
	Name           types.String `tfsdk:"name"`
	Type           types.String `tfsdk:"type"`
	Plan           types.String `tfsdk:"plan"`
	Options        types.Map    `tfsdk:"options"`
	ProviderID     types.String `tfsdk:"provider_id"`
	PlanID         types.String `tfsdk:"plan_id"`
	Status         types.String `tfsdk:"status"`
}

func (r *addonResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_addon"
}

func (r *addonResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A Kemeter addon: a PostgreSQL or MySQL database, a Valkey instance or a volume, " +
			"owned by an organization and mounted by its applications.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "ID of the addon.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"organization_id": schema.StringAttribute{
				Description:   "ID of the organization the addon belongs to. Changing it creates a new addon.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Description: "Name of the addon, unique within its organization. A volume cannot be renamed.",
				Required:    true,
			},
			"type": schema.StringAttribute{
				Description:   "Kind of addon, by its provider's template: `postgresql`, `mysql`, `valkey` or `volume`. Changing it creates a new addon.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"plan": schema.StringAttribute{
				Description: "Plan of the addon, by name or ID. Changing it moves the addon to the new plan in place, keeping its data. " +
					"The API refuses a move between a shared and a dedicated plan, a Valkey plan with less memory, " +
					"and a plan smaller than what the addon already holds.",
				Required: true,
			},
			"options": schema.MapAttribute{
				Description: "Options of the addon, passed to its provider when it is created. Changing them creates a new addon.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.Map{
					mapplanmodifier.UseStateForUnknown(),
					mapplanmodifier.RequiresReplaceIf(optionsChanged, "Changing the options creates a new addon.", "Changing the options creates a new addon."),
				},
			},
			"provider_id": schema.StringAttribute{
				Description:   "ID of the addon provider.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"plan_id": schema.StringAttribute{
				Description: "ID of the plan the addon is on.",
				Computed:    true,
			},
			"status": schema.StringAttribute{
				Description: "Status of the addon, such as `running` or `quota_exceeded`.",
				Computed:    true,
			},
		},
	}
}

func (r *addonResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configuredClient(req.ProviderData, &resp.Diagnostics)
}

func (r *addonResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan addonModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	provider, addonPlan, err := r.resolvePlan(ctx, plan.Type.ValueString(), plan.Plan.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("plan"), "Unknown addon plan", err.Error())

		return
	}

	options := map[string]string{}
	if !plan.Options.IsUnknown() {
		resp.Diagnostics.Append(plan.Options.ElementsAs(ctx, &options, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	body := map[string]any{
		"name":     plan.Name.ValueString(),
		"provider": "/addon_providers/" + provider.ID,
		"plan":     "/addon_plans/" + addonPlan.ID,
		"options":  options,
	}

	var created client.Addon
	if err := r.client.Post(ctx, "/organizations/"+plan.OrganizationID.ValueString()+"/addons", body, &created); err != nil {
		resp.Diagnostics.AddError("Could not create the addon", err.Error())

		return
	}

	// Saved before the wait: should the provisioning fail or time out, the addon
	// exists all the same, and the next apply can see it and replace it.
	resp.Diagnostics.Append(resp.State.Set(ctx, addonState(plan, created))...)
	if resp.Diagnostics.HasError() {
		return
	}

	ready, err := r.waitUntilReady(ctx, created.ID)
	if err != nil {
		resp.Diagnostics.AddError("The addon did not become ready", err.Error())

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, addonState(plan, ready))...)
}

func (r *addonResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state addonModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var addon client.Addon
	err := r.client.Get(ctx, "/addons/"+state.ID.ValueString(), &addon)
	if client.IsNotFound(err) || (err == nil && isGone(addon)) {
		resp.State.RemoveResource(ctx)

		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read the addon", err.Error())

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, addonState(state, addon))...)
}

func (r *addonResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state addonModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := map[string]any{}
	if !plan.Name.Equal(state.Name) {
		body["name"] = plan.Name.ValueString()
	}
	if !plan.Plan.Equal(state.Plan) {
		_, addonPlan, err := r.resolvePlan(ctx, plan.Type.ValueString(), plan.Plan.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("plan"), "Unknown addon plan", err.Error())

			return
		}
		if addonPlan.ID != state.PlanID.ValueString() {
			body["plan"] = "/addon_plans/" + addonPlan.ID
		}
	}

	var updated client.Addon
	var err error
	if len(body) == 0 {
		err = r.client.Get(ctx, "/addons/"+state.ID.ValueString(), &updated)
	} else {
		err = r.client.Patch(ctx, "/addons/"+state.ID.ValueString(), body, &updated)
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not update the addon", err.Error())

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, addonState(plan, updated))...)
}

func (r *addonResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state addonModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	path := "/addons/" + state.ID.ValueString()
	if err := r.client.Delete(ctx, path); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not delete the addon", err.Error())

		return
	}

	// Its data is removed in the background, and its name is free again only
	// once that is done: wait, so that a replacement can take the same name.
	err := waitFor(ctx, addonDeleteTimeout, func(ctx context.Context) (bool, error) {
		var addon client.Addon
		err := r.client.Get(ctx, path, &addon)
		if client.IsNotFound(err) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if addon.Status == "deprovisioning_failed" {
			return false, fmt.Errorf("deleting its data failed: %s", errorOf(addon))
		}

		return isGone(addon), nil
	})
	if err != nil {
		resp.Diagnostics.AddError("The addon was not deleted", err.Error())
	}
}

func (r *addonResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// resolvePlan finds a provider by template, and one of its plans by name or ID.
func (r *addonResource) resolvePlan(ctx context.Context, template, wanted string) (client.AddonProvider, client.AddonPlan, error) {
	var providers []client.AddonProvider
	if err := r.client.Get(ctx, "/addon_providers", &providers); err != nil {
		return client.AddonProvider{}, client.AddonPlan{}, err
	}

	provider, err := findProvider(providers, template)
	if err != nil {
		return client.AddonProvider{}, client.AddonPlan{}, err
	}

	for _, plan := range provider.Plans {
		if plan.ID == wanted || strings.EqualFold(plan.Name, wanted) {
			return provider, plan, nil
		}
	}

	names := make([]string, 0, len(provider.Plans))
	for _, plan := range provider.Plans {
		names = append(names, fmt.Sprintf("%q", plan.Name))
	}

	return provider, client.AddonPlan{}, fmt.Errorf("the %s provider has no plan %q. Its plans: %s", template, wanted, strings.Join(names, ", "))
}

func findProvider(providers []client.AddonProvider, template string) (client.AddonProvider, error) {
	templates := make([]string, 0, len(providers))
	for _, provider := range providers {
		if strings.EqualFold(provider.Template, template) {
			return provider, nil
		}
		templates = append(templates, fmt.Sprintf("%q", provider.Template))
	}

	return client.AddonProvider{}, fmt.Errorf("no addon provider %q. The providers: %s", template, strings.Join(templates, ", "))
}

func (r *addonResource) waitUntilReady(ctx context.Context, id string) (client.Addon, error) {
	var addon client.Addon
	err := waitFor(ctx, addonCreateTimeout, func(ctx context.Context) (bool, error) {
		addon = client.Addon{}
		if err := r.client.Get(ctx, "/addons/"+id, &addon); err != nil {
			return false, err
		}
		if slices.Contains(failedAddonStatuses, addon.Status) {
			return false, fmt.Errorf("its provisioning ended in %s: %s", addon.Status, errorOf(addon))
		}

		return slices.Contains(readyAddonStatuses, addon.Status), nil
	})

	return addon, err
}

// optionsChanged replaces the addon when its configured options change. Options
// left out of the configuration keep what the addon was created with.
func optionsChanged(_ context.Context, req planmodifier.MapRequest, resp *mapplanmodifier.RequiresReplaceIfFuncResponse) {
	resp.RequiresReplace = !req.ConfigValue.IsNull() && !req.ConfigValue.Equal(req.StateValue)
}

func isGone(addon client.Addon) bool {
	return addon.Status == "deleted"
}

func errorOf(addon client.Addon) string {
	if addon.ErrorMessage == nil || *addon.ErrorMessage == "" {
		return "no reason given"
	}

	return *addon.ErrorMessage
}

// addonState is the state for addon. The provider and the plan keep the way the
// configuration names them, by template or name in any case, or by ID, as long
// as they still designate what the addon is on.
func addonState(previous addonModel, addon client.Addon) addonModel {
	kind := types.StringValue(addon.Provider.Template)
	if strings.EqualFold(previous.Type.ValueString(), addon.Provider.Template) {
		kind = previous.Type
	}

	plan := types.StringValue(addon.Plan.Name)
	if previous.Plan.ValueString() == addon.Plan.ID || strings.EqualFold(previous.Plan.ValueString(), addon.Plan.Name) {
		plan = previous.Plan
	}

	// Kept as configured: the API may normalise what it was sent.
	options := previous.Options
	if options.IsNull() || options.IsUnknown() {
		values := make(map[string]attr.Value, len(addon.Options))
		for key, value := range addon.Options {
			values[key] = types.StringValue(value)
		}
		options = types.MapValueMust(types.StringType, values)
	}

	return addonModel{
		ID:             types.StringValue(addon.ID),
		OrganizationID: types.StringValue(addon.Organization.ID),
		Name:           types.StringValue(addon.Name),
		Type:           kind,
		Plan:           plan,
		Options:        options,
		ProviderID:     types.StringValue(addon.Provider.ID),
		PlanID:         types.StringValue(addon.Plan.ID),
		Status:         types.StringValue(addon.Status),
	}
}
