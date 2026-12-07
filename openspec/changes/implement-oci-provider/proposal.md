# Proposal

## Why

Publishing rendered infrastructure files currently requires external scripts and separately installed registry CLIs. A native provider should own the artifact lifecycle and detect missing remote content during Terraform refresh, while preserving readable file diffs.

## What Changes

- Add a Go provider with one `ocibundle_artifact` resource for deterministic Flux-compatible bundles.
- Add explicit registry authentication, TLS configuration, missing-artifact recovery, immutable content tags, import, and retention on removal.
- Include examples, documentation, real CLI/registry integration verification, and signed release automation.
- Track the functional contract and acceptance scenarios in OpenSpec.

## Capabilities

### New Capabilities

- `oci-publication`: deterministic archives and registry publication with explicit authentication.
- `artifact-lifecycle`: Terraform planning, refresh, import, updates, and artifact retention.
- `provider-distribution`: reproducible builds, local installation, and signed public release packages.

### Modified Capabilities

None; this is a new provider.

## Impact

Introduces the Terraform Plugin Framework and go-containerregistry Go dependencies. The provider needs no Python, Docker daemon, Flux CLI, crane CLI, cloud SDK or Kubernetes access. OpenSpec is a development-only dependency. Registry registration and a first public release remain explicit release operations, not part of local implementation verification.
