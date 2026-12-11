---
page_title: "caltra_codex_runtime Resource"
description: |-
  Configure a managed Codex runtime for a Caltra workspace principal.
---

# caltra_codex_runtime

Use an organization-scoped Caltra management key in the provider environment. The Caltra deployment supplies the OpenAI credentials. Keep secrets out of instructions and Terraform state.

## Example

```hcl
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
```

## Settings

- Required `workspace_id` and `principal_id` are the workspace UUID and the tenant principal UUID of an active user or agent identity. Changing either replaces the runtime.
- Required `name` and `model` select the display name and a model allowed by the Caltra deployment.
- Optional `instructions` overrides inherited main instructions. Omit to restore inheritance.
- Optional `auto_name_sessions` defaults to false. Optional `reasoning_effort` must be supported by the model.
- Optional `web_search` accepts `disabled` (default), `cached`, or `live`. Hosted web search is independent of sandbox network policy.
- Optional `subagents_enabled` defaults to false. Only set `max_concurrent_subagents` when enabled. The default effective limit is six.
- Optional `programmatic_tool_calling` defaults to true.

Omit the entire `environment` block to run without a sandbox. Adding the block selects an OpenAI-hosted sandbox and requires `size` (`small`, `medium`, or `large`). Container costs are additional to model and tool usage. See [OpenAI pricing](https://developers.openai.com/api/docs/pricing).

The optional `network` block requires `access` set to `disabled`, `restricted`, or `enabled`. Without the block, outbound connections are disabled. Restricted access requires 1–100 distinct lowercase DNS names in `allowed_domains`. Include subdomains and redirect targets individually. Wildcards, IP addresses, URL schemes and ports are invalid.

`computer_use` defaults to false. It requires a supported model and restricted or enabled networking. When a website requires explicit user approval, Caltra stops the turn. An allowed domain never grants consent.

## Lifecycle

Import by runtime UUID. Refresh reads the server's current settings. Editing settings or removing the environment affects future sessions. Terraform leaves the existing Live configuration alone. Destroy is refused while sessions, leases or default assignments reference the runtime.

```shell
terraform import caltra_codex_runtime.planner 12345678-1234-4234-8234-123456789abc
```
