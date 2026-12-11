---
page_title: "Caltra Provider"
description: |-
  Manage Caltra organization settings and Codex runtimes.
---

# Caltra Provider

The Caltra provider manages existing organization settings and [Codex runtimes](resources/codex_runtime.md). Create the user or agent identity in Caltra before provisioning its runtime.

## Configuration

Set `CALTRA_API_TOKEN` in the Terraform process environment to a scoped Caltra management token. Give plan jobs a read-only token and apply jobs a token with the write permissions needed for the managed resources.

```hcl
terraform {
  required_version = ">= 1.5"

  required_providers {
    caltra = {
      source  = "caltra-dev/caltra"
    }
  }
}

provider "caltra" {}
```

## Schema

### Optional

- `api_url` (String) Caltra API base URL. The `CALTRA_API_URL` environment variable is used when omitted. The default is `https://api.caltra.dev`.
