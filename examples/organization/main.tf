terraform {
  required_version = ">= 1.5"

  required_providers {
    caltra = {
      source  = "caltra-dev/caltra"
      version = "~> 0.2.0"
    }
  }
}

provider "caltra" {}

variable "organization_id" {
  type        = string
  description = "UUID of the existing Caltra organization to adopt."
}

import {
  to = caltra_organization.main
  id = var.organization_id
}

resource "caltra_organization" "main" {
  name = "Example organization"
}
