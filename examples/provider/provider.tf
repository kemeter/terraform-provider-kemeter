terraform {
  required_providers {
    kemeter = {
      source = "kemeter/kemeter"
    }
  }
}

# The token is read from KEMETER_TOKEN when it is not set here.
provider "kemeter" {}
