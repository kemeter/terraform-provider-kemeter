data "kemeter_organization" "acme" {
  slug = "acme"
}

# An application running a Docker image. The tag is the deployed branch.
resource "kemeter_application" "web" {
  organization_id = data.kemeter_organization.acme.id
  name            = "web"
  runtime         = "docker"
  image           = "nginx"
  default_branch  = "alpine"
  instance        = "xs"
  replicas        = 2
  force_https     = true
}

# An application built from a Git repository.
resource "kemeter_application" "api" {
  organization_id = data.kemeter_organization.acme.id
  name            = "api"
  runtime         = "php"
  repository_url  = "https://github.com/acme/api"
  default_branch  = "main"
  auto_deploy     = true
}
