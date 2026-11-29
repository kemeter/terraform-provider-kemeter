data "kemeter_organization" "acme" {
  slug = "acme"
}

# A PostgreSQL database. Changing the plan moves it in place, keeping its data.
resource "kemeter_addon" "db" {
  organization_id = data.kemeter_organization.acme.id
  name            = "db"
  type            = "postgresql"
  plan            = "Starter"
}

# A dedicated Valkey instance.
resource "kemeter_addon" "cache" {
  organization_id = data.kemeter_organization.acme.id
  name            = "cache"
  type            = "valkey"
  plan            = "Valkey 1 GB"
}
