# Proposal

## Why

A clean cluster cannot plan `kubernetes_manifest` resources before its API and Flux CRDs exist. Add a fixed-schema resource that manages the OCIRepository and root Kustomization together and connects only during lifecycle operations, allowing the cluster connection to resolve during apply.

## What Changes

- Add `ocibundle_flux_sync` with explicit resource-scoped Kubernetes connection, source and root configuration, and bounded reconciliation waits.
- Allow an explicit root health-check list so one stackgroup waits for its own components and does not block on a later product installation.
- Keep artifact publication independent. The sync resource consumes a repository URL, tag and expected digest.
- Detect managed-field drift and missing objects; safely resume partial operations. Support explicit adoption of existing objects without uninstalling them.
- Add real Terraform/OpenTofu + kind + Flux acceptance scenarios. Do not publish a release as part of this change.

## Capabilities

### New Capabilities
- `flux-synchronization`: manage a source/root pair with deferred connection, lifecycle recovery and revision-aware readiness.

### Modified Capabilities
- `oci-publication`: clarify that the prohibition on external programs applies to registry operations; Kubernetes may use an explicitly configured exec credential plugin.

## Impact

Adds Kubernetes client-go dependencies and a resource without changing the existing artifact schema. The downstream Terraform integration will replace its manifest resources and readiness data sources. Cloud provisioning, credentials discovery, registry routing and Flux controller installation remain outside the provider.
