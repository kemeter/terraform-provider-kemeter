package provider

import (
	"fmt"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestMain(m *testing.M) {
	// The fake API moves a resource on at every read: no need to wait between.
	pollInterval = 10 * time.Millisecond

	os.Exit(m.Run())
}

var protoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"kemeter": providerserver.NewProtocol6WithError(New("test")()),
}

func providerConfig(api *fakeAPI) string {
	return fmt.Sprintf(`
provider "kemeter" {
  host  = %q
  token = %q
}
`, api.URL(), fakeToken)
}

func TestApplicationLifecycle(t *testing.T) {
	api := newFakeAPI(t)
	var id string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			if api.has("applications", id) {
				return fmt.Errorf("application %s still exists", id)
			}

			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: providerConfig(api) + `
data "kemeter_organization" "acme" {
  slug = "acme"
}

resource "kemeter_application" "web" {
  organization_id = data.kemeter_organization.acme.id
  name            = "web"
  runtime         = "docker"
  image           = "nginx"
  default_branch  = "alpine"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kemeter_application.web", "organization_id", fakeOrganizationID),
					resource.TestCheckResourceAttr("kemeter_application.web", "image", "nginx"),
					resource.TestCheckResourceAttr("kemeter_application.web", "default_branch", "alpine"),
					// Left to the API, and read back.
					resource.TestCheckResourceAttr("kemeter_application.web", "instance", "nano"),
					resource.TestCheckResourceAttr("kemeter_application.web", "replicas", "1"),
					resource.TestCheckResourceAttr("kemeter_application.web", "zero_downtime", "true"),
					resource.TestCheckNoResourceAttr("kemeter_application.web", "repository_url"),
					resource.TestCheckResourceAttr("kemeter_application.web", "status", "pending"),
					func(state *terraform.State) error {
						id = state.RootModule().Resources["kemeter_application.web"].Primary.ID

						return nil
					},
				),
			},
			{
				Config: providerConfig(api) + `
resource "kemeter_application" "web" {
  organization_id = "` + fakeOrganizationID + `"
  name            = "website"
  runtime         = "docker"
  image           = "nginx"
  default_branch  = "1.29-alpine"
  instance        = "s"
  replicas        = 3
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("kemeter_application.web", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kemeter_application.web", "name", "website"),
					resource.TestCheckResourceAttr("kemeter_application.web", "instance", "s"),
					resource.TestCheckResourceAttr("kemeter_application.web", "replicas", "3"),
				),
			},
			{
				ResourceName:      "kemeter_application.web",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAddonLifecycle(t *testing.T) {
	api := newFakeAPI(t)
	var id string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			if api.has("addons", id) {
				return fmt.Errorf("addon %s still exists", id)
			}

			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: providerConfig(api) + addonConfig("sandbox"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kemeter_addon.db", "plan", "sandbox"),
					resource.TestCheckResourceAttr("kemeter_addon.db", "plan_id", "plan-sandbox"),
					resource.TestCheckResourceAttr("kemeter_addon.db", "provider_id", "provider-postgresql"),
					// Created provisioning, applied once running.
					resource.TestCheckResourceAttr("kemeter_addon.db", "status", "running"),
					resource.TestCheckResourceAttr("kemeter_addon.db", "options.%", "0"),
					func(state *terraform.State) error {
						id = state.RootModule().Resources["kemeter_addon.db"].Primary.ID

						return nil
					},
				),
			},
			{
				// A plan change moves the addon in place: its data stays.
				Config: providerConfig(api) + addonConfig("Starter"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("kemeter_addon.db", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kemeter_addon.db", "plan", "Starter"),
					resource.TestCheckResourceAttr("kemeter_addon.db", "plan_id", "plan-starter"),
					func(*terraform.State) error {
						if n := api.count("PATCH /addons/" + id); n != 1 {
							return fmt.Errorf("expected one PATCH of the addon, got %d", n)
						}

						return nil
					},
				),
			},
			{
				ResourceName:      "kemeter_addon.db",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func addonConfig(plan string) string {
	return `
resource "kemeter_addon" "db" {
  organization_id = "` + fakeOrganizationID + `"
  name            = "db"
  type            = "postgresql"
  plan            = "` + plan + `"
}
`
}

func TestAnUnknownPlanListsTheProviderPlans(t *testing.T) {
	api := newFakeAPI(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      providerConfig(api) + addonConfig("Enterprise"),
				ExpectError: regexp.MustCompile(`no plan "Enterprise". Its plans: "Sandbox",\s+"Starter"`),
			},
		},
	})
}

func TestAPlanIDOfAnotherProviderIsNotFound(t *testing.T) {
	api := newFakeAPI(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig(api) + addonConfig("Sandbox"),
			},
			{
				// The Valkey plan's ID, given to a PostgreSQL addon.
				Config:      providerConfig(api) + addonConfig("plan-valkey-256"),
				ExpectError: regexp.MustCompile(`no plan "plan-valkey-256"`),
			},
		},
	})
}

func TestTheAddonProviderListsItsPlans(t *testing.T) {
	api := newFakeAPI(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig(api) + `
data "kemeter_addon_provider" "valkey" {
  template = "valkey"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.kemeter_addon_provider.valkey", "id", "provider-valkey"),
					resource.TestCheckResourceAttr("data.kemeter_addon_provider.valkey", "plans.#", "1"),
					resource.TestCheckResourceAttr("data.kemeter_addon_provider.valkey", "plans.0.name", "Valkey 256 MB"),
					resource.TestCheckResourceAttr("data.kemeter_addon_provider.valkey", "plans.0.dedicated", "true"),
					// Sent as a string by the API.
					resource.TestCheckResourceAttr("data.kemeter_addon_provider.valkey", "plans.0.memory_bytes", "268435456"),
					resource.TestCheckNoResourceAttr("data.kemeter_addon_provider.valkey", "plans.0.max_storage_bytes"),
				),
			},
		},
	})
}

func TestAnUnknownOrganizationIsAnError(t *testing.T) {
	api := newFakeAPI(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig(api) + `
data "kemeter_organization" "other" {
  name = "Other"
}
`,
				ExpectError: regexp.MustCompile(`No organization "Other"`),
			},
		},
	})
}

func TestARefusedTokenSaysWhy(t *testing.T) {
	api := newFakeAPI(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
provider "kemeter" {
  host  = %q
  token = "wrong"
}

data "kemeter_organization" "acme" {
  slug = "acme"
}
`, api.URL()),
				ExpectError: regexp.MustCompile(`Kemeter API answered 401: Invalid token`),
			},
		},
	})
}
