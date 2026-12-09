---
page_title: "ocibundle_flux_sync Resource"
description: "Manage a Flux OCI source and root Kustomization together."
---

# ocibundle_flux_sync

Own one Flux `OCIRepository` and one root `Kustomization` as a single resource.
Keep their manifests out of the artifact they consume. Flux itself and the target
namespace must be installed by the caller before this resource is created. The
cluster must serve `source.toolkit.fluxcd.io/v1` OCIRepository and
`kustomize.toolkit.fluxcd.io/v1` Kustomization APIs.

```hcl
provider "ocibundle" {
  alias = "sync"
  kubernetes = {
    host                   = module.cluster.endpoint
    cluster_ca_certificate = module.cluster.ca_pem
    exec = {
      api_version = "client.authentication.k8s.io/v1beta1"
      command     = "aws"
      args        = ["eks", "get-token", "--cluster-name", module.cluster.name, "--region", var.region]
    }
  }
}

resource "ocibundle_flux_sync" "app" {
  provider         = ocibundle.sync
  name             = "app"
  repository_url  = var.cluster_visible_repository_url
  tag             = ocibundle_artifact.app.tag
  digest          = ocibundle_artifact.app.digest
  pull_secret_name = "registry-pull"
  root = {
    name          = "app"
    path          = "./deployments"
    dependencies  = ["platform"]
    inherit_substitutions_from = "platform-root"
    substitutions = { environment = var.environment }
    substitute_from = [{
      kind = "ConfigMap"
      name = "platform-config"
    }]
  }
  depends_on = [module.flux_bootstrap]
}
```

## Plan and refresh

A first plan does not contact Kubernetes or discover schemas. Connection fields
may be unknown until cluster creation completes. No ambient kubeconfig or current
context is used. This resource does not install a cluster or Flux controllers.

For an existing resource, normal refresh reads both objects. Changes to managed
fields such as `repository_url`, `tag`, `root.path` or substitutions appear in the
plan. Fixed managed fields and readiness drift appear as `reconciled = false ->
true`. A missing object is recreated without replacing its surviving peer.
Connectivity, TLS and authentication failures fail refresh; they are not absence.
As with other resources, `-refresh=false` cannot detect remote changes.

Only this source/root pair is tracked. Reconciliation of their descendants remains
Flux's responsibility. Fields and annotations outside the provider's managed set
are preserved. Do not have another reconciler manage these same fields.

## Connection and authentication

`kubernetes.host` must be HTTPS. `cluster_ca_certificate` is PEM; omitted CA uses
system trust. Configure one of `token`, `client_certificate` plus `client_key`, or
`exec`. An explicitly configured credential plugin is invoked by client-go with
literal args and no shell; interactive input is disabled. Executable availability
and cloud credentials remain the caller's responsibility. Registry publication
still uses native Go without subprocesses.

Configure Kubernetes on the provider. Use separate aliases for distinct clusters
or for independent registry publication. The resource records the endpoint to guard
against refresh or apply on the wrong cluster. To move it, remove it using the
original connection before configuring a resource for the new cluster. The root
namespace defaults to `flux-system`. Changing namespace or object names requires
replacement. Authentication remains in provider configuration.

For configurations previously using resource-level `kubernetes` in 0.1.1, move the
settings to the provider with the same endpoint, then remove the resource argument.
The old argument is deprecated and retained for compatibility. Values already
captured in state history require the usual backend protections.

## Substitutions

`root.substitute_from` accepts ordered references with `kind` (`ConfigMap` or
`Secret`), `name`, and optional `optional` (default `false`). Flux reads the objects
from the root namespace during reconciliation. Inline `root.substitutions` take
precedence, and later references override earlier ones. Required references must
exist before the root reconciles. Keeping the referenced values in the cluster
means Terraform only stores the references.

`root.inherit_substitutions_from` optionally names an existing Kustomization in the
same namespace. The provider reads its inline `spec.postBuild.substitute` map,
then overlays `root.substitutions`. The resulting inline values take precedence
over references handled by Flux. The referenced Kustomization must exist and
provide variables. Its reconciliation state is independent of the read. When
that map changes, Terraform refresh detects the drift and the next apply updates
the managed root. For controller-only updates, share a ConfigMap through
`substitute_from` instead. Keep secrets in Secret references rather than inline.

## Synchronization

Create/update retry API/CRD startup within `timeout` (default `20m`). The source
selects `tag`. Success requires matching managed fields, `tag@digest`, Ready,
and `observedGeneration == metadata.generation` on both
objects; Reconciling or Stalled cannot count as success. A stale Ready result from
an earlier artifact cannot satisfy the wait. `requestedAt` asks Flux to reconcile;
its historical `lastHandledReconcileAt` is not a completion condition, because
overlapping reconciliations can retain an earlier request marker even after the
current specification has converged. Readiness failures return errors and
preserve identities of successfully written objects for the next operation.
A failed initial Create is marked **tainted** by Terraform: the next apply replaces
the pair. Default `Orphan` preserves its deployed children during that retry;
a destructive deletion policy can remove them. Failed Updates are retried in place.
See [Terraform Create semantics](https://developer.hashicorp.com/terraform/plugin/framework/resources/create).

The root sets `wait = true` by default. An optional `root.health_checks` list
selects an explicit health boundary: it sets `wait = false` and Flux `healthChecks`
to that list (Flux ignores the list when wait is true). This confirms the selected health contract,
**not** recursive freshness or functional correctness of every application.
For example, an infrastructure root can select only its core Kustomization:

```hcl
health_checks = [{
  api_version = "kustomize.toolkit.fluxcd.io/v1"
  kind        = "Kustomization"
  name        = "infrastructure-core"
  namespace   = "flux-system"
}]
```

A product Kustomization outside that list does not block this root; its owning
stackgroup must check product health separately. A selected object that is not
healthy still blocks apply. Changes to the list are detected during refresh.

`source_interval` defaults to `1m`, `root_interval` to `10m`. `root.timeout`
defaults to `15m` for one Flux reconciliation; the resource-level `timeout`
bounds the entire Terraform operation. An already-running Flux reconciliation may
finish its previous health-check timeout before processing a changed specification.
The provider keeps waiting for the new generation, or fails at its own deadline;
a retry can then continue. `insecure_registry`
defaults false; enable it only for a trusted HTTP test registry.

Outputs: `id`, `source_uid`, `root_uid`, `revision`, `reconciled`.

## Adoption and deletion

An unowned existing object requires explicit `adopt_existing = true`. Release its
previous Terraform/Flux owner first, preserve names and review the plan. Apply
adopts the configured fields with server-side apply and retains existing UIDs.
The resource uses adoption rather than CLI import: connection
inputs are not available to the import RPC, and credentials must not be encoded
in an import ID. Provider-owned objects can be resumed without the adoption flag.

Destroy checks recorded UIDs and deletes the root before the source. It refuses to
delete a replacement created after refresh. `root.deletion_policy` defaults to
`Orphan`, leaving child resources in place when the root is deleted. Set
`MirrorPrune`, `Delete` or `WaitForTermination` explicitly if destruction should
also remove children according to Flux semantics. `root.prune` defaults true for
resources removed from the bundle during ordinary reconciliation.

## Local verification

`make integration-flux TF_CLI=tofu` (or `terraform`) creates a disposable kind
cluster **during a saved-plan apply**, installs source/kustomize controllers,
publishes to a local registry and exercises drift, deletion, timeout recovery and
adoption. It never uses an existing cluster or publishes a provider release.
