terraform {
  required_version = ">= 1.5"
  required_providers {
    caltra = {
      source = "caltra-dev/caltra"
    }
  }
}

provider "caltra" {}

variable "workspace_id" {
  type = string
}

variable "principal_id" {
  type = string
}

resource "caltra_codex_runtime" "planner" {
  workspace_id              = var.workspace_id
  principal_id              = var.principal_id
  name                      = "Planner"
  model                     = "gpt-6-astra"
  reasoning_effort          = "high"
  auto_name_sessions        = true
  web_search                = "cached"
  subagents_enabled         = true
  max_concurrent_subagents  = 2
  programmatic_tool_calling = true

  environment {
    size         = "medium"
    computer_use = true

    network {
      access          = "restricted"
      allowed_domains = ["github.com", "npmjs.org"]
    }
  }
}
