data "kemeter_addon_provider" "postgresql" {
  template = "postgresql"
}

output "postgresql_plans" {
  value = data.kemeter_addon_provider.postgresql.plans[*].name
}
