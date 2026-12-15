# Caltra Terraform provider

Manage an existing organization and [Codex runtimes](docs/resources/codex_runtime.md) for existing workspace principals with Terraform. See the [sandbox example](examples/codex-runtime/main.tf).

The provider source address is `caltra-dev/caltra`. Set `CALTRA_API_TOKEN` in the Terraform process environment to a scoped management token. Use a read-only token when a workflow only needs to plan. The API URL defaults to `https://api.caltra.dev` and can be set with `CALTRA_API_URL` or the provider's `api_url` argument.

See the [provider reference](docs/index.md) and the [configuration example](examples/organization/main.tf).

## Development

Use Go 1.25.8 or later. 
```sh
go test ./...
```

To use a development build with standalone Terraform, build the binary with `go build .`, then configure a [development override](https://developer.hashicorp.com/terraform/cli/config/config-file#development-overrides-for-provider-developers) for `caltra-dev/caltra`.

## Release

A merged pull request that increases [`VERSION`](VERSION) publishes that version. The release workflow builds the signed provider archives from the merged commit, creates the `v`-prefixed tag and publishes the GitHub release that the Terraform Registry ingests. Do not push release tags by hand.

A pull request that changes `VERSION` must declare its release mode on a line of its description that starts with `Release-Mode:`. The line may be anywhere in the description, so footers that GitHub appends to the squash commit do not hide it. A mention in the middle of a line does not count:

```text
Release-Mode: fast
```

- `fast` publishes the built archives after the passed pull request checks.
- `full` first runs the full suite (signature and checksum verification, then the Go and Terraform tests against the provider binary unpacked from the release archives on Linux amd64 and arm64) and publishes only if it passes.

There is no default. The `Validate` check (it re-runs when the description is edited) and the release workflow fail when the declaration is missing, unknown or conflicting. When one push contains several `VERSION` changes, each commit needs a `Release-Mode:` line and any `full` wins. Squash merges carry the description into the commit message. A manual run of the release workflow on `main` requires a `release_mode` input and publishes the `VERSION` at `main` if it is not yet published. `go run ./tools/release` is the only parser of the declaration.

Configure `GPG_PRIVATE_KEY` and `PASSPHRASE` for the release signing key. Register the matching public key and the GitHub repository on the public Terraform Registry for the first release. Each release includes Linux, macOS and Windows provider archives, the Registry manifest and GPG-signed SHA-256 checksums.

After publishing, verify a fresh `terraform init` using the exact new version and commit the resulting lock file in each consuming Terraform root. Follow the [Terraform Registry publishing requirements](https://developer.hashicorp.com/terraform/registry/providers/publishing).
