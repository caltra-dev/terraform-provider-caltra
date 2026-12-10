---
page_title: "Caltra Provider"
description: |-
  Manage Caltra organization settings.
---

# Caltra Provider

The Caltra provider manages existing organization settings. Applications provision hosted agents and agent identities at runtime through the Caltra server API; version 0.2.0 removed the `caltra_hosted_agent` and `caltra_organization_default_agent` resources.

## Configuration

Set `CALTRA_API_TOKEN` in the Terraform process environment to a scoped Caltra management token. Give plan jobs a read-only token and apply jobs a token with the write permissions needed for the managed resources.

```hcl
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
```

## Schema

### Optional

- `api_url` (String) Caltra API base URL. The `CALTRA_API_URL` environment variable is used when omitted. The default is `https://api.caltra.dev`.
